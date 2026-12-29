// Package imports brings people in from a spreadsheet, in the PRD's four
// steps: upload the CSV file, check it against a mapping of its columns
// and preview the result, commit it (a background job), and undo the
// whole import (decision 0019).
//
// It owns the imports table. People are checked and written through
// package contacts. The file, the preview and every cell are personal
// data: never log them.
package imports

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/riverqueue/river"

	"github.com/Writ-HQ/writ/api/internal/audit"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/contacts"
	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/events"
	"github.com/Writ-HQ/writ/api/internal/files"
	"github.com/Writ-HQ/writ/api/internal/imports/importsdb"
	"github.com/Writ-HQ/writ/api/internal/jobs"
	"github.com/Writ-HQ/writ/api/internal/messaging"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

var (
	// ErrNotFound means the import does not exist in the tenant.
	ErrNotFound = errors.New("imports: not found")
	// ErrForbidden means the caller's role does not allow this.
	ErrForbidden = errors.New("imports: not allowed")
	// ErrInvalidCursor means the pagination cursor was not one this
	// service issued.
	ErrInvalidCursor = errors.New("imports: invalid cursor")
	// ErrWrongStep means the import is not at the step the request needs:
	// checking after a commit, or undoing before one.
	ErrWrongStep = errors.New("imports: not at that step")
)

// InvalidError reports input that failed validation. It never repeats a
// cell.
type InvalidError struct {
	Field    string
	Required bool
	Message  string
}

func (e *InvalidError) Error() string { return "imports: " + e.Message }

func invalid(field, format string, args ...any) *InvalidError {
	return &InvalidError{Field: field, Message: fmt.Sprintf(format, args...)}
}

// Status is the step an import has reached.
type Status string

// The statuses, in order. Failed means the commit failed and changed
// nothing. Expired means the import was never committed and the purge
// tool removed its file.
const (
	StatusUploaded   Status = "uploaded"
	StatusChecked    Status = "checked"
	StatusCommitting Status = "committing"
	StatusCommitted  Status = "committed"
	StatusUndone     Status = "undone"
	StatusFailed     Status = "failed"
	StatusExpired    Status = "expired"
)

// Target is what a column holds.
type Target string

// The targets. Email and phone may be given to several columns; field
// needs a field id; ignore leaves the column out.
const (
	TargetFirstName  Target = "first_name"
	TargetLastName   Target = "last_name"
	TargetEmail      Target = "email"
	TargetPhone      Target = "phone"
	TargetLanguage   Target = "language"
	TargetLine1      Target = "line1"
	TargetLine2      Target = "line2"
	TargetCity       Target = "city"
	TargetRegion     Target = "region"
	TargetPostalCode Target = "postal_code"
	TargetCountry    Target = "country"
	// TargetAddress is a whole address in one cell, its parts separated
	// by two spaces, as Mailchimp writes it (decision 0092).
	TargetAddress Target = "address"
	// TargetTags is tag names separated by commas; missing tags are made.
	TargetTags   Target = "tags"
	TargetField  Target = "field"
	TargetIgnore Target = "ignore"
)

// Column is a column of the file.
type Column struct {
	Index int    `json:"index"`
	Name  string `json:"name"`
	// Suggested is what the header suggests the column holds, or "".
	Suggested Target `json:"suggested,omitempty"`
}

// ColumnMapping says what one column holds.
type ColumnMapping struct {
	Column  int       `json:"column"`
	Target  Target    `json:"target"`
	FieldID uuid.UUID `json:"field_id,omitempty"`
}

// OnDuplicate says what to do with a row that matches someone already
// known, by email address or phone number.
type OnDuplicate string

// The choices. Skipped rows can be merged by hand afterwards.
const (
	DuplicateSkip   OnDuplicate = "skip"
	DuplicateCreate OnDuplicate = "create"
)

// Options apply to every person an import creates.
type Options struct {
	TagIDs      []uuid.UUID                `json:"tag_ids,omitempty"`
	Consent     *contacts.ConsentCondition `json:"consent,omitempty"`
	OnDuplicate OnDuplicate                `json:"on_duplicate"`
}

// Problem is why one row cannot be imported. Row is the row's number
// among the people in the file, from 1; Target names the column's kind.
type Problem struct {
	Row     int    `json:"row"`
	Target  string `json:"target"`
	Message string `json:"message"`
}

// PreviewRow is a row as it would be imported.
type PreviewRow struct {
	Row       int      `json:"row"`
	FirstName string   `json:"first_name"`
	LastName  string   `json:"last_name"`
	Emails    []string `json:"emails"`
	Phones    []string `json:"phones"`
	Language  string   `json:"language"`
	City      string   `json:"city"`
}

// CheckResult is what a check found: how many rows can be imported, how
// many cannot and why (the first MaxProblems), how many match someone
// already known, how many match someone erased on request (never
// imported, and left out of the preview), and a preview of the first
// rows.
type CheckResult struct {
	OK         int          `json:"ok"`
	Errors     int          `json:"errors"`
	Duplicates int          `json:"duplicates"`
	Erased     int          `json:"erased"`
	Problems   []Problem    `json:"problems"`
	Preview    []PreviewRow `json:"preview"`
	// NewTags are the tags a tags column names that do not exist yet, in
	// lower case; AddressesUnread the rows among OK whose
	// address could not be split or lacks its street, city or province,
	// which come in without one.
	NewTags         []string `json:"new_tags,omitempty"`
	AddressesUnread int      `json:"addresses_unread,omitempty"`
	// Mailchimp is what a Mailchimp import will record, nil for others.
	Mailchimp *MailchimpCheck `json:"mailchimp,omitempty"`
}

// MailchimpCheck counts the consent and suppressions a Mailchimp import
// will record, over the rows among OK (decision 0092).
type MailchimpCheck struct {
	OptedIn         int `json:"opted_in"`
	NoOptInTime     int `json:"no_opt_in_time"`
	OptedOut        int `json:"opted_out"`
	Suppressed      int `json:"suppressed"`
	NotSubscribed   int `json:"not_subscribed"`
	UnknownKind     int `json:"unknown_kind"`
	KnownOptedOut   int `json:"known_opted_out"`
	KnownSuppressed int `json:"known_suppressed"`
}

// Import is one import.
type Import struct {
	ID     uuid.UUID
	Status Status
	Source Source
	// Mailchimp is what a Mailchimp upload held, nil for others.
	Mailchimp *MailchimpFiles
	RowCount  int
	Columns   []Column
	Mapping   []ColumnMapping
	Options   *Options
	Check     *CheckResult
	// Created, Skipped and Undone are counts of people, set by the commit
	// and the undo.
	Created     *int
	Skipped     *int
	Undone      *int
	CreatedBy   uuid.UUID
	CommittedAt *time.Time
	UndoneAt    *time.Time
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// Limits.
const (
	DefaultPageSize = 25
	MaxPageSize     = 100
	// MaxProblems is how many problems a check keeps.
	MaxProblems = 200
	// PreviewRows is how many rows a check previews.
	PreviewRows = 10
	maxTags     = 50
	// MaxNewTags is how many tags one import may make.
	MaxNewTags = 200
)

// DB is what the service needs from the database.
type DB interface {
	database.Beginner
}

// Service implements the imports module.
type Service struct {
	db         DB
	inserter   jobs.Inserter
	erasureKey contacts.ErasureKey
	files      files.Store
}

// NewService returns a Service. db is the application pool; inserter
// enqueues the commit job; erasureKey matches rows against the people
// erased on request (decision 0021). Without a key, a check fails with
// contacts.ErrNoErasureKey.
//
// store keeps the uploaded files (decision 0032).
func NewService(db DB, inserter jobs.Inserter, erasureKey contacts.ErasureKey, store files.Store) *Service {
	return &Service{db: db, inserter: inserter, erasureKey: erasureKey, files: store}
}

// Upload takes a CSV file and keeps it, with its columns and what their
// headers suggest. A campaign tenant refuses a file exported from an
// office.
func (s *Service) Upload(ctx context.Context, user auth.User, m tenants.Membership, data []byte) (Import, error) {
	if !m.Role.Can(tenants.ImportManage) {
		return Import{}, ErrForbidden
	}
	if len(data) == 0 {
		return Import{}, &InvalidError{Field: "file", Required: true, Message: "The file is empty."}
	}
	if len(data) > MaxFileBytes {
		return Import{}, invalid("file", "The file is larger than %d MB.", MaxFileBytes>>20)
	}
	data = decode(data)
	if isOfficeExport(data) && m.Tenant.Kind == tenants.KindCampaign {
		return Import{}, invalid("file", "%s A campaign cannot import it.", capitalise(errOfficeExport.Error()))
	}
	data = withoutMarker(data)
	delimiter := delimiterOf(data)
	header, rows, err := parse(data, delimiter)
	if err != nil {
		return Import{}, invalid("file", "%s.", capitalise(err.Error()))
	}
	return s.store(ctx, user, m, data, delimiter, header, len(rows), SourceCSV, nil)
}

// UploadMailchimp takes an audience exported from Mailchimp: its ZIP, or
// one of the CSVs in it whose own name is filename (decision 0092). The
// files are joined into one, which the other steps read as any import.
func (s *Service) UploadMailchimp(ctx context.Context, user auth.User, m tenants.Membership, data []byte, filename string) (Import, error) {
	if !m.Role.Can(tenants.ImportManage) {
		return Import{}, ErrForbidden
	}
	if len(data) == 0 {
		return Import{}, &InvalidError{Field: "file", Required: true, Message: "The file is empty."}
	}
	if len(data) > MaxFileBytes {
		return Import{}, invalid("file", "The file is larger than %d MB.", MaxFileBytes>>20)
	}
	j, err := readMailchimp(data, filename)
	if err != nil {
		return Import{}, invalid("file", "%s.", capitalise(err.Error()))
	}
	if j.office && m.Tenant.Kind == tenants.KindCampaign {
		return Import{}, invalid("file", "%s A campaign cannot import it.", capitalise(errOfficeExport.Error()))
	}
	return s.store(ctx, user, m, j.data, ',', j.header, j.rows, SourceMailchimp, &j.files)
}

// store keeps an upload's file and records the import.
func (s *Service) store(ctx context.Context, user auth.User, m tenants.Membership, data []byte, delimiter rune, header []string,
	rowCount int, source Source, mc *MailchimpFiles) (Import, error) {
	columns := make([]Column, len(header))
	for i, name := range header {
		columns[i] = Column{Index: i, Name: name, Suggested: suggestFor(name, source)}
	}
	encoded, err := json.Marshal(columns)
	if err != nil {
		return Import{}, err
	}
	var encodedMC []byte
	if mc != nil {
		if encodedMC, err = json.Marshal(mc); err != nil {
			return Import{}, err
		}
	}

	// The file goes to the store first, under the import's own key, then
	// the row that names it. If the row cannot be written, the file is
	// removed again (and the bucket's lifecycle rule removes any left).
	id := uuid.Must(uuid.NewV7())
	key := files.ImportKey(m.Tenant.ID, id)
	if err := s.files.Put(ctx, key, data); err != nil {
		return Import{}, wrap("uploading", err)
	}
	var out Import
	err = database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		row, err := importsdb.New(tx).CreateImport(ctx, importsdb.CreateImportParams{
			ID: id, FileKey: &key, Delimiter: string(delimiter), Columns: encoded,
			RowCount: int32(rowCount), CreatedBy: user.ID, //nolint:gosec // at most MaxRows
			Source: string(source), Mailchimp: encodedMC,
		})
		if err != nil {
			return err
		}
		out, err = toImport(row)
		return err
	})
	if err != nil {
		return Import{}, errors.Join(wrap("uploading", err), s.files.Delete(context.WithoutCancel(ctx), key))
	}
	return out, nil
}

// GetImport returns one import.
func (s *Service) GetImport(ctx context.Context, user auth.User, m tenants.Membership, id uuid.UUID) (Import, error) {
	if !m.Role.Can(tenants.ImportManage) {
		return Import{}, ErrForbidden
	}
	var out Import
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		row, err := importsdb.New(tx).GetImport(ctx, id)
		if err != nil {
			return notFoundIfNoRows(err)
		}
		out, err = toImport(row)
		return err
	})
	if err != nil {
		return Import{}, wrap("reading an import", err)
	}
	return out, nil
}

// ListImports returns one page of imports, newest first.
func (s *Service) ListImports(ctx context.Context, user auth.User, m tenants.Membership, cursor string, limit int) ([]Import, string, error) {
	if !m.Role.Can(tenants.ImportManage) {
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
		out  []Import
		next string
	)
	err = database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		rows, err := importsdb.New(tx).ListImports(ctx, importsdb.ListImportsParams{
			After: after, PageSize: int32(size) + 1, //nolint:gosec // size is at most MaxPageSize
		})
		if err != nil {
			return err
		}
		if len(rows) > size {
			rows = rows[:size]
			next = encodeCursor(rows[size-1].ID)
		}
		out = make([]Import, len(rows))
		for i, row := range rows {
			if out[i], err = toImport(row); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, "", wrap("listing imports", err)
	}
	return out, next, nil
}

// Check reads every row with the mapping and options, as the commit will,
// and keeps what it finds. It may be run again with another mapping until
// the import is committed.
func (s *Service) Check(ctx context.Context, user auth.User, m tenants.Membership, id uuid.UUID, mapping []ColumnMapping, opts Options) (Import, error) {
	if !m.Role.Can(tenants.ImportManage) {
		return Import{}, ErrForbidden
	}
	if opts.OnDuplicate == "" {
		opts.OnDuplicate = DuplicateSkip
	}
	if opts.OnDuplicate != DuplicateSkip && opts.OnDuplicate != DuplicateCreate {
		return Import{}, invalid("options.on_duplicate", "options.on_duplicate must be skip or create.")
	}
	if len(opts.TagIDs) > maxTags {
		return Import{}, invalid("options.tag_ids", "An import can tag people with at most %d tags.", maxTags)
	}
	if opts.Consent != nil {
		if err := contacts.ValidConsentCondition(*opts.Consent); err != nil {
			return Import{}, &InvalidError{Field: fieldOf(err), Message: err.Error()}
		}
	}

	var out Import
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := importsdb.New(tx)
		row, err := q.GetImportForUpdate(ctx, id)
		if err != nil {
			return notFoundIfNoRows(err)
		}
		if Status(row.Status) != StatusUploaded && Status(row.Status) != StatusChecked {
			return ErrWrongStep
		}
		if Source(row.Source) == SourceMailchimp && opts.Consent != nil {
			return invalid("options.consent", "A Mailchimp import records consent from the file, person by person.")
		}
		var columns []Column
		if err := json.Unmarshal(row.Columns, &columns); err != nil {
			return err
		}
		if err := validMapping(mapping, len(columns)); err != nil {
			return err
		}
		live, err := contacts.CheckTags(ctx, tx, opts.TagIDs)
		if err != nil {
			return err
		}
		if len(live) != len(opts.TagIDs) {
			return invalid("options.tag_ids", "options.tag_ids contains an id that is not one of this tenant's tags.")
		}
		data, err := fileOf(ctx, s.files, row)
		if err != nil {
			return err
		}
		result, _, err := read(ctx, tx, s.erasureKey, row, data, mapping)
		if err != nil {
			return err
		}
		if len(result.NewTags) > MaxNewTags {
			return invalid("mapping", "The file names more than %d tags that do not exist yet.", MaxNewTags)
		}
		encodedMapping, _ := json.Marshal(mapping)
		encodedOptions, _ := json.Marshal(opts)
		encodedResult, _ := json.Marshal(result.CheckResult)
		updated, err := q.SetChecked(ctx, importsdb.SetCheckedParams{
			ID: id, Mapping: encodedMapping, Options: encodedOptions, CheckResult: encodedResult,
		})
		if err != nil {
			return err
		}
		out, err = toImport(updated)
		return err
	})
	if err != nil {
		return Import{}, wrap("checking an import", err)
	}
	return out, nil
}

// Commit starts writing a checked import: it enqueues the commit job in
// the same transaction that marks the import committing.
func (s *Service) Commit(ctx context.Context, user auth.User, m tenants.Membership, id uuid.UUID) (Import, error) {
	if !m.Role.Can(tenants.ImportManage) {
		return Import{}, ErrForbidden
	}
	var out Import
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := importsdb.New(tx)
		row, err := q.GetImportForUpdate(ctx, id)
		if err != nil {
			return notFoundIfNoRows(err)
		}
		if Status(row.Status) != StatusChecked {
			return ErrWrongStep
		}
		updated, err := q.SetStatus(ctx, importsdb.SetStatusParams{ID: id, Status: string(StatusCommitting)})
		if err != nil {
			return err
		}
		if _, err := s.inserter.InsertTx(ctx, tx, CommitArgs{TenantID: m.Tenant.ID, ImportID: id, UserID: user.ID}, nil); err != nil {
			return fmt.Errorf("enqueueing the commit: %w", err)
		}
		out, err = toImport(updated)
		return err
	})
	if err != nil {
		return Import{}, wrap("committing an import", err)
	}
	return out, nil
}

// Undo deletes the people a committed import created, except those other
// records have since been merged into. Recorded in the audit log.
func (s *Service) Undo(ctx context.Context, user auth.User, m tenants.Membership, id uuid.UUID) (Import, error) {
	if !m.Role.Can(tenants.ImportManage) {
		return Import{}, ErrForbidden
	}
	var out Import
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := importsdb.New(tx)
		row, err := q.GetImportForUpdate(ctx, id)
		if err != nil {
			return notFoundIfNoRows(err)
		}
		if Status(row.Status) != StatusCommitted {
			return ErrWrongStep
		}
		deleted, kept, err := contacts.UndoImport(ctx, tx, id)
		if err != nil {
			return err
		}
		updated, err := q.SetUndone(ctx, importsdb.SetUndoneParams{ID: id, UndoneCount: count(deleted)})
		if err != nil {
			return err
		}
		if err := audit.Record(ctx, tx, audit.Event{
			TenantID: m.Tenant.ID, ActorUserID: user.ID, Action: "import.undone", EntityType: "import", EntityID: id,
			Metadata: map[string]any{"people": deleted, "kept": kept},
		}); err != nil {
			return err
		}
		out, err = toImport(updated)
		return err
	})
	if err != nil {
		return Import{}, wrap("undoing an import", err)
	}
	return out, nil
}

// CommitArgs is the commit job. It names the tenant, the import and the
// user who committed it, and nothing else.
type CommitArgs struct {
	TenantID uuid.UUID `json:"tenant_id"`
	ImportID uuid.UUID `json:"import_id"`
	UserID   uuid.UUID `json:"user_id"`
}

// Kind is the job's name.
func (CommitArgs) Kind() string { return "import.commit" }

// InsertOpts tries a commit three times: it either writes the whole import
// or nothing, so trying again is safe.
func (CommitArgs) InsertOpts() river.InsertOpts { return river.InsertOpts{MaxAttempts: 3} }

// CommitWorker writes a committed import, in one transaction, as the user
// who committed it.
type CommitWorker struct {
	river.WorkerDefaults[CommitArgs]
	DB DB
	// ErasureKey matches rows against the people erased on request, as
	// the check did (ERASURE_KEY, the API's key). Without it every commit
	// fails, and the import is marked failed after the last attempt.
	ErasureKey contacts.ErasureKey
	// Files holds the uploaded file (decision 0032).
	Files files.Store
	// Events publishes the consent a Mailchimp import withdraws from
	// people already known (decision 0059); nil publishes nothing.
	Events events.Publisher
}

// Work writes the import. An import no longer committing is left alone,
// so a job that runs twice writes once. If the last attempt fails, the
// import is marked failed.
func (w *CommitWorker) Work(ctx context.Context, job *river.Job[CommitArgs]) error {
	a := job.Args
	err := database.WithTenant(ctx, w.DB, a.TenantID, a.UserID, func(tx pgx.Tx) error {
		return commit(ctx, tx, w.ErasureKey, w.Files, w.Events, a)
	})
	if err != nil && job.Attempt >= job.MaxAttempts {
		failErr := database.WithTenant(ctx, w.DB, a.TenantID, a.UserID, func(tx pgx.Tx) error {
			_, err := importsdb.New(tx).SetStatus(ctx, importsdb.SetStatusParams{ID: a.ImportID, Status: string(StatusFailed)})
			return err
		})
		return errors.Join(err, failErr)
	}
	return err
}

func commit(ctx context.Context, tx pgx.Tx, key contacts.ErasureKey, store files.Store, pub events.Publisher, a CommitArgs) error {
	q := importsdb.New(tx)
	row, err := q.GetImportForUpdate(ctx, a.ImportID)
	if err != nil {
		return err
	}
	if Status(row.Status) != StatusCommitting {
		return nil
	}
	var (
		mapping []ColumnMapping
		opts    Options
	)
	if err := json.Unmarshal(row.Mapping, &mapping); err != nil {
		return err
	}
	if err := json.Unmarshal(row.Options, &opts); err != nil {
		return err
	}
	// Tags deleted since the check are left out, not an error.
	tags, err := contacts.CheckTags(ctx, tx, opts.TagIDs)
	if err != nil {
		return err
	}
	data, err := fileOf(ctx, store, row)
	if err != nil {
		return err
	}
	result, people, err := read(ctx, tx, key, row, data, mapping)
	if err != nil {
		return err
	}
	mailchimp := Source(row.Source) == SourceMailchimp
	// Tags named in the file, made now if they do not exist.
	var names []string
	for _, p := range people {
		if !p.erased {
			names = append(names, p.tags...)
		}
	}
	byName, _, err := contacts.TagsByName(ctx, tx, names, true)
	if err != nil {
		return err
	}
	now := time.Now()
	var (
		created, skipped, erased = 0, result.Errors, 0
		optedIn, optedOut        = 0, 0
		unsubscribed, cleaned    []string
	)
	for _, p := range people {
		if p.erased {
			erased++
			skipped++
			continue
		}
		if mailchimp {
			// Opt-outs and suppressions reach everyone with the
			// address, whether or not this row is skipped.
			switch p.mc.kind {
			case KindUnsubscribed:
				unsubscribed = append(unsubscribed, p.person.Emails()...)
			case KindCleaned:
				cleaned = append(cleaned, p.person.Emails()...)
			}
		}
		if p.duplicate && opts.OnDuplicate != DuplicateCreate {
			skipped++
			continue
		}
		personTags := append([]uuid.UUID{}, tags...)
		for _, t := range p.tags {
			if id, ok := byName[strings.ToLower(t)]; ok && !slices.Contains(personTags, id) && len(personTags) < maxTags {
				personTags = append(personTags, id)
			}
		}
		consent := importedConsent(opts.Consent, p, mailchimp, now)
		if _, err := contacts.CreateImported(ctx, tx, p.person, a.ImportID, personTags, consent, a.UserID); err != nil {
			return fmt.Errorf("writing row %d: %w", p.row, err)
		}
		if consent != nil && consent.Channel == contacts.ChannelEmail {
			switch consent.Status {
			case contacts.OptedIn:
				optedIn++
			case contacts.OptedOut:
				optedOut++
			}
		}
		created++
	}
	knownOptedOut, suppressed := 0, 0
	if mailchimp {
		// People already known are opted out as of now, not at
		// Mailchimp's time: consent now is the latest change (decision
		// 0013), so an earlier time would lose to an opt-in recorded
		// later, such as an earlier import's. The people created above
		// are already opted out and get no second row.
		changed, err := contacts.OptOutByEmail(ctx, tx, unsubscribed, contacts.SourceMailchimp, now)
		if err != nil {
			return err
		}
		for _, id := range changed {
			knownOptedOut++
			if err := events.Publish(ctx, pub, tx, events.Event{
				Type: events.ConsentChanged, PersonID: id, Data: map[string]string{"channel": string(contacts.ChannelEmail)},
			}); err != nil {
				return err
			}
		}
		if suppressed, err = messaging.SuppressImported(ctx, tx, a.TenantID, cleaned); err != nil {
			return err
		}
	}
	if _, err := q.SetCommitted(ctx, importsdb.SetCommittedParams{
		ID: a.ImportID, CreatedCount: count(int64(created)), SkippedCount: count(int64(skipped)),
	}); err != nil {
		return err
	}
	metadata := map[string]any{"created": created, "skipped": skipped, "erased": erased}
	if mailchimp {
		metadata["source"] = string(SourceMailchimp)
		metadata["opted_in"], metadata["opted_out"] = optedIn, optedOut
		metadata["known_opted_out"], metadata["suppressed"] = knownOptedOut, suppressed
	}
	return audit.Record(ctx, tx, audit.Event{
		TenantID: a.TenantID, ActorUserID: a.UserID, Action: "import.committed", EntityType: "import", EntityID: a.ImportID,
		Metadata: metadata,
	})
}

// importedConsent is the change of consent recorded for a person an
// import creates: the import's choice for everyone, or for a Mailchimp
// import the file's, with Mailchimp's time. Nobody is opted in without
// a time from the file.
func importedConsent(choice *contacts.ConsentCondition, p readPerson, mailchimp bool, now time.Time) *contacts.ImportedConsent {
	if !mailchimp {
		if choice == nil {
			return nil
		}
		return &contacts.ImportedConsent{Channel: choice.Channel, Status: choice.Status, Source: contacts.SourceImport, At: now}
	}
	switch p.mc.kind {
	case KindSubscribed:
		if p.mc.at.IsZero() {
			return nil
		}
		return &contacts.ImportedConsent{Channel: contacts.ChannelEmail, Status: contacts.OptedIn, Source: contacts.SourceMailchimp, At: p.mc.at}
	case KindUnsubscribed:
		return &contacts.ImportedConsent{
			Channel: contacts.ChannelEmail, Status: contacts.OptedOut, Source: contacts.SourceMailchimp, At: orNow(p.mc.at, now),
		}
	default:
		return nil
	}
}

func orNow(t, now time.Time) time.Time {
	if t.IsZero() {
		return now
	}
	return t
}

// count is a number of people as the imports table stores it. An
// import has at most MaxRows rows, so it always fits.
func count(n int64) pgtype.Int4 {
	return pgtype.Int4{Int32: int32(min(n, MaxRows)), Valid: true} //nolint:gosec // capped at MaxRows
}

func fieldOf(err error) string {
	var invalidErr *contacts.InvalidError
	if errors.As(err, &invalidErr) {
		return invalidErr.Field
	}
	return ""
}

func capitalise(s string) string {
	if s == "" {
		return s
	}
	return string(s[0]-'a'+'A') + s[1:]
}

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
		errors.Is(err, ErrWrongStep), errors.As(err, &invalidErr):
		return err
	default:
		return fmt.Errorf("imports: %s: %w", what, err)
	}
}
