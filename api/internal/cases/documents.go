package cases

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/audit"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/cases/casesdb"
	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/files"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

// This file is the documents on a case (decision 0036): a bill, a signed
// consent form, an agency's letter. Uploaded through the API, kept in the
// file store under the case's folder, and opened only once the malware
// scan has passed.

const (
	// MaxDocumentBytes is the largest document: 5 MB.
	MaxDocumentBytes = 5 << 20
	// DocumentLinkLifetime is how long a link to a document works.
	DocumentLinkLifetime = 5 * time.Minute
	maxDocumentNameRunes = 200
)

// ScanStatus is where a document's malware scan stands.
type ScanStatus string

// The scan statuses. Only clean and unscanned documents can be opened.
const (
	ScanPending   ScanStatus = "pending"
	ScanClean     ScanStatus = "clean"
	ScanInfected  ScanStatus = "infected"
	ScanFailed    ScanStatus = "failed"
	ScanUnscanned ScanStatus = "unscanned"
)

// Document is a file on a case.
type Document struct {
	ID          uuid.UUID
	Name        string
	ContentType string
	ByteSize    int
	ScanStatus  ScanStatus
	// UploadedBy is nil when the member is gone.
	UploadedBy *Teammate
	CreatedAt  time.Time
}

// DocumentFile is a document's file: a link to it, or the file itself
// when the store has no links.
type DocumentFile struct {
	URL      string
	Data     []byte
	FileName string
}

// sniffDocument says what a file is by its first bytes: a PDF, a JPEG, a
// PNG or a HEIC picture. "" for anything else.
func sniffDocument(data []byte) string {
	switch {
	case bytes.HasPrefix(data, []byte("%PDF-")):
		return "application/pdf"
	case bytes.HasPrefix(data, []byte{0xFF, 0xD8, 0xFF}):
		return "image/jpeg"
	case bytes.HasPrefix(data, []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1A, '\n'}):
		return "image/png"
	case isHEIC(data):
		return "image/heic"
	}
	return ""
}

// isHEIC reads the file's ftyp box (ISO/IEC 14496-12): a HEIC brand as
// the major brand, or the generic image brands with heic among the
// compatible ones. AVIF and video are not HEIC.
func isHEIC(data []byte) bool {
	if len(data) < 16 || string(data[4:8]) != "ftyp" {
		return false
	}
	size := int(data[0])<<24 | int(data[1])<<16 | int(data[2])<<8 | int(data[3])
	if size < 16 || size > len(data) || size > 4096 {
		return false
	}
	heic := map[string]bool{"heic": true, "heix": true, "heim": true, "heis": true, "hevc": true, "hevx": true}
	major := string(data[8:12])
	if heic[major] {
		return true
	}
	if major != "mif1" && major != "msf1" {
		return false
	}
	for i := 16; i+4 <= size; i += 4 {
		if heic[string(data[i:i+4])] {
			return true
		}
	}
	return false
}

// downloadName is the name a document downloads as: its name in the
// letters, digits, dots, dashes and underscores a file name may hold
// (accents dropped, anything else a dash), with its type's extension.
func downloadName(name, contentType string) string {
	ext := "." + files.DocumentExtensions[contentType]
	base := name
	for _, e := range []string{ext, ".jpeg"} {
		if len(base) >= len(e) && strings.EqualFold(base[len(base)-len(e):], e) && (e == ext || ext == ".jpg") {
			base = base[:len(base)-len(e)]
			break
		}
	}
	var b strings.Builder
	dash := false
	for _, r := range base {
		r = plainLetter(r)
		ok := r < 0x80 && (r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '.' || r == '_' || r == '-')
		if !ok {
			if !dash && b.Len() > 0 {
				b.WriteByte('-')
			}
			dash = true
			continue
		}
		b.WriteRune(r)
		dash = false
	}
	out := strings.Trim(b.String(), ".-")
	if len(out) > 90 {
		out = strings.Trim(out[:90], ".-")
	}
	if out == "" {
		out = "document"
	}
	return out + ext
}

// plainLetter is r without its accent, for the letters of English and
// French; any other rune is returned as it is.
func plainLetter(r rune) rune {
	const from, to = "àâäáãåçéèêëíìîïñóòôöõúùûüýÿÀÂÄÁÃÅÇÉÈÊËÍÌÎÏÑÓÒÔÖÕÚÙÛÜÝ", "aaaaaaceeeeiiiinooooouuuuyyAAAAAACEEEEIIIINOOOOOUUUUY"
	i := 0
	for _, f := range from {
		if f == r {
			return rune(to[i])
		}
		i++
	}
	return r
}

// AddDocument keeps a file on a case: a PDF, JPEG, PNG or HEIC picture of
// at most MaxDocumentBytes, by its bytes, whatever it claims to be.
func (s *Service) AddDocument(ctx context.Context, user auth.User, m tenants.Membership, caseID uuid.UUID, name string, data []byte) (Document, error) {
	if err := allowed(m, tenants.CaseWrite); err != nil {
		return Document{}, err
	}
	if s.files == nil {
		return Document{}, ErrNoFiles
	}
	name, err := cleanText("name", name, 1, maxDocumentNameRunes, false)
	if err != nil {
		return Document{}, err
	}
	switch {
	case len(data) == 0:
		return Document{}, required("file")
	case len(data) > MaxDocumentBytes:
		return Document{}, invalid("file", "file must be at most 5 MB.")
	}
	contentType := sniffDocument(data)
	if contentType == "" {
		return Document{}, invalid("file", "file must be a PDF, JPEG, PNG or HEIC file.")
	}
	id, err := uuid.NewV7()
	if err != nil {
		return Document{}, err
	}
	// The case must exist before its folder gets a file.
	err = database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		_, err := casesdb.New(tx).GetCase(ctx, caseID)
		return notFoundIfNoRows(err)
	})
	if err != nil {
		return Document{}, wrap("adding a document", err)
	}
	key, err := files.DocumentKey(m.Tenant.ID, caseID, id, contentType)
	if err != nil {
		return Document{}, err
	}
	status := ScanUnscanned
	if s.scanning {
		status = ScanPending
	}
	// The file first, then the row: a row never points at nothing. If the
	// row fails, the file goes.
	if err := s.files.Put(ctx, key, data); err != nil {
		return Document{}, fmt.Errorf("cases: keeping a document: %w", err)
	}
	var out Document
	err = database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := casesdb.New(tx)
		if _, err := q.GetCaseForUpdate(ctx, caseID); err != nil {
			return notFoundIfNoRows(err)
		}
		row, err := q.AddCaseDocument(ctx, casesdb.AddCaseDocumentParams{
			ID: id, CaseID: caseID, Name: name, FileKey: key, ContentType: contentType,
			ByteSize: int32(len(data)), ScanStatus: string(status), UploadedBy: user.ID, //nolint:gosec // at most MaxDocumentBytes
		})
		if err != nil {
			return err
		}
		if err := q.TouchCase(ctx, caseID); err != nil {
			return err
		}
		if err := recordEvent(ctx, q, caseID, user.ID, "document_added", map[string]Change{"document_id": {To: id}}); err != nil {
			return err
		}
		docs, err := toDocuments(ctx, tx, []casesdb.CaseDocument{row})
		if err != nil {
			return err
		}
		out = docs[0]
		return audit.Record(ctx, tx, audit.Event{
			TenantID: m.Tenant.ID, ActorUserID: user.ID, Action: "case_document.uploaded", EntityType: "case_document", EntityID: id,
			Metadata: map[string]any{"case_id": caseID, "content_type": contentType, "bytes": len(data)},
		})
	})
	if err != nil {
		if delErr := s.files.Delete(context.WithoutCancel(ctx), key); delErr != nil {
			err = errors.Join(err, delErr)
		}
		return Document{}, wrap("adding a document", err)
	}
	return out, nil
}

// ListDocuments returns one page of a case's documents, oldest first.
func (s *Service) ListDocuments(ctx context.Context, user auth.User, m tenants.Membership, caseID uuid.UUID, cursor string, limit int) ([]Document, string, error) {
	if err := allowed(m, tenants.CaseRead); err != nil {
		return nil, "", err
	}
	after, err := decodeCursor(cursor)
	if err != nil {
		return nil, "", err
	}
	size := pageSize(limit)
	var (
		out  []Document
		next string
	)
	err = database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := casesdb.New(tx)
		if _, err := q.GetCase(ctx, caseID); err != nil {
			return notFoundIfNoRows(err)
		}
		rows, err := q.ListCaseDocuments(ctx, casesdb.ListCaseDocumentsParams{
			CaseID: caseID, After: after, PageSize: int32(size) + 1, //nolint:gosec // size is at most MaxPageSize
		})
		if err != nil {
			return err
		}
		if len(rows) > size {
			rows = rows[:size]
			next = encodeCursor(rows[size-1].ID)
		}
		out, err = toDocuments(ctx, tx, rows)
		return err
	})
	if err != nil {
		return nil, "", wrap("listing documents", err)
	}
	return out, next, nil
}

// DocumentFileOf returns a link to a document for DocumentLinkLifetime,
// or the file itself when the store has no links, once its scan has
// passed. Every opening is audited.
func (s *Service) DocumentFileOf(ctx context.Context, user auth.User, m tenants.Membership, caseID, id uuid.UUID) (DocumentFile, error) {
	if err := allowed(m, tenants.CaseRead); err != nil {
		return DocumentFile{}, err
	}
	if s.files == nil {
		return DocumentFile{}, ErrNoFiles
	}
	var row casesdb.CaseDocument
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := casesdb.New(tx)
		if _, err := q.GetCase(ctx, caseID); err != nil {
			return notFoundIfNoRows(err)
		}
		var err error
		row, err = q.GetCaseDocument(ctx, casesdb.GetCaseDocumentParams{ID: id, CaseID: caseID})
		if err != nil {
			return notFoundIfNoRows(err)
		}
		if st := ScanStatus(row.ScanStatus); st != ScanClean && st != ScanUnscanned {
			return ErrNotReady
		}
		return audit.Record(ctx, tx, audit.Event{
			TenantID: m.Tenant.ID, ActorUserID: user.ID, Action: "case_document.downloaded", EntityType: "case_document", EntityID: id,
			Metadata: map[string]any{"case_id": caseID},
		})
	})
	if err != nil {
		return DocumentFile{}, wrap("opening a document", err)
	}
	name := downloadName(row.Name, row.ContentType)
	link, err := s.files.DownloadURL(ctx, row.FileKey, name, DocumentLinkLifetime)
	if err != nil {
		return DocumentFile{}, err
	}
	if link != "" {
		return DocumentFile{URL: link, FileName: name}, nil
	}
	data, err := s.files.Get(ctx, row.FileKey)
	if errors.Is(err, files.ErrNotFound) {
		return DocumentFile{}, ErrNotFound
	}
	return DocumentFile{Data: data, FileName: name}, err
}

// DeleteDocument deletes a document from a case. The purge removes it and
// its file as it does deleted cases (decision 0021's 90 days).
func (s *Service) DeleteDocument(ctx context.Context, user auth.User, m tenants.Membership, caseID, id uuid.UUID) error {
	if err := allowed(m, tenants.CaseDelete); err != nil {
		return err
	}
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := casesdb.New(tx)
		if _, err := q.GetCaseForUpdate(ctx, caseID); err != nil {
			return notFoundIfNoRows(err)
		}
		if _, err := q.DeleteCaseDocument(ctx, casesdb.DeleteCaseDocumentParams{
			ID: id, CaseID: caseID, DeletedBy: nullID(user.ID),
		}); err != nil {
			return notFoundIfNoRows(err)
		}
		if err := q.TouchCase(ctx, caseID); err != nil {
			return err
		}
		if err := recordEvent(ctx, q, caseID, user.ID, "document_deleted", map[string]Change{"document_id": {From: id}}); err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.Event{
			TenantID: m.Tenant.ID, ActorUserID: user.ID, Action: "case_document.deleted", EntityType: "case_document", EntityID: id,
			Metadata: map[string]any{"case_id": caseID},
		})
	})
	return wrap("deleting a document", err)
}

// RecordScan records a malware scan's result for the file under key. A
// key that is not a document's, or a document already scanned, changes
// nothing. An infected file is deleted at once; its row stays, so the
// case shows what happened.
func RecordScan(ctx context.Context, db DB, store files.Store, key string, status ScanStatus) error {
	switch status {
	case ScanClean, ScanInfected, ScanFailed:
	default:
		return fmt.Errorf("cases: %q is not a scan result", status)
	}
	tenantID, ok := files.TenantOfKey(key)
	if !ok || !strings.Contains(key, "/cases/") {
		return nil
	}
	recorded := false
	err := database.WithSystem(ctx, db, tenantID, func(tx pgx.Tx) error {
		row, err := casesdb.New(tx).RecordDocumentScan(ctx, casesdb.RecordDocumentScanParams{FileKey: key, ScanStatus: string(status)})
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		recorded = true
		if status != ScanInfected {
			return nil
		}
		return audit.Record(ctx, tx, audit.Event{
			TenantID: tenantID, Action: "case_document.infected", EntityType: "case_document", EntityID: row.ID,
			Metadata: map[string]any{"case_id": row.CaseID},
		})
	})
	if err != nil {
		return fmt.Errorf("cases: recording a scan: %w", err)
	}
	if recorded && status == ScanInfected && store != nil {
		if err := store.Delete(ctx, key); err != nil {
			return fmt.Errorf("cases: deleting an infected document: %w", err)
		}
	}
	return nil
}

func toDocuments(ctx context.Context, tx pgx.Tx, rows []casesdb.CaseDocument) ([]Document, error) {
	ids := make([]uuid.UUID, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.UploadedBy)
	}
	team, err := auth.People(ctx, tx, ids)
	if err != nil {
		return nil, err
	}
	out := make([]Document, len(rows))
	for i, row := range rows {
		out[i] = Document{
			ID: row.ID, Name: row.Name, ContentType: row.ContentType, ByteSize: int(row.ByteSize),
			ScanStatus: ScanStatus(row.ScanStatus), CreatedAt: row.CreatedAt,
		}
		if p, ok := team[row.UploadedBy]; ok {
			out[i].UploadedBy = &Teammate{ID: row.UploadedBy, DisplayName: p.DisplayName}
		}
	}
	return out, nil
}
