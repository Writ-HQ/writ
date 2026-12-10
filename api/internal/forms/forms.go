// Package forms is the forms module (decision 0023): public signup forms
// through which people ask to get a tenant's email. Nothing is added until
// the person follows the link sent to their address (double opt-in); then
// the contacts module adds them, or finds them, and records their consent.
//
// It owns signup_forms and signup_submissions.
package forms

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Writ-HQ/writ/api/internal/audit"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/contacts"
	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/events"
	"github.com/Writ-HQ/writ/api/internal/files"
	"github.com/Writ-HQ/writ/api/internal/forms/formsdb"
	"github.com/Writ-HQ/writ/api/internal/jobs"
	"github.com/Writ-HQ/writ/api/internal/messaging"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

// Errors.
var (
	ErrNotFound      = errors.New("forms: not found")
	ErrForbidden     = errors.New("forms: not allowed")
	ErrInvalidCursor = errors.New("forms: invalid cursor")
	// ErrMailOff: this deployment cannot send email (MAIL_FROM), so no
	// one can confirm.
	ErrMailOff = errors.New("forms: email is not set up on this server")
	// ErrNoSettings: an open form needs the tenant's mail settings, which
	// say who is asking.
	ErrNoSettings = errors.New("forms: the tenant's mail settings are not set")
)

// InvalidError is input that breaks a rule, naming the field. Required
// means the field is missing.
type InvalidError struct {
	Field    string
	Required bool
	Message  string
}

func (e *InvalidError) Error() string { return "forms: " + e.Message }

func invalid(field, message string) error { return &InvalidError{Field: field, Message: message} }

// Limits.
const (
	MaxNameRunes    = 200
	MaxTitleRunes   = 200
	MaxIntroRunes   = 8000
	MaxThanksRunes  = 1000
	MaxAltRunes     = 300
	MaxTags         = 20
	DefaultPageSize = 25
	MaxPageSize     = 100
)

// Status is whether a form takes new signups.
type Status string

// The statuses.
const (
	StatusOpen   Status = "open"
	StatusClosed Status = "closed"
)

// Content is one language's text of a form.
type Content struct {
	Title string
	// Intro is plain text shown above the form; "" for none.
	Intro string
	// Thanks is shown once someone confirms; "" for the usual words.
	Thanks string
	// PictureAlt describes the picture for people who cannot see it; ""
	// marks it as decoration.
	PictureAlt string
}

// Picture is a form's picture: always a JPEG.
type Picture struct {
	ID            uuid.UUID
	Width, Height int
}

// Stats count a form's requests.
type Stats struct {
	// Pending asked in the last 7 days and have not confirmed.
	Pending   int
	Confirmed int
}

// Form is a signup form.
type Form struct {
	ID        uuid.UUID
	Key       string
	Name      string
	Status    Status
	EN, FR    Content
	AskPhone  bool
	TagIDs    []uuid.UUID
	Picture   *Picture
	Stats     Stats
	CreatedBy uuid.UUID
	CreatedAt time.Time
	UpdatedAt time.Time
}

// Draft is a new form.
type Draft struct {
	Name     string
	EN, FR   Content
	AskPhone bool
	TagIDs   []uuid.UUID
	// Status is StatusOpen when empty.
	Status Status
}

// Patch changes a form; nil fields stay as they are.
type Patch struct {
	Name     *string
	EN, FR   *Content
	AskPhone *bool
	TagIDs   *[]uuid.UUID
	Status   *Status
}

// DB is what the service needs from the database.
type DB interface {
	database.Beginner
}

// Service implements the forms module.
type Service struct {
	db       DB
	inserter jobs.Inserter
	mailOn   bool
	files    files.Store
	events   events.Publisher
}

// WithEvents publishes confirmed signups, and the people they add
// (decision 0059).
func (s *Service) WithEvents(p events.Publisher) *Service {
	s.events = p
	return s
}

// NewService returns a Service. inserter enqueues the jobs that send
// confirmation links; mailOn says whether this deployment can send email.
func NewService(db DB, inserter jobs.Inserter, mailOn bool) *Service {
	return &Service{db: db, inserter: inserter, mailOn: mailOn}
}

// WithFiles keeps forms' pictures in store; without it a form cannot have
// one.
func (s *Service) WithFiles(store files.Store) *Service {
	s.files = store
	return s
}

func allowed(m tenants.Membership, p tenants.Permission) error {
	if !m.Role.Can(p) {
		return ErrForbidden
	}
	return nil
}

// Create makes a form.
func (s *Service) Create(ctx context.Context, user auth.User, m tenants.Membership, d Draft) (Form, error) {
	if err := allowed(m, tenants.FormManage); err != nil {
		return Form{}, err
	}
	if d.Status == "" {
		d.Status = StatusOpen
	}
	var err error
	if d, err = validDraft(d); err != nil {
		return Form{}, err
	}
	var out Form
	err = database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		var err error
		out, err = createTx(ctx, tx, user.ID, m.Tenant.ID, d)
		return err
	})
	return out, wrap("creating a form", err)
}

// CreateTx makes a closed form inside tx, a transaction acting as the
// tenant, as userID: for a new workspace's starter set (decision 0066),
// made in the transaction that creates the workspace. The caller has
// checked who may. Its tags must be the tenant's.
func CreateTx(ctx context.Context, tx pgx.Tx, userID, tenantID uuid.UUID, d Draft) (uuid.UUID, error) {
	d.Status = StatusClosed
	d, err := validDraft(d)
	if err != nil {
		return uuid.Nil, err
	}
	f, err := createTx(ctx, tx, userID, tenantID, d)
	if err != nil {
		return uuid.Nil, wrap("creating a starter form", err)
	}
	return f.ID, nil
}

// createTx makes a checked draft inside tx and records it.
func createTx(ctx context.Context, tx pgx.Tx, userID, tenantID uuid.UUID, d Draft) (Form, error) {
	if err := checkTags(ctx, tx, d.TagIDs); err != nil {
		return Form{}, err
	}
	if err := needSettings(ctx, tx, d.Status); err != nil {
		return Form{}, err
	}
	q := formsdb.New(tx)
	var row formsdb.SignupForm
	// A new key on the rare clash with another form's.
	for attempt := 0; ; attempt++ {
		key, err := newKey()
		if err != nil {
			return Form{}, err
		}
		row, err = createForm(ctx, tx, q, formsdb.CreateFormParams{
			PublicKey: key, Name: d.Name, Status: string(d.Status), TitleEn: d.EN.Title, IntroEn: d.EN.Intro,
			TitleFr: d.FR.Title, IntroFr: d.FR.Intro, AskPhone: d.AskPhone, TagIds: d.TagIDs, CreatedBy: userID,
			ThanksEn: d.EN.Thanks, ThanksFr: d.FR.Thanks, PictureAltEn: d.EN.PictureAlt, PictureAltFr: d.FR.PictureAlt,
		})
		if err == nil || !errors.Is(err, errKeyTaken) || attempt == 2 {
			if err != nil {
				return Form{}, err
			}
			break
		}
	}
	return toForm(row, Stats{}), audit.Record(ctx, tx, audit.Event{
		TenantID: tenantID, ActorUserID: userID, Action: "signup_form.created", EntityType: "signup_form",
		EntityID: row.ID, Metadata: map[string]any{"status": row.Status},
	})
}

var errKeyTaken = errors.New("forms: the key is taken")

// createForm inserts a form in a savepoint, so that a clash of keys can
// be tried again in the same transaction.
func createForm(ctx context.Context, tx pgx.Tx, q *formsdb.Queries, p formsdb.CreateFormParams) (formsdb.SignupForm, error) {
	var row formsdb.SignupForm
	err := pgx.BeginFunc(ctx, tx, func(sp pgx.Tx) error {
		var err error
		row, err = q.WithTx(sp).CreateForm(ctx, p)
		return err
	})
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == "signup_forms_public_key_key" {
		return row, errKeyTaken
	}
	return row, err
}

// Get returns one form.
func (s *Service) Get(ctx context.Context, user auth.User, m tenants.Membership, id uuid.UUID) (Form, error) {
	if err := allowed(m, tenants.FormRead); err != nil {
		return Form{}, err
	}
	var out Form
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		row, err := formsdb.New(tx).GetForm(ctx, id)
		if err != nil {
			return notFoundIfNoRows(err)
		}
		all, err := withStats(ctx, tx, []formsdb.SignupForm{row})
		out = all[0]
		return err
	})
	return out, wrap("reading a form", err)
}

// List returns one page of forms, newest first, and the cursor for the
// next page, "" on the last.
func (s *Service) List(ctx context.Context, user auth.User, m tenants.Membership, cursor string, limit int) ([]Form, string, error) {
	if err := allowed(m, tenants.FormRead); err != nil {
		return nil, "", err
	}
	if limit == 0 {
		limit = DefaultPageSize
	}
	after, err := decodeCursor(cursor)
	if err != nil {
		return nil, "", err
	}
	var out []Form
	err = database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		rows, err := formsdb.New(tx).ListForms(ctx, formsdb.ListFormsParams{
			After: after, PageSize: int32(limit + 1), //nolint:gosec // at most MaxPageSize+1
		})
		if err != nil {
			return err
		}
		out, err = withStats(ctx, tx, rows)
		return err
	})
	if err != nil {
		return nil, "", wrap("listing forms", err)
	}
	next := ""
	if len(out) > limit {
		out = out[:limit]
		next = encodeCursor(out[limit-1].ID)
	}
	return out, next, nil
}

// HasOpenForm says whether the tenant has a signup form open, for Today's
// checklist (decision 0053).
func (s *Service) HasOpenForm(ctx context.Context, user auth.User, m tenants.Membership) (bool, error) {
	if err := allowed(m, tenants.FormRead); err != nil {
		return false, err
	}
	var open bool
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		var err error
		open, err = formsdb.New(tx).HasOpenForm(ctx)
		return err
	})
	return open, wrap("checking for an open form", err)
}

// Update changes a form.
func (s *Service) Update(ctx context.Context, user auth.User, m tenants.Membership, id uuid.UUID, p Patch) (Form, error) {
	if err := allowed(m, tenants.FormManage); err != nil {
		return Form{}, err
	}
	var out Form
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := formsdb.New(tx)
		row, err := q.GetFormForUpdate(ctx, id)
		if err != nil {
			return notFoundIfNoRows(err)
		}
		cur := toForm(row, Stats{})
		d := Draft{Name: cur.Name, EN: cur.EN, FR: cur.FR, AskPhone: cur.AskPhone, TagIDs: cur.TagIDs, Status: cur.Status}
		if p.Name != nil {
			d.Name = *p.Name
		}
		if p.EN != nil {
			d.EN = *p.EN
		}
		if p.FR != nil {
			d.FR = *p.FR
		}
		if p.AskPhone != nil {
			d.AskPhone = *p.AskPhone
		}
		if p.Status != nil {
			d.Status = *p.Status
		}
		if p.TagIDs != nil {
			d.TagIDs = *p.TagIDs
		}
		if d, err = validDraft(d); err != nil {
			return err
		}
		if p.TagIDs != nil {
			if err := checkTags(ctx, tx, d.TagIDs); err != nil {
				return err
			}
		}
		if cur.Status != StatusOpen {
			if err := needSettings(ctx, tx, d.Status); err != nil {
				return err
			}
		}
		row, err = q.UpdateForm(ctx, formsdb.UpdateFormParams{
			ID: id, Name: d.Name, Status: string(d.Status), TitleEn: d.EN.Title, IntroEn: d.EN.Intro,
			TitleFr: d.FR.Title, IntroFr: d.FR.Intro, AskPhone: d.AskPhone, TagIds: d.TagIDs,
			ThanksEn: d.EN.Thanks, ThanksFr: d.FR.Thanks, PictureAltEn: d.EN.PictureAlt, PictureAltFr: d.FR.PictureAlt,
		})
		if err != nil {
			return err
		}
		all, err := withStats(ctx, tx, []formsdb.SignupForm{row})
		if err != nil {
			return err
		}
		out = all[0]
		return audit.Record(ctx, tx, audit.Event{
			TenantID: m.Tenant.ID, ActorUserID: user.ID, Action: "signup_form.updated", EntityType: "signup_form",
			EntityID: id, Metadata: map[string]any{"status": row.Status},
		})
	})
	return out, wrap("changing a form", err)
}

// Delete deletes a form. Its page stops working; requests already made
// can still be confirmed.
func (s *Service) Delete(ctx context.Context, user auth.User, m tenants.Membership, id uuid.UUID) error {
	if err := allowed(m, tenants.FormManage); err != nil {
		return err
	}
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		n, err := formsdb.New(tx).DeleteForm(ctx, id)
		if err != nil {
			return err
		}
		if n == 0 {
			return ErrNotFound
		}
		return audit.Record(ctx, tx, audit.Event{
			TenantID: m.Tenant.ID, ActorUserID: user.ID, Action: "signup_form.deleted", EntityType: "signup_form", EntityID: id,
		})
	})
	return wrap("deleting a form", err)
}

func validDraft(d Draft) (Draft, error) {
	d.Name = strings.TrimSpace(d.Name)
	if d.Name == "" || utf8.RuneCountInString(d.Name) > MaxNameRunes {
		return Draft{}, invalid("name", "name must be 1 to 200 characters.")
	}
	for _, lang := range []struct {
		field string
		c     *Content
	}{{"en", &d.EN}, {"fr", &d.FR}} {
		field, c := lang.field, lang.c
		c.Title = strings.TrimSpace(c.Title)
		c.Intro = strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(c.Intro, "\r\n", "\n"), "\r", "\n"))
		c.Thanks = strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(c.Thanks, "\r\n", "\n"), "\r", "\n"))
		c.PictureAlt = strings.TrimSpace(c.PictureAlt)
		if c.Title == "" || utf8.RuneCountInString(c.Title) > MaxTitleRunes || hasControl(c.Title) {
			return Draft{}, invalid(field+".title", field+".title must be 1 to 200 characters on one line.")
		}
		if utf8.RuneCountInString(c.Intro) > MaxIntroRunes {
			return Draft{}, invalid(field+".intro", field+".intro must be at most 8000 characters.")
		}
		if utf8.RuneCountInString(c.Thanks) > MaxThanksRunes {
			return Draft{}, invalid(field+".thanks", field+".thanks must be at most 1000 characters.")
		}
		if utf8.RuneCountInString(c.PictureAlt) > MaxAltRunes || hasControl(c.PictureAlt) {
			return Draft{}, invalid(field+".picture_alt", field+".picture_alt must be at most 300 characters on one line.")
		}
	}
	switch d.Status {
	case StatusOpen, StatusClosed:
	default:
		return Draft{}, invalid("status", "status must be open or closed.")
	}
	if len(d.TagIDs) > MaxTags {
		return Draft{}, invalid("tag_ids", "A form gives at most 20 tags.")
	}
	d.TagIDs = slices.Compact(slices.SortedFunc(slices.Values(d.TagIDs), func(a, b uuid.UUID) int {
		return strings.Compare(a.String(), b.String())
	}))
	// Never nil: pgx sends a nil slice as NULL.
	if d.TagIDs == nil {
		d.TagIDs = []uuid.UUID{}
	}
	return d, nil
}

func checkTags(ctx context.Context, tx pgx.Tx, ids []uuid.UUID) error {
	live, err := contacts.CheckTags(ctx, tx, ids)
	if err != nil {
		return err
	}
	if len(live) != len(ids) {
		return invalid("tag_ids", "tag_ids names a tag that is not one of this tenant's.")
	}
	return nil
}

// needSettings refuses an open form while the tenant has no mail
// settings: the form must say who is asking, and the link is sent in the
// tenant's name.
func needSettings(ctx context.Context, tx pgx.Tx, status Status) error {
	if status != StatusOpen {
		return nil
	}
	s, err := messaging.SettingsFor(ctx, tx)
	if err != nil {
		return err
	}
	if s == nil {
		return ErrNoSettings
	}
	return nil
}

func withStats(ctx context.Context, tx pgx.Tx, rows []formsdb.SignupForm) ([]Form, error) {
	ids := make([]uuid.UUID, len(rows))
	for i, r := range rows {
		ids[i] = r.ID
	}
	stats, err := formsdb.New(tx).FormStats(ctx, ids)
	if err != nil {
		return nil, err
	}
	byForm := make(map[uuid.UUID]Stats, len(stats))
	for _, st := range stats {
		byForm[st.FormID] = Stats{Pending: int(st.Pending), Confirmed: int(st.Confirmed)}
	}
	out := make([]Form, len(rows))
	for i, r := range rows {
		out[i] = toForm(r, byForm[r.ID])
	}
	return out, nil
}

func toForm(row formsdb.SignupForm, stats Stats) Form {
	tags := row.TagIds
	if tags == nil {
		tags = []uuid.UUID{}
	}
	return Form{
		ID: row.ID, Key: row.PublicKey, Name: row.Name, Status: Status(row.Status),
		EN:       Content{Title: row.TitleEn, Intro: row.IntroEn, Thanks: row.ThanksEn, PictureAlt: row.PictureAltEn},
		FR:       Content{Title: row.TitleFr, Intro: row.IntroFr, Thanks: row.ThanksFr, PictureAlt: row.PictureAltFr},
		AskPhone: row.AskPhone, TagIDs: tags, Picture: pictureOf(row), Stats: stats, CreatedBy: row.CreatedBy,
		CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt,
	}
}

func pictureOf(row formsdb.SignupForm) *Picture {
	if !row.PictureID.Valid || !row.PictureWidth.Valid || !row.PictureHeight.Valid {
		return nil
	}
	return &Picture{ID: row.PictureID.UUID, Width: int(row.PictureWidth.Int32), Height: int(row.PictureHeight.Int32)}
}

// keyAlphabet leaves out letters and digits easily mistaken for others.
const keyAlphabet = "abcdefghijkmnpqrstuvwxyz23456789"

// newKey returns a random public key of 12 characters, about 60 bits.
func newKey() (string, error) {
	var raw [12]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	out := make([]byte, len(raw))
	for i, b := range raw {
		out[i] = keyAlphabet[int(b)%len(keyAlphabet)]
	}
	return string(out), nil
}

func hasControl(s string) bool {
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			return true
		}
	}
	return false
}

func notFoundIfNoRows(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	return err
}

// wrap adds context to unexpected errors and leaves the module's own as
// they are, for errors.Is.
func wrap(what string, err error) error {
	var invalidErr *InvalidError
	var contactsInvalid *contacts.InvalidError
	switch {
	case err == nil, errors.Is(err, ErrNotFound), errors.Is(err, ErrForbidden), errors.Is(err, ErrInvalidCursor),
		errors.Is(err, ErrMailOff), errors.Is(err, ErrNoSettings), errors.As(err, &invalidErr):
		return err
	case errors.As(err, &contactsInvalid):
		return &InvalidError{Field: contactsInvalid.Field, Required: contactsInvalid.Required, Message: contactsInvalid.Message}
	}
	return fmt.Errorf("forms: %s: %w", what, err)
}
