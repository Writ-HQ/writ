// Package exports writes people to a spreadsheet that an owner or admin
// downloads (decision 0020): everyone, or the people a list matches. A
// background job writes the file; the person who asked for it may
// download it for Lifetime, after which another job empties it. Asking
// for an export and downloading it are both recorded in the audit log.
//
// It owns the exports table. People are read through package contacts.
// The file is kept in a files.Store (decision 0032) under the key the
// row records. It is personal data: never log it.
package exports

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/riverqueue/river"

	"github.com/Writ-HQ/writ/api/internal/audit"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/contacts"
	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/exports/exportsdb"
	"github.com/Writ-HQ/writ/api/internal/files"
	"github.com/Writ-HQ/writ/api/internal/geo"
	"github.com/Writ-HQ/writ/api/internal/jobs"
	"github.com/Writ-HQ/writ/api/internal/memberships"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

var (
	// ErrNotFound means the export, or the list to export, does not exist
	// in the tenant.
	ErrNotFound = errors.New("exports: not found")
	// ErrForbidden means the caller's role does not allow this, or the
	// export is someone else's to download.
	ErrForbidden = errors.New("exports: not allowed")
	// ErrInvalidCursor means the pagination cursor was not one this
	// service issued.
	ErrInvalidCursor = errors.New("exports: invalid cursor")
	// ErrNotReady means the file cannot be downloaded: it is still being
	// written, the export failed, or its time is up.
	ErrNotReady = errors.New("exports: the file is not available")
)

// InvalidError reports input that failed validation.
type InvalidError struct {
	Field   string
	Message string
}

func (e *InvalidError) Error() string { return "exports: " + e.Message }

// Status is where an export is.
type Status string

// The statuses.
const (
	StatusPreparing Status = "preparing"
	StatusReady     Status = "ready"
	StatusFailed    Status = "failed"
	StatusExpired   Status = "expired"
)

// Failure is why an export failed.
type Failure string

// The failures.
const (
	// FailureTooLarge: the file would be larger than MaxFileBytes.
	FailureTooLarge Failure = "too_large"
	// FailureNotAllowed: the person who asked is no longer an owner or
	// admin.
	FailureNotAllowed Failure = "not_allowed"
	// FailureListDeleted: the list was deleted before the file was written.
	FailureListDeleted Failure = "list_deleted"
	// FailureError: the job failed every attempt.
	FailureError Failure = "error"
)

// Export is one export.
type Export struct {
	ID     uuid.UUID
	Status Status
	// ListID is the list exported, or uuid.Nil for everyone.
	ListID   uuid.UUID
	Language string
	// PeopleCount and SizeBytes are set when the file is ready.
	PeopleCount *int
	SizeBytes   *int
	Failure     Failure
	ReadyAt     *time.Time
	ExpiresAt   *time.Time
	CreatedBy   uuid.UUID
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// Limits.
const (
	// MaxFileBytes is the largest file an export writes.
	MaxFileBytes = 50 << 20
	// Lifetime is how long a file can be downloaded once it is ready.
	Lifetime        = 24 * time.Hour
	DefaultPageSize = 25
	MaxPageSize     = 100
	// batchSize is how many people the job reads at a time.
	batchSize = 500
	// LinkLifetime is how long a download link works once issued.
	LinkLifetime = 5 * time.Minute
)

// DB is what the service needs from the database.
type DB interface {
	database.Beginner
}

// Service implements the exports module.
type Service struct {
	db       DB
	inserter jobs.Inserter
	files    files.Store
	now      func() time.Time
}

// NewService returns a Service. db is the application pool; inserter
// enqueues the job that writes the file; store keeps the files.
func NewService(db DB, inserter jobs.Inserter, store files.Store) *Service {
	return &Service{db: db, inserter: inserter, files: store, now: time.Now}
}

// Create asks for an export of everyone, or of the people the list listID
// matches when it is not uuid.Nil. language is "en" or "fr", or "" for the
// caller's own. The file is written in the background.
func (s *Service) Create(ctx context.Context, user auth.User, m tenants.Membership, listID uuid.UUID, language string) (Export, error) {
	if !m.Role.Can(tenants.ExportManage) {
		return Export{}, ErrForbidden
	}
	if language == "" {
		language = "en"
		if user.Locale == "fr" {
			language = "fr"
		}
	}
	if language != "en" && language != "fr" {
		return Export{}, &InvalidError{Field: "language", Message: "language must be en or fr."}
	}
	var out Export
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		list := uuid.NullUUID{UUID: listID, Valid: listID != uuid.Nil}
		if list.Valid {
			live, err := contacts.LiveList(ctx, tx, listID)
			if err != nil {
				return err
			}
			if !live {
				return &InvalidError{Field: "list_id", Message: "list_id is not one of this tenant's lists."}
			}
		}
		row, err := exportsdb.New(tx).CreateExport(ctx, exportsdb.CreateExportParams{
			ListID: list, Language: language, CreatedBy: user.ID,
		})
		if err != nil {
			return err
		}
		metadata := map[string]any{"language": language}
		if list.Valid {
			metadata["list_id"] = listID
		}
		if err := audit.Record(ctx, tx, audit.Event{
			TenantID: m.Tenant.ID, ActorUserID: user.ID, Action: "export.requested", EntityType: "export",
			EntityID: row.ID, Metadata: metadata,
		}); err != nil {
			return err
		}
		if _, err := s.inserter.InsertTx(ctx, tx, PrepareArgs{TenantID: m.Tenant.ID, ExportID: row.ID, UserID: user.ID}, nil); err != nil {
			return fmt.Errorf("enqueueing the export: %w", err)
		}
		out = toExport(exportsdb.GetExportRow(row), s.now())
		return nil
	})
	if err != nil {
		return Export{}, wrap("creating an export", err)
	}
	return out, nil
}

// GetExport returns one export.
func (s *Service) GetExport(ctx context.Context, user auth.User, m tenants.Membership, id uuid.UUID) (Export, error) {
	if !m.Role.Can(tenants.ExportManage) {
		return Export{}, ErrForbidden
	}
	var out Export
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		row, err := exportsdb.New(tx).GetExport(ctx, id)
		if err != nil {
			return notFoundIfNoRows(err)
		}
		out = toExport(row, s.now())
		return nil
	})
	if err != nil {
		return Export{}, wrap("reading an export", err)
	}
	return out, nil
}

// ListExports returns one page of the tenant's exports, newest first,
// whoever asked for them.
func (s *Service) ListExports(ctx context.Context, user auth.User, m tenants.Membership, cursor string, limit int) ([]Export, string, error) {
	if !m.Role.Can(tenants.ExportManage) {
		return nil, "", ErrForbidden
	}
	after, err := decodeCursor(cursor)
	if err != nil {
		return nil, "", err
	}
	size := DefaultPageSize
	if limit > 0 {
		size = min(limit, MaxPageSize)
	}
	var (
		out  []Export
		next string
	)
	err = database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		rows, err := exportsdb.New(tx).ListExports(ctx, exportsdb.ListExportsParams{
			After: after, PageSize: int32(size) + 1, //nolint:gosec // size is at most MaxPageSize
		})
		if err != nil {
			return err
		}
		if len(rows) > size {
			rows = rows[:size]
			next = encodeCursor(rows[size-1].ID)
		}
		out = make([]Export, len(rows))
		for i, row := range rows {
			out[i] = toExport(exportsdb.GetExportRow(row), s.now())
		}
		return nil
	})
	if err != nil {
		return nil, "", wrap("listing exports", err)
	}
	return out, next, nil
}

// Download is how to get an export's file: a link (URL) that works for
// LinkLifetime, or, from a store with no links, the file itself (Data).
type Download struct {
	Export Export
	// Name is what the file is called, for example
	// writ-people-2026-12-02.csv.
	Name string
	URL  string
	Data []byte
}

// File gives the file of a ready export, to the person who asked for it
// only, and records the download in the audit log.
func (s *Service) File(ctx context.Context, user auth.User, m tenants.Membership, id uuid.UUID) (Download, error) {
	if !m.Role.Can(tenants.ExportManage) {
		return Download{}, ErrForbidden
	}
	var out Download
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := exportsdb.New(tx)
		row, err := q.GetExport(ctx, id)
		if err != nil {
			return notFoundIfNoRows(err)
		}
		if row.CreatedBy != user.ID {
			return ErrForbidden
		}
		out.Export = toExport(row, s.now())
		if out.Export.Status != StatusReady {
			return ErrNotReady
		}
		key, err := q.GetExportFile(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotReady
		}
		if err != nil {
			return err
		}
		out.Name = fileName(out.Export)
		// The link or the file is had before the download is recorded, so
		// a failure records nothing.
		if out.URL, err = s.files.DownloadURL(ctx, key, out.Name, LinkLifetime); err != nil {
			return err
		}
		if out.URL == "" {
			out.Data, err = s.files.Get(ctx, key)
			if errors.Is(err, files.ErrNotFound) {
				return ErrNotReady
			}
			if err != nil {
				return err
			}
		}
		return audit.Record(ctx, tx, audit.Event{
			TenantID: m.Tenant.ID, ActorUserID: user.ID, Action: "export.downloaded", EntityType: "export",
			EntityID: id, Metadata: map[string]any{"people": out.Export.PeopleCount},
		})
	})
	if err != nil {
		return Download{}, wrap("downloading an export", err)
	}
	return out, nil
}

// fileName names an export's file by what it holds and the day it was
// asked for.
func fileName(e Export) string {
	what := "people"
	if e.ListID != uuid.Nil {
		what = "list"
	}
	return "writ-" + what + "-" + e.CreatedAt.UTC().Format("2006-01-02") + ".csv"
}

// PrepareArgs is the job that writes an export's file. It names the
// tenant, the export and the person who asked for it, and nothing else.
type PrepareArgs struct {
	TenantID uuid.UUID `json:"tenant_id"`
	ExportID uuid.UUID `json:"export_id"`
	UserID   uuid.UUID `json:"user_id"`
}

// Kind is the job's name.
func (PrepareArgs) Kind() string { return "export.prepare" }

// InsertOpts tries three times: the file is written in one transaction,
// so trying again is safe.
func (PrepareArgs) InsertOpts() river.InsertOpts { return river.InsertOpts{MaxAttempts: 3} }

// PrepareWorker writes an export's file, as the person who asked for it.
type PrepareWorker struct {
	river.WorkerDefaults[PrepareArgs]
	DB    DB
	Files files.Store
	// Now is the clock; nil means time.Now.
	Now func() time.Time
}

// Timeout allows for a large tenant.
func (w *PrepareWorker) Timeout(*river.Job[PrepareArgs]) time.Duration { return 10 * time.Minute }

// Work writes the file. An export no longer preparing is left alone, so a
// job that runs twice writes once. If the last attempt fails, the export
// is marked failed.
func (w *PrepareWorker) Work(ctx context.Context, job *river.Job[PrepareArgs]) error {
	a := job.Args
	now := time.Now
	if w.Now != nil {
		now = w.Now
	}
	err := database.WithTenant(ctx, w.DB, a.TenantID, a.UserID, func(tx pgx.Tx) error {
		return prepare(ctx, tx, w.Files, a, now())
	})
	if err != nil {
		// A file written before the transaction failed belongs to no
		// export. (The bucket's lifecycle rule removes any left anyway.)
		err = errors.Join(err, w.Files.Delete(context.WithoutCancel(ctx), files.ExportKey(a.TenantID, a.ExportID)))
	}
	if err != nil && job.Attempt >= job.MaxAttempts {
		failErr := database.WithTenant(ctx, w.DB, a.TenantID, a.UserID, func(tx pgx.Tx) error {
			return fail(ctx, exportsdb.New(tx), a.ExportID, FailureError)
		})
		return errors.Join(err, failErr)
	}
	return err
}

func prepare(ctx context.Context, tx pgx.Tx, store files.Store, a PrepareArgs, now time.Time) error {
	q := exportsdb.New(tx)
	row, err := q.GetExportForUpdate(ctx, a.ExportID)
	if err != nil {
		return err
	}
	if Status(row.Status) != StatusPreparing {
		return nil
	}
	// The role is checked again: someone who stopped being an owner or
	// admin since asking gets nothing.
	roles, err := tenants.ActiveRoles(ctx, tx, []uuid.UUID{a.UserID})
	if err != nil {
		return err
	}
	if role, ok := roles[a.UserID]; !ok || !role.Can(tenants.ExportManage) {
		return fail(ctx, q, a.ExportID, FailureNotAllowed)
	}
	kind, err := tenants.KindOf(ctx, tx)
	if err != nil {
		return err
	}
	fields, err := contacts.ExportFields(ctx, tx)
	if err != nil {
		return err
	}
	sheet := newSheet(row.Language, fields, MaxFileBytes)
	if kind.Has(tenants.PackNonprofit) {
		today, err := tenants.TodayOf(ctx, tx, now)
		if err != nil {
			return err
		}
		sheet.held = func(ids []uuid.UUID) (map[uuid.UUID][]memberships.Exported, error) {
			return memberships.ExportedOf(ctx, tx, ids, today)
		}
	}
	hasRidings, err := geo.HasBoundaries(ctx, tx)
	if err != nil {
		return err
	}
	if hasRidings {
		sheet.ridings = func(households []uuid.UUID) (map[uuid.UUID][2]string, error) {
			return geo.RidingNames(ctx, tx, households)
		}
	}
	err = contacts.EachPerson(ctx, tx, row.ListID.UUID, batchSize, sheet.add)
	switch {
	case errors.Is(err, contacts.ErrNotFound):
		return fail(ctx, q, a.ExportID, FailureListDeleted)
	case errors.Is(err, errTooLarge):
		return fail(ctx, q, a.ExportID, FailureTooLarge)
	case err != nil:
		return err
	}
	file, err := sheet.bytes(kind == tenants.KindOffice)
	if errors.Is(err, errTooLarge) {
		return fail(ctx, q, a.ExportID, FailureTooLarge)
	}
	if err != nil {
		return err
	}
	key := files.ExportKey(a.TenantID, a.ExportID)
	if err := store.Put(ctx, key, file); err != nil {
		return err
	}
	expires := now.Add(Lifetime)
	if _, err := q.SetReady(ctx, exportsdb.SetReadyParams{
		ID: a.ExportID, FileKey: &key, PeopleCount: int4(len(sheet.rows)), SizeBytes: int4(len(file)),
		ReadyAt: &now, ExpiresAt: &expires,
	}); err != nil {
		return err
	}
	client, err := river.ClientFromContextSafely[pgx.Tx](ctx)
	if err != nil {
		return fmt.Errorf("exports: no job client to enqueue the expiry: %w", err)
	}
	_, err = client.InsertTx(ctx, tx, ExpireArgs(a), &river.InsertOpts{ScheduledAt: expires})
	return err
}

func fail(ctx context.Context, q *exportsdb.Queries, id uuid.UUID, why Failure) error {
	return q.SetFailed(ctx, exportsdb.SetFailedParams{ID: id, Failure: ptr(string(why))})
}

// ExpireArgs is the job that empties an export's file when its time is
// up. It is enqueued, scheduled for then, when the file is written.
type ExpireArgs struct {
	TenantID uuid.UUID `json:"tenant_id"`
	ExportID uuid.UUID `json:"export_id"`
	UserID   uuid.UUID `json:"user_id"`
}

// Kind is the job's name.
func (ExpireArgs) Kind() string { return "export.expire" }

// InsertOpts tries the job up to five times.
func (ExpireArgs) InsertOpts() river.InsertOpts { return river.InsertOpts{MaxAttempts: 5} }

// ExpireWorker empties an export's file.
type ExpireWorker struct {
	river.WorkerDefaults[ExpireArgs]
	DB    DB
	Files files.Store
}

// Work empties the file: the export forgets it, then the store deletes
// it. A job that runs early waits until the time is up.
func (w *ExpireWorker) Work(ctx context.Context, job *river.Job[ExpireArgs]) error {
	a := job.Args
	var (
		wait    time.Duration
		expired bool
	)
	err := database.WithTenant(ctx, w.DB, a.TenantID, a.UserID, func(tx pgx.Tx) error {
		q := exportsdb.New(tx)
		if _, err := q.SetExpired(ctx, a.ExportID); err != nil {
			return err
		}
		row, err := q.GetExport(ctx, a.ExportID)
		if err != nil {
			return err
		}
		switch Status(row.Status) {
		case StatusExpired:
			expired = true
		case StatusReady:
			if row.ExpiresAt != nil {
				wait = time.Until(*row.ExpiresAt) + time.Second
			}
		}
		return nil
	})
	switch {
	case err != nil:
		return err
	case expired:
		// Deleted whenever the export is expired, not only when this
		// attempt expired it, so an attempt after a failed delete still
		// deletes. Its file is the one ExportKey names.
		return w.Files.Delete(ctx, files.ExportKey(a.TenantID, a.ExportID))
	case wait > 0:
		return river.JobSnooze(wait)
	}
	return nil
}

// toExport turns a row into an Export. A ready export whose time is up is
// expired, even before the job has emptied its file.
func toExport(row exportsdb.GetExportRow, now time.Time) Export {
	e := Export{
		ID: row.ID, Status: Status(row.Status), ListID: row.ListID.UUID, Language: row.Language,
		PeopleCount: intp(row.PeopleCount), SizeBytes: intp(row.SizeBytes), ReadyAt: row.ReadyAt,
		ExpiresAt: row.ExpiresAt, CreatedBy: row.CreatedBy, CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt,
	}
	if row.Failure != nil {
		e.Failure = Failure(*row.Failure)
	}
	if e.Status == StatusReady && e.ExpiresAt != nil && !now.Before(*e.ExpiresAt) {
		e.Status = StatusExpired
	}
	return e
}

func int4(n int) pgtype.Int4 {
	return pgtype.Int4{Int32: int32(min(n, MaxFileBytes)), Valid: true} //nolint:gosec // capped at MaxFileBytes
}

func intp(n pgtype.Int4) *int {
	if !n.Valid {
		return nil
	}
	v := int(n.Int32)
	return &v
}

func ptr[T any](v T) *T { return &v }

func notFoundIfNoRows(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	return err
}

func wrap(what string, err error) error {
	var invalidErr *InvalidError
	switch {
	case err == nil, errors.Is(err, ErrNotFound), errors.Is(err, ErrForbidden), errors.Is(err, ErrInvalidCursor),
		errors.Is(err, ErrNotReady), errors.As(err, &invalidErr):
		return err
	default:
		return fmt.Errorf("exports: %s: %w", what, err)
	}
}
