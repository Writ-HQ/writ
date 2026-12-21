package cases

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/Writ-HQ/writ/api/internal/audit"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/cases/casesdb"
	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/files"
	"github.com/Writ-HQ/writ/api/internal/mailin"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

// This file is email forwarded to a case (decision 0037). Each tenant has
// a secret forwarding address; a member who works on cases forwards a
// constituent's email to it from their own verified address, and Writ
// files it on the case its subject names, or keeps it to be filed by
// hand. Its attachments that are documents become the case's documents.

const (
	// UnfiledEmailKept is how long email no one has filed is kept before
	// the purge removes it.
	UnfiledEmailKept = 30 * 24 * time.Hour
	maxSubjectRunes  = 998
	maxBodyRunes     = 200000
)

// ErrNoInbound means this server does not receive email (no
// INBOUND_DOMAIN).
var ErrNoInbound = errors.New("cases: this server does not receive email")

// ErrAlreadyFiled means the email is on a case already.
var ErrAlreadyFiled = errors.New("cases: the email is filed already")

// Email is a forwarded email.
type Email struct {
	ID      uuid.UUID
	Subject string
	// ForwardedBy is nil when the member is gone.
	ForwardedBy *Teammate
	ReceivedAt  time.Time
	// CaseID and CaseNumber are zero while it waits to be filed.
	CaseID      uuid.UUID
	CaseNumber  int64
	Attachments []EmailAttachment
	// Text is set only by GetEmail and FileEmail.
	Text string
}

// EmailAttachment is a file that came with an email. Kept ones become
// documents when it is filed.
type EmailAttachment struct {
	Name        string `json:"name"`
	ContentType string `json:"content_type"`
	ByteSize    int    `json:"byte_size"`
	Kept        bool   `json:"kept"`
}

// WithInbound gives the service the domain email is received at, for
// showing the forwarding address. "" when this server receives none.
func (s *Service) WithInbound(domain string) *Service {
	s.inboundDomain = strings.ToLower(strings.TrimSpace(domain))
	return s
}

// Mailbox returns the tenant's forwarding address, made the first time.
func (s *Service) Mailbox(ctx context.Context, user auth.User, m tenants.Membership) (string, error) {
	if err := allowed(m, tenants.CaseWrite); err != nil {
		return "", err
	}
	if s.inboundDomain == "" {
		return "", ErrNoInbound
	}
	var local string
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := casesdb.New(tx)
		row, err := q.GetCaseMailbox(ctx)
		if err == nil {
			local = row.LocalPart
			return nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		lp, err := newLocalPart(m.Tenant.Slug)
		if err != nil {
			return err
		}
		row, err = q.CreateCaseMailbox(ctx, lp)
		if errors.Is(err, pgx.ErrNoRows) {
			// Made at the same moment by someone else.
			row, err = q.GetCaseMailbox(ctx)
		}
		if err != nil {
			return err
		}
		local = row.LocalPart
		return nil
	})
	if err != nil {
		return "", wrap("reading the mailbox", err)
	}
	return local + "@" + s.inboundDomain, nil
}

// RotateMailbox gives the tenant a new forwarding address; the old one
// stops working at once.
func (s *Service) RotateMailbox(ctx context.Context, user auth.User, m tenants.Membership) (string, error) {
	if err := allowed(m, tenants.MailSettingsManage); err != nil {
		return "", err
	}
	if s.inboundDomain == "" {
		return "", ErrNoInbound
	}
	if _, err := s.Mailbox(ctx, user, m); err != nil {
		return "", err
	}
	lp, err := newLocalPart(m.Tenant.Slug)
	if err != nil {
		return "", err
	}
	err = database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		row, err := casesdb.New(tx).RotateCaseMailbox(ctx, lp)
		if err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.Event{
			TenantID: m.Tenant.ID, ActorUserID: user.ID, Action: "case_mailbox.rotated", EntityType: "case_mailbox", EntityID: row.ID,
		})
	})
	if err != nil {
		return "", wrap("changing the mailbox", err)
	}
	return lp + "@" + s.inboundDomain, nil
}

// newLocalPart is a forwarding address's part before the @: the tenant's
// slug, so the team recognises it, and 12 random characters, so no one
// can guess it.
func newLocalPart(slug string) (string, error) {
	const alphabet = "abcdefghijkmnpqrstuvwxyz23456789"
	b := make([]byte, 12)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	for i := range b {
		b[i] = alphabet[int(b[i])%len(alphabet)]
	}
	prefix := strings.Trim(nonAddress.ReplaceAllString(strings.ToLower(slug), "-"), "-")
	if len(prefix) > 40 {
		prefix = strings.Trim(prefix[:40], "-")
	}
	if prefix == "" {
		prefix = "cases"
	}
	return prefix + "-" + string(b), nil
}

var nonAddress = regexp.MustCompile(`[^a-z0-9]+`)

// caseNumberInSubject finds "[Case #12]" or "[Dossier no 12]" (n°, nº,
// #) in a subject; 0 for none.
var caseNumberPattern = regexp.MustCompile(`(?i)\[\s*(?:case|dossier)\s*(?:#|no\.?|n°|nº)?\s*(\d{1,12})\s*\]`)

func caseNumberInSubject(subject string) int64 {
	m := caseNumberPattern.FindStringSubmatch(subject)
	if m == nil {
		return 0
	}
	n, err := strconv.ParseInt(m[1], 10, 64)
	if err != nil {
		return 0
	}
	return n
}

// Inbound is a message as it arrived (package mailin).
type Inbound = mailin.Inbound

// Receiver files forwarded email. It runs in the worker.
type Receiver struct {
	DB     DB
	Files  files.Store
	Domain string
	// Scanning is whether documents wait for the malware scan.
	Scanning bool
	Logger   *slog.Logger
	// OnUnfiled, if set, runs in the transaction that records an email
	// waiting to be filed: the intake assistant queues itself there
	// (decision 0096). Ids only.
	OnUnfiled func(ctx context.Context, tx pgx.Tx, tenantID, emailID, forwardedBy uuid.UUID) error
	// OnFiled, if set, runs in the transaction that files an email on a
	// case by its subject: the case agent looks again (decision 0098).
	OnFiled ChangeHook
}

// The reasons a message is refused, for the log and the audit log.
const (
	refusedNoMailbox     = "no_mailbox"
	refusedUnverified    = "not_authenticated"
	refusedUnreadable    = "unreadable"
	refusedNotTeam       = "not_a_member"
	refusedAlreadyHadOne = "duplicate"
)

// Receive deals with one message. nil means it is done with, filed, kept
// or refused; an error means it should be tried again.
func (r *Receiver) Receive(ctx context.Context, in Inbound) error {
	tenantID, err := r.findTenant(ctx, in.Recipients)
	if err != nil {
		return err
	}
	if tenantID == uuid.Nil {
		r.Logger.Warn("case email: refused", "reason", refusedNoMailbox)
		return nil
	}
	if !in.Verdicts.Trusted() {
		return r.refuse(ctx, tenantID, refusedUnverified)
	}
	msg, err := mailin.Parse(in.Raw)
	if err != nil {
		return r.refuse(ctx, tenantID, refusedUnreadable)
	}
	var (
		sender uuid.UUID
		kase   *casesdb.Case
	)
	err = database.WithSystem(ctx, r.DB, tenantID, func(tx pgx.Tx) error {
		ids, err := auth.ActiveUsersWithEmail(ctx, tx, msg.From)
		if err != nil {
			return err
		}
		roles, err := tenants.ActiveRoles(ctx, tx, ids)
		if err != nil {
			return err
		}
		for _, id := range ids {
			if role, ok := roles[id]; ok && role.Can(tenants.CaseWrite) {
				sender = id
				break
			}
		}
		if n := caseNumberInSubject(msg.Subject); n > 0 && sender != uuid.Nil {
			c, err := casesdb.New(tx).GetCaseByNumber(ctx, n)
			if err == nil {
				kase = &c
			} else if !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("cases: reading the sender: %w", err)
	}
	if sender == uuid.Nil {
		return r.refuse(ctx, tenantID, refusedNotTeam)
	}

	id, err := uuid.NewV7()
	if err != nil {
		return err
	}
	attachments, kept := sortAttachments(msg.Attachments)
	listed, err := json.Marshal(attachments)
	if err != nil {
		return err
	}
	params := casesdb.AddCaseEmailParams{
		ID: id, ForwardedBy: sender, MessageID: msg.MessageID,
		Subject: mailin.Truncate(msg.Subject, maxSubjectRunes), Body: mailin.Truncate(msg.Text, maxBodyRunes),
		Attachments: listed, ReceivedAt: time.Now(),
	}
	var (
		putKeys []string
		docs    []keptFile
	)
	if kase != nil {
		params.CaseID = uuid.NullUUID{UUID: kase.ID, Valid: true}
		params.FiledBy = uuid.NullUUID{UUID: sender, Valid: true}
		if docs, err = putDocuments(ctx, r.Files, tenantID, kase.ID, kept); err != nil {
			return err
		}
		for _, d := range docs {
			putKeys = append(putKeys, d.key)
		}
	} else {
		key := files.MailKey(tenantID, id)
		params.FileKey = &key
		if err := r.Files.Put(ctx, key, in.Raw); err != nil {
			return fmt.Errorf("cases: keeping an email: %w", err)
		}
		putKeys = append(putKeys, key)
	}
	duplicate := false
	err = database.WithSystem(ctx, r.DB, tenantID, func(tx pgx.Tx) error {
		q := casesdb.New(tx)
		row, err := q.AddCaseEmail(ctx, params)
		if errors.Is(err, pgx.ErrNoRows) {
			duplicate = true
			return nil
		}
		if err != nil {
			return err
		}
		if kase != nil {
			if err := fileOn(ctx, tx, q, tenantID, kase.ID, sender, row.ID, docs, r.status()); err != nil {
				return err
			}
			if r.OnFiled != nil {
				if err := r.OnFiled(ctx, tx, tenantID, kase.ID); err != nil {
					return err
				}
			}
		} else if r.OnUnfiled != nil {
			if err := r.OnUnfiled(ctx, tx, tenantID, row.ID, sender); err != nil {
				return err
			}
		}
		return audit.Record(ctx, tx, audit.Event{
			TenantID: tenantID, ActorUserID: sender, Action: "case_email.received", EntityType: "case_email", EntityID: row.ID,
			Metadata: map[string]any{"filed": kase != nil, "attachments": len(attachments), "documents": len(docs)},
		})
	})
	if err != nil || duplicate {
		if delErr := r.Files.Delete(context.WithoutCancel(ctx), putKeys...); delErr != nil {
			err = errors.Join(err, delErr)
		}
	}
	if err != nil {
		return fmt.Errorf("cases: recording an email: %w", err)
	}
	if duplicate {
		r.Logger.Info("case email: already received", "reason", refusedAlreadyHadOne, "tenant_id", tenantID)
		return nil
	}
	r.Logger.Info("case email: received", "tenant_id", tenantID, "email_id", id, "filed", kase != nil, "documents", len(docs))
	return nil
}

func (r *Receiver) status() ScanStatus {
	if r.Scanning {
		return ScanPending
	}
	return ScanUnscanned
}

// findTenant finds the tenant of the first recipient that is a mailbox at
// the domain.
func (r *Receiver) findTenant(ctx context.Context, recipients []string) (uuid.UUID, error) {
	for _, rcpt := range recipients {
		at := strings.LastIndexByte(rcpt, '@')
		if at < 1 || !strings.EqualFold(strings.Trim(rcpt[at+1:], "> "), r.Domain) {
			continue
		}
		local := strings.ToLower(strings.Trim(rcpt[:at], "< "))
		if plus := strings.IndexByte(local, '+'); plus >= 0 {
			local = local[:plus]
		}
		var found uuid.UUID
		err := database.WithSystem(ctx, r.DB, uuid.Nil, func(tx pgx.Tx) error {
			var err error
			found, err = casesdb.New(tx).FindCaseMailbox(ctx, local)
			return err
		})
		if err != nil {
			return uuid.Nil, fmt.Errorf("cases: finding a mailbox: %w", err)
		}
		if found != uuid.Nil {
			return found, nil
		}
	}
	return uuid.Nil, nil
}

// refuse records that mail to the tenant's mailbox was refused, and why,
// so a member wondering where their email went can be told.
func (r *Receiver) refuse(ctx context.Context, tenantID uuid.UUID, reason string) error {
	r.Logger.Warn("case email: refused", "reason", reason, "tenant_id", tenantID)
	err := database.WithSystem(ctx, r.DB, tenantID, func(tx pgx.Tx) error {
		return audit.Record(ctx, tx, audit.Event{
			TenantID: tenantID, Action: "case_email.refused", EntityType: "tenant", EntityID: tenantID,
			Metadata: map[string]any{"reason": reason},
		})
	})
	if err != nil {
		return fmt.Errorf("cases: recording a refused email: %w", err)
	}
	return nil
}

// sortAttachments lists every attachment, and returns those that can be
// documents: PDF, JPEG, PNG or HEIC by their bytes, at most 5 MB.
func sortAttachments(in []mailin.Attachment) ([]EmailAttachment, []mailin.Attachment) {
	listed := make([]EmailAttachment, 0, len(in))
	var kept []mailin.Attachment
	for _, a := range in {
		ct := sniffDocument(a.Data)
		ok := ct != "" && len(a.Data) <= MaxDocumentBytes
		if ok {
			a.ContentType = ct
			kept = append(kept, a)
		}
		listed = append(listed, EmailAttachment{
			Name: attachmentName(a.Name), ContentType: plainType(a.ContentType), ByteSize: len(a.Data), Kept: ok,
		})
	}
	return listed, kept
}

func attachmentName(name string) string {
	clean, err := cleanText("name", name, 1, maxDocumentNameRunes, false)
	if err != nil {
		return "Attachment"
	}
	return clean
}

var typePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9.+-]{0,60}/[a-z0-9][a-z0-9.+-]{0,60}$`)

func plainType(t string) string {
	t = strings.ToLower(strings.TrimSpace(t))
	if !typePattern.MatchString(t) {
		return "application/octet-stream"
	}
	return t
}

// keptFile is an attachment written to a case's folder, before its row.
type keptFile struct {
	id                     uuid.UUID
	key, name, contentType string
	size                   int
}

// putDocuments writes attachments that are documents into a case's folder.
// On failure none is left.
func putDocuments(ctx context.Context, store files.Store, tenantID, caseID uuid.UUID, in []mailin.Attachment) ([]keptFile, error) {
	var out []keptFile
	for _, a := range in {
		id, err := uuid.NewV7()
		if err != nil {
			return nil, err
		}
		key, err := files.DocumentKey(tenantID, caseID, id, a.ContentType)
		if err == nil {
			err = store.Put(ctx, key, a.Data)
		}
		if err != nil {
			keys := make([]string, len(out))
			for i, d := range out {
				keys[i] = d.key
			}
			return nil, errors.Join(fmt.Errorf("cases: keeping an attachment: %w", err), store.Delete(context.WithoutCancel(ctx), keys...))
		}
		out = append(out, keptFile{id: id, key: key, name: attachmentName(a.Name), contentType: a.ContentType, size: len(a.Data)})
	}
	return out, nil
}

// fileOn records an email filed on a case, with the documents made from
// its attachments, in the case's history and the audit log.
func fileOn(ctx context.Context, tx pgx.Tx, q *casesdb.Queries, tenantID, caseID, actor, emailID uuid.UUID, docs []keptFile, status ScanStatus) error {
	if _, err := q.GetCaseForUpdate(ctx, caseID); err != nil {
		return notFoundIfNoRows(err)
	}
	if err := recordEvent(ctx, q, caseID, actor, "email_filed", map[string]Change{"email_id": {To: emailID}}); err != nil {
		return err
	}
	for _, d := range docs {
		if _, err := q.AddCaseDocument(ctx, casesdb.AddCaseDocumentParams{
			ID: d.id, CaseID: caseID, Name: d.name, FileKey: d.key, ContentType: d.contentType,
			ByteSize: int32(d.size), ScanStatus: string(status), UploadedBy: actor, //nolint:gosec // at most MaxDocumentBytes
		}); err != nil {
			return err
		}
		if err := recordEvent(ctx, q, caseID, actor, "document_added", map[string]Change{"document_id": {To: d.id}}); err != nil {
			return err
		}
		if err := audit.Record(ctx, tx, audit.Event{
			TenantID: tenantID, ActorUserID: actor, Action: "case_document.uploaded", EntityType: "case_document", EntityID: d.id,
			Metadata: map[string]any{"case_id": caseID, "content_type": d.contentType, "bytes": d.size, "email_id": emailID},
		}); err != nil {
			return err
		}
	}
	return q.TouchCase(ctx, caseID)
}

// ListEmails returns one page of forwarded email, newest first: filed nil
// for all, false for those waiting to be filed; caseID for one case's.
func (s *Service) ListEmails(ctx context.Context, user auth.User, m tenants.Membership, filed *bool, caseID uuid.UUID, cursor string, limit int) ([]Email, string, error) {
	if err := allowed(m, tenants.CaseRead); err != nil {
		return nil, "", err
	}
	before, err := decodeCursor(cursor)
	if err != nil {
		return nil, "", err
	}
	size := pageSize(limit)
	var (
		out  []Email
		next string
	)
	err = database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := casesdb.New(tx)
		if caseID != uuid.Nil {
			if _, err := q.GetCase(ctx, caseID); err != nil {
				return notFoundIfNoRows(err)
			}
		}
		params := casesdb.ListCaseEmailsParams{
			CaseID: nullID(caseID), Before: before, PageSize: int32(size) + 1, //nolint:gosec // size is at most MaxPageSize
		}
		if filed != nil {
			params.Filed = pgtype.Bool{Bool: *filed, Valid: true}
		}
		rows, err := q.ListCaseEmails(ctx, params)
		if err != nil {
			return err
		}
		if len(rows) > size {
			rows = rows[:size]
			next = encodeCursor(rows[size-1].ID)
		}
		out, err = toEmails(ctx, tx, q, rows, false)
		return err
	})
	if err != nil {
		return nil, "", wrap("listing email", err)
	}
	return out, next, nil
}

// GetEmail returns one forwarded email with its text.
func (s *Service) GetEmail(ctx context.Context, user auth.User, m tenants.Membership, id uuid.UUID) (Email, error) {
	if err := allowed(m, tenants.CaseRead); err != nil {
		return Email{}, err
	}
	var out Email
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := casesdb.New(tx)
		row, err := q.GetCaseEmail(ctx, id)
		if err != nil {
			return notFoundIfNoRows(err)
		}
		got, err := toEmails(ctx, tx, q, []casesdb.CaseEmail{row}, true)
		if err != nil {
			return err
		}
		out = got[0]
		return nil
	})
	if err != nil {
		return Email{}, wrap("reading an email", err)
	}
	return out, nil
}

// FileEmail files an email waiting to be filed on the case with that
// number. Its attachments that are documents become the case's.
func (s *Service) FileEmail(ctx context.Context, user auth.User, m tenants.Membership, id uuid.UUID, caseNumber int64) (Email, error) {
	if err := allowed(m, tenants.CaseWrite); err != nil {
		return Email{}, err
	}
	if caseNumber < 1 {
		return Email{}, invalid("case_number", "case_number must be a case's number.")
	}
	if s.files == nil {
		return Email{}, ErrNoFiles
	}
	var (
		row  casesdb.CaseEmail
		kase casesdb.Case
	)
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := casesdb.New(tx)
		var err error
		if row, err = q.GetCaseEmail(ctx, id); err != nil {
			return notFoundIfNoRows(err)
		}
		if row.CaseID.Valid {
			return ErrAlreadyFiled
		}
		kase, err = q.GetCaseByNumber(ctx, caseNumber)
		if errors.Is(err, pgx.ErrNoRows) {
			return invalid("case_number", "there is no case with that number.")
		}
		return err
	})
	if err != nil {
		return Email{}, wrap("filing an email", err)
	}
	raw, err := s.files.Get(ctx, *row.FileKey)
	if err != nil {
		return Email{}, fmt.Errorf("cases: reading a kept email: %w", err)
	}
	var kept []mailin.Attachment
	if msg, err := mailin.Parse(raw); err == nil {
		_, kept = sortAttachments(msg.Attachments)
	}
	docs, err := putDocuments(ctx, s.files, m.Tenant.ID, kase.ID, kept)
	if err != nil {
		return Email{}, err
	}
	status := ScanUnscanned
	if s.scanning {
		status = ScanPending
	}
	var out Email
	err = database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := casesdb.New(tx)
		filed, err := q.FileCaseEmail(ctx, casesdb.FileCaseEmailParams{
			CaseID: nullID(kase.ID), FiledBy: nullID(user.ID), ID: id,
		})
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrAlreadyFiled
		}
		if err != nil {
			return err
		}
		if err := fileOn(ctx, tx, q, m.Tenant.ID, kase.ID, user.ID, id, docs, status); err != nil {
			return err
		}
		if err := s.changed(ctx, tx, m.Tenant.ID, kase.ID); err != nil {
			return err
		}
		got, err := toEmails(ctx, tx, q, []casesdb.CaseEmail{filed}, true)
		if err != nil {
			return err
		}
		out = got[0]
		return audit.Record(ctx, tx, audit.Event{
			TenantID: m.Tenant.ID, ActorUserID: user.ID, Action: "case_email.filed", EntityType: "case_email", EntityID: id,
			Metadata: map[string]any{"case_id": kase.ID, "documents": len(docs)},
		})
	})
	if err != nil {
		keys := make([]string, len(docs))
		for i, d := range docs {
			keys[i] = d.key
		}
		if delErr := s.files.Delete(context.WithoutCancel(ctx), keys...); delErr != nil {
			err = errors.Join(err, delErr)
		}
		return Email{}, wrap("filing an email", err)
	}
	// The row has let go of the message; the file goes too. If this
	// fails the purge's lifecycle backstop removes it.
	_ = s.files.Delete(context.WithoutCancel(ctx), *row.FileKey)
	return out, nil
}

// DeleteEmail deletes a forwarded email. Documents made from it stay.
func (s *Service) DeleteEmail(ctx context.Context, user auth.User, m tenants.Membership, id uuid.UUID) error {
	if err := allowed(m, tenants.CaseDelete); err != nil {
		return err
	}
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		if _, err := casesdb.New(tx).DeleteCaseEmail(ctx, casesdb.DeleteCaseEmailParams{DeletedBy: nullID(user.ID), ID: id}); err != nil {
			return notFoundIfNoRows(err)
		}
		return audit.Record(ctx, tx, audit.Event{
			TenantID: m.Tenant.ID, ActorUserID: user.ID, Action: "case_email.deleted", EntityType: "case_email", EntityID: id,
		})
	})
	return wrap("deleting an email", err)
}

func toEmails(ctx context.Context, tx pgx.Tx, q *casesdb.Queries, rows []casesdb.CaseEmail, withText bool) ([]Email, error) {
	ids := make([]uuid.UUID, 0, len(rows))
	numbers := map[uuid.UUID]int64{}
	for _, row := range rows {
		ids = append(ids, row.ForwardedBy)
		if row.CaseID.Valid {
			numbers[row.CaseID.UUID] = 0
		}
	}
	for caseID := range numbers {
		c, err := q.GetCase(ctx, caseID)
		if err == nil {
			numbers[caseID] = c.Number
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return nil, err
		}
	}
	team, err := auth.People(ctx, tx, ids)
	if err != nil {
		return nil, err
	}
	out := make([]Email, len(rows))
	for i, row := range rows {
		e := Email{ID: row.ID, Subject: row.Subject, ReceivedAt: row.ReceivedAt, Attachments: []EmailAttachment{}}
		if err := json.Unmarshal(row.Attachments, &e.Attachments); err != nil {
			return nil, fmt.Errorf("decoding an email's attachments: %w", err)
		}
		if p, ok := team[row.ForwardedBy]; ok {
			e.ForwardedBy = &Teammate{ID: row.ForwardedBy, DisplayName: p.DisplayName}
		}
		if row.CaseID.Valid {
			e.CaseID, e.CaseNumber = row.CaseID.UUID, numbers[row.CaseID.UUID]
		}
		if withText {
			e.Text = row.Body
		}
		out[i] = e
	}
	return out, nil
}
