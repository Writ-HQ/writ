// Package petitions is the petitions module (decision 0068): petitions,
// each with a public page to sign, and the signatures on them. Signers
// are people in contacts; they never sign in.
//
// It is the petitions pack, for campaigns, advocacy groups and charities.
// Owners, admins and staff read and write petitions (PetitionRead,
// PetitionWrite); owners and admins open, close and delete them, remove
// signatures and make signature sheets (PetitionManage). The public signs
// on a petition's page, confirmed by an email link (public.go). What a
// stranger typed, postal codes and comments are personal data: never log
// them.
package petitions

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/Writ-HQ/writ/api/internal/audit"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/contacts"
	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/events"
	"github.com/Writ-HQ/writ/api/internal/jobs"
	"github.com/Writ-HQ/writ/api/internal/messaging"
	"github.com/Writ-HQ/writ/api/internal/petitions/petitionsdb"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

// Limits, which the database also keeps where it can.
const (
	MaxTitleRunes       = 200
	MaxStatementRunes   = 8000
	MaxAddressedToRunes = 200
	MaxCommentRunes     = 500
	MaxGoal             = 10_000_000
	MaxTags             = 10
	DefaultPageSize     = 50
	MaxPageSize         = 100
	// PendingLifetime is how long a signature waits for its link to be
	// followed.
	PendingLifetime   = 7 * 24 * time.Hour
	publicKeyAlphabet = "abcdefghijklmnopqrstuvwxyz0123456789"
)

var (
	// ErrNotFound means the petition, signature or person does not exist
	// in the tenant, or has been deleted.
	ErrNotFound = errors.New("petitions: not found")
	// ErrForbidden means the caller's role does not allow this.
	ErrForbidden = errors.New("petitions: not allowed")
	// ErrInvalidCursor means the cursor was not one this service issued.
	ErrInvalidCursor = errors.New("petitions: invalid cursor")
	// ErrNoSettings means the workspace has no mail settings, so a
	// petition cannot open: its page says who is asking, and the link to
	// confirm is sent in the workspace's name.
	ErrNoSettings = errors.New("petitions: the workspace has no mail settings")
	// ErrMailOff means this deployment cannot send email (MAIL_FROM), so
	// no one could confirm a signature.
	ErrMailOff = errors.New("petitions: email is not set up on this server")
)

// ConflictError means the request clashes with how things stand.
type ConflictError struct{ Message string }

func (e *ConflictError) Error() string { return "petitions: " + e.Message }

func conflict(msg string) error { return &ConflictError{Message: msg} }

// InvalidError means the input broke a rule; Field names the field.
type InvalidError struct {
	Field    string
	Required bool
	Message  string
}

func (e *InvalidError) Error() string { return "petitions: " + e.Message }

func invalid(field, format string, args ...any) error {
	return &InvalidError{Field: field, Message: fmt.Sprintf(format, args...)}
}

// Status is where a petition stands.
type Status string

// The statuses. An open petition past its ClosesAt is Closed.
const (
	Draft  Status = "draft"
	Open   Status = "open"
	Closed Status = "closed"
)

// Text is what a petition says, and what people sign. Once anyone has
// signed, it cannot change.
type Text struct {
	TitleEN, TitleFR         *string
	StatementEN, StatementFR string
	AddressedTo              string
}

// Settings is what may change about a petition at any time.
type Settings struct {
	Goal          *int
	ShowCount     bool
	AskPostalCode bool
	AskComment    bool
	TagIDs        []uuid.UUID
	ClosesAt      *time.Time
}

// Input is a petition as sent.
type Input struct {
	Text
	Settings
}

// Petition is a petition.
type Petition struct {
	ID uuid.UUID
	Text
	Settings
	Status     Status
	OpenedAt   *time.Time
	Signatures int
	PublicKey  string
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

// Signer is the person who signed. Deleted is true, and the names empty,
// when their record has been deleted.
type Signer struct {
	ID                  uuid.UUID
	FirstName, LastName string
	Deleted             bool
}

// Signature is a confirmed signature.
type Signature struct {
	ID         uuid.UUID
	Person     Signer
	PostalCode *string
	Comment    *string
	Language   string
	SignedAt   time.Time
}

// Service implements the petitions module.
type Service struct {
	db       database.Beginner
	inserter jobs.Inserter
	events   events.Publisher
	mailOn   bool
	now      func() time.Time
}

// NewService returns a Service. inserter queues confirmation links;
// mailOn says whether this deployment can send email; events, if not nil,
// is told of signatures and of people added from a petition's page.
func NewService(db database.Beginner, inserter jobs.Inserter, e events.Publisher, mailOn bool) *Service {
	return &Service{db: db, inserter: inserter, events: e, mailOn: mailOn, now: time.Now}
}

// WithClock sets the clock, for tests.
func (s *Service) WithClock(now func() time.Time) *Service {
	s.now = now
	return s
}

func allowed(m tenants.Membership, p tenants.Permission) error {
	if !m.Role.Can(p) {
		return ErrForbidden
	}
	return nil
}

// List returns one page of petitions, newest first, only those with
// status when it is set, and the cursor for the next page ("" for the
// last).
func (s *Service) List(ctx context.Context, user auth.User, m tenants.Membership, status *Status, cursor string, limit int) ([]Petition, string, error) {
	if err := allowed(m, tenants.PetitionRead); err != nil {
		return nil, "", err
	}
	if status != nil && *status != Draft && *status != Open && *status != Closed {
		return nil, "", invalid("status", "status must be draft, open or closed.")
	}
	after, err := decodeCursor(cursor)
	if err != nil {
		return nil, "", err
	}
	if limit <= 0 {
		limit = DefaultPageSize
	}
	var out []Petition
	var next string
	err = database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := petitionsdb.New(tx)
		params := petitionsdb.ListPetitionsParams{Now: new(s.now()), PageSize: int32(limit + 1)} //nolint:gosec // a page size
		if status != nil {
			params.Status = new(string(*status))
		}
		if after != uuid.Nil {
			exists, err := q.PetitionExists(ctx, after)
			if err != nil {
				return err
			}
			if !exists {
				return ErrInvalidCursor
			}
			params.AfterID = someone(after)
		}
		rows, err := q.ListPetitions(ctx, params)
		if err != nil {
			return err
		}
		if len(rows) > limit {
			rows = rows[:limit]
			next = encodeCursor(rows[limit-1].ID)
		}
		out = make([]Petition, len(rows))
		for i, r := range rows {
			out[i] = s.toPetition(petitionsdb.GetPetitionRow(r))
		}
		return nil
	})
	return out, next, wrap("listing petitions", err)
}

// Get returns a petition.
func (s *Service) Get(ctx context.Context, user auth.User, m tenants.Membership, id uuid.UUID) (Petition, error) {
	if err := allowed(m, tenants.PetitionRead); err != nil {
		return Petition{}, err
	}
	var out Petition
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		row, err := petitionsdb.New(tx).GetPetition(ctx, id)
		out = s.toPetition(row)
		return notFoundIfNoRows(err)
	})
	return out, wrap("reading a petition", err)
}

// Create writes a petition, as a draft.
func (s *Service) Create(ctx context.Context, user auth.User, m tenants.Membership, in Input) (Petition, error) {
	if err := allowed(m, tenants.PetitionWrite); err != nil {
		return Petition{}, err
	}
	if err := validInput(&in); err != nil {
		return Petition{}, err
	}
	key, err := newPublicKey()
	if err != nil {
		return Petition{}, err
	}
	var out Petition
	err = database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		if err := checkTags(ctx, tx, in.TagIDs); err != nil {
			return err
		}
		q := petitionsdb.New(tx)
		id, err := q.CreatePetition(ctx, petitionsdb.CreatePetitionParams{
			TitleEn: in.TitleEN, TitleFr: in.TitleFR, StatementEn: in.StatementEN, StatementFr: in.StatementFR, AddressedTo: in.AddressedTo,
			Goal: goalParam(in.Goal), ShowCount: in.ShowCount, AskPostalCode: in.AskPostalCode, AskComment: in.AskComment,
			TagIds: in.TagIDs, ClosesAt: in.ClosesAt, PublicKey: key, CreatedBy: someone(user.ID),
		})
		if err != nil {
			return err
		}
		row, err := q.GetPetition(ctx, id)
		if err != nil {
			return err
		}
		out = s.toPetition(row)
		return audit.Record(ctx, tx, audit.Event{
			TenantID: m.Tenant.ID, ActorUserID: user.ID, Action: "petition.created", EntityType: "petition", EntityID: id,
		})
	})
	return out, wrap("writing a petition", err)
}

// Update replaces everything about a petition but its key and status.
// Once anyone has signed, its Text is what they signed and cannot change.
func (s *Service) Update(ctx context.Context, user auth.User, m tenants.Membership, id uuid.UUID, in Input) (Petition, error) {
	if err := allowed(m, tenants.PetitionWrite); err != nil {
		return Petition{}, err
	}
	if err := validInput(&in); err != nil {
		return Petition{}, err
	}
	var out Petition
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := petitionsdb.New(tx)
		was, err := q.GetPetitionForUpdate(ctx, id)
		if err != nil {
			return notFoundIfNoRows(err)
		}
		if !sameText(textOf(was), in.Text) {
			signed, err := q.HasSignatures(ctx, id)
			if err != nil {
				return err
			}
			if signed {
				return conflict("People have signed: the titles, statements and who it is addressed to cannot change.")
			}
		}
		if err := checkTags(ctx, tx, in.TagIDs); err != nil {
			return err
		}
		if err := q.UpdatePetition(ctx, petitionsdb.UpdatePetitionParams{
			ID: id, TitleEn: in.TitleEN, TitleFr: in.TitleFR, StatementEn: in.StatementEN, StatementFr: in.StatementFR,
			AddressedTo: in.AddressedTo, Goal: goalParam(in.Goal), ShowCount: in.ShowCount, AskPostalCode: in.AskPostalCode,
			AskComment: in.AskComment, TagIds: in.TagIDs, ClosesAt: in.ClosesAt,
		}); err != nil {
			return err
		}
		row, err := q.GetPetition(ctx, id)
		if err != nil {
			return err
		}
		out = s.toPetition(row)
		return audit.Record(ctx, tx, audit.Event{
			TenantID: m.Tenant.ID, ActorUserID: user.ID, Action: "petition.updated", EntityType: "petition", EntityID: id,
		})
	})
	return out, wrap("changing a petition", err)
}

// OpenPetition opens a petition for signatures, a draft or a closed one.
// It needs the workspace's mail settings, a closing time not yet passed,
// and a statement in each language it has a title in.
func (s *Service) OpenPetition(ctx context.Context, user auth.User, m tenants.Membership, id uuid.UUID) (Petition, error) {
	return s.setStatus(ctx, user, m, id, Open)
}

// ClosePetition stops a petition taking signatures.
func (s *Service) ClosePetition(ctx context.Context, user auth.User, m tenants.Membership, id uuid.UUID) (Petition, error) {
	return s.setStatus(ctx, user, m, id, Closed)
}

func (s *Service) setStatus(ctx context.Context, user auth.User, m tenants.Membership, id uuid.UUID, to Status) (Petition, error) {
	if err := allowed(m, tenants.PetitionManage); err != nil {
		return Petition{}, err
	}
	var out Petition
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := petitionsdb.New(tx)
		was, err := q.GetPetitionForUpdate(ctx, id)
		if err != nil {
			return notFoundIfNoRows(err)
		}
		now := statusOf(was.Status, was.ClosesAt, s.now())
		switch {
		case to == Open && now == Open, to == Closed && now == Closed && Status(was.Status) == Closed:
			// Already so: nothing to record.
		case to == Open:
			if err := s.canOpen(ctx, tx, was); err != nil {
				return err
			}
			if err := q.OpenPetition(ctx, id); err != nil {
				return err
			}
		case now == Draft:
			return conflict("The petition is a draft: it has not opened.")
		default:
			if err := q.ClosePetition(ctx, id); err != nil {
				return err
			}
		}
		row, err := q.GetPetition(ctx, id)
		if err != nil {
			return err
		}
		out = s.toPetition(row)
		if Status(row.Status) == Status(was.Status) {
			return nil
		}
		return audit.Record(ctx, tx, audit.Event{
			TenantID: m.Tenant.ID, ActorUserID: user.ID, Action: "petition." + map[Status]string{Open: "opened", Closed: "closed"}[to],
			EntityType: "petition", EntityID: id,
		})
	})
	return out, wrap("opening or closing a petition", err)
}

// canOpen says why a petition may not open, if it may not.
func (s *Service) canOpen(ctx context.Context, tx pgx.Tx, p petitionsdb.Petition) error {
	if p.ClosesAt != nil && !p.ClosesAt.After(s.now()) {
		return conflict("Its closing time has passed: change closes_at first.")
	}
	if p.TitleEn != nil && strings.TrimSpace(p.StatementEn) == "" {
		return conflict("It has an English title but no English statement.")
	}
	if p.TitleFr != nil && strings.TrimSpace(p.StatementFr) == "" {
		return conflict("It has a French title but no French statement.")
	}
	settings, err := messaging.SettingsFor(ctx, tx)
	if err != nil {
		return err
	}
	if settings == nil {
		return ErrNoSettings
	}
	return nil
}

// Delete deletes a petition: its page closes, and the purge removes it
// with its signatures 90 days later. The people who signed stay.
func (s *Service) Delete(ctx context.Context, user auth.User, m tenants.Membership, id uuid.UUID) error {
	if err := allowed(m, tenants.PetitionManage); err != nil {
		return err
	}
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := petitionsdb.New(tx)
		if _, err := q.GetPetitionForUpdate(ctx, id); err != nil {
			return notFoundIfNoRows(err)
		}
		if err := q.DeletePetition(ctx, id); err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.Event{
			TenantID: m.Tenant.ID, ActorUserID: user.ID, Action: "petition.deleted", EntityType: "petition", EntityID: id,
		})
	})
	return wrap("deleting a petition", err)
}

// Signatures returns one page of a petition's confirmed signatures, newest
// first, and the cursor for the next page ("" for the last).
func (s *Service) Signatures(ctx context.Context, user auth.User, m tenants.Membership, petitionID uuid.UUID, cursor string, limit int) ([]Signature, string, error) {
	if err := allowed(m, tenants.PetitionRead); err != nil {
		return nil, "", err
	}
	after, err := decodeCursor(cursor)
	if err != nil {
		return nil, "", err
	}
	if limit <= 0 {
		limit = DefaultPageSize
	}
	var out []Signature
	var next string
	err = database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := petitionsdb.New(tx)
		if _, err := q.GetPetition(ctx, petitionID); err != nil {
			return notFoundIfNoRows(err)
		}
		params := petitionsdb.ListSignaturesParams{PetitionID: petitionID, PageSize: int32(limit + 1)} //nolint:gosec // a page size
		if after != uuid.Nil {
			ok, err := q.SignatureExists(ctx, petitionsdb.SignatureExistsParams{ID: after, PetitionID: petitionID})
			if err != nil {
				return err
			}
			if !ok {
				return ErrInvalidCursor
			}
			params.AfterID = someone(after)
		}
		rows, err := q.ListSignatures(ctx, params)
		if err != nil {
			return err
		}
		if len(rows) > limit {
			rows = rows[:limit]
			next = encodeCursor(rows[limit-1].ID)
		}
		ids := make([]uuid.UUID, 0, len(rows))
		for _, r := range rows {
			ids = append(ids, r.PersonID.UUID)
		}
		names, err := contacts.Names(ctx, tx, ids)
		if err != nil {
			return err
		}
		out = make([]Signature, len(rows))
		for i, r := range rows {
			signer := Signer{ID: r.PersonID.UUID, Deleted: true}
			if n, ok := names[r.PersonID.UUID]; ok {
				signer = Signer{ID: n.ID, FirstName: n.FirstName, LastName: n.LastName}
			}
			out[i] = Signature{ID: r.ID, Person: signer, PostalCode: r.PostalCode, Comment: r.Comment, Language: r.Language, SignedAt: *r.ConfirmedAt}
		}
		return nil
	})
	return out, next, wrap("listing signatures", err)
}

// RemoveSignature takes a signature off a petition: it stops counting,
// and its postal code and comment are cleared. The person stays.
func (s *Service) RemoveSignature(ctx context.Context, user auth.User, m tenants.Membership, petitionID, id uuid.UUID) error {
	if err := allowed(m, tenants.PetitionManage); err != nil {
		return err
	}
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := petitionsdb.New(tx)
		if _, err := q.GetPetition(ctx, petitionID); err != nil {
			return notFoundIfNoRows(err)
		}
		n, err := q.RemoveSignature(ctx, petitionsdb.RemoveSignatureParams{ID: id, PetitionID: petitionID, RemovedBy: someone(user.ID)})
		if err != nil {
			return err
		}
		if n == 0 {
			return ErrNotFound
		}
		return audit.Record(ctx, tx, audit.Event{
			TenantID: m.Tenant.ID, ActorUserID: user.ID, Action: "petition_signature.removed", EntityType: "petition_signature", EntityID: id,
			Metadata: map[string]any{"petition_id": petitionID},
		})
	})
	return wrap("removing a signature", err)
}

// RecordSheet records, in the audit log, that a signature sheet was made
// of a petition: the web app gathers it from Signatures, like an export.
func (s *Service) RecordSheet(ctx context.Context, user auth.User, m tenants.Membership, petitionID uuid.UUID) error {
	if err := allowed(m, tenants.PetitionManage); err != nil {
		return err
	}
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		row, err := petitionsdb.New(tx).GetPetition(ctx, petitionID)
		if err != nil {
			return notFoundIfNoRows(err)
		}
		return audit.Record(ctx, tx, audit.Event{
			TenantID: m.Tenant.ID, ActorUserID: user.ID, Action: "petition.sheet_opened", EntityType: "petition", EntityID: petitionID,
			Metadata: map[string]any{"signatures": row.Signatures},
		})
	})
	return wrap("recording a signature sheet", err)
}

// validInput trims and checks a petition as sent.
func validInput(in *Input) error {
	for _, n := range []struct {
		field string
		title **string
	}{{"title_en", &in.TitleEN}, {"title_fr", &in.TitleFR}} {
		if *n.title == nil {
			continue
		}
		v := strings.TrimSpace(**n.title)
		if v == "" {
			*n.title = nil
			continue
		}
		if utf8.RuneCountInString(v) > MaxTitleRunes || strings.ContainsFunc(v, unicode.IsControl) {
			return invalid(n.field, "%s must be one line of at most %d characters.", n.field, MaxTitleRunes)
		}
		*n.title = &v
	}
	if in.TitleEN == nil && in.TitleFR == nil {
		return &InvalidError{Field: "title_en", Required: true, Message: "title_en or title_fr is required."}
	}
	for _, st := range []struct {
		field string
		text  *string
	}{{"statement_en", &in.StatementEN}, {"statement_fr", &in.StatementFR}} {
		*st.text = strings.TrimSpace(*st.text)
		if utf8.RuneCountInString(*st.text) > MaxStatementRunes || !utf8.ValidString(*st.text) {
			return invalid(st.field, "%s must be at most %d characters.", st.field, MaxStatementRunes)
		}
	}
	in.AddressedTo = strings.TrimSpace(in.AddressedTo)
	if utf8.RuneCountInString(in.AddressedTo) > MaxAddressedToRunes || strings.ContainsFunc(in.AddressedTo, unicode.IsControl) {
		return invalid("addressed_to", "addressed_to must be one line of at most %d characters.", MaxAddressedToRunes)
	}
	if in.Goal != nil && (*in.Goal < 1 || *in.Goal > MaxGoal) {
		return invalid("goal", "goal must be from 1 to %d.", MaxGoal)
	}
	in.TagIDs = slices.Compact(slices.SortedFunc(slices.Values(in.TagIDs), func(a, b uuid.UUID) int {
		return strings.Compare(a.String(), b.String())
	}))
	if len(in.TagIDs) > MaxTags {
		return invalid("tag_ids", "A petition gives at most %d tags.", MaxTags)
	}
	if in.TagIDs == nil {
		in.TagIDs = []uuid.UUID{}
	}
	return nil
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

// statusOf is a petition's status at now: an open petition past its
// closing time is closed.
func statusOf(stored string, closesAt *time.Time, now time.Time) Status {
	if Status(stored) == Open && closesAt != nil && !closesAt.After(now) {
		return Closed
	}
	return Status(stored)
}

func textOf(p petitionsdb.Petition) Text {
	return Text{TitleEN: p.TitleEn, TitleFR: p.TitleFr, StatementEN: p.StatementEn, StatementFR: p.StatementFr, AddressedTo: p.AddressedTo}
}

func sameText(a, b Text) bool {
	same := func(x, y *string) bool { return (x == nil) == (y == nil) && (x == nil || *x == *y) }
	return same(a.TitleEN, b.TitleEN) && same(a.TitleFR, b.TitleFR) && a.StatementEN == b.StatementEN &&
		a.StatementFR == b.StatementFR && a.AddressedTo == b.AddressedTo
}

func (s *Service) toPetition(r petitionsdb.GetPetitionRow) Petition {
	var goal *int
	if r.Goal.Valid {
		goal = new(int(r.Goal.Int32))
	}
	return Petition{
		ID:   r.ID,
		Text: Text{TitleEN: r.TitleEn, TitleFR: r.TitleFr, StatementEN: r.StatementEn, StatementFR: r.StatementFr, AddressedTo: r.AddressedTo},
		Settings: Settings{Goal: goal, ShowCount: r.ShowCount, AskPostalCode: r.AskPostalCode, AskComment: r.AskComment,
			TagIDs: r.TagIds, ClosesAt: r.ClosesAt},
		Status: statusOf(r.Status, r.ClosesAt, s.now()), OpenedAt: r.OpenedAt, Signatures: int(r.Signatures), PublicKey: r.PublicKey,
		CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
	}
}

func goalParam(goal *int) pgtype.Int4 {
	if goal == nil {
		return pgtype.Int4{}
	}
	return pgtype.Int4{Int32: int32(*goal), Valid: true} //nolint:gosec // checked against MaxGoal
}

// title is a petition's title in a language, or the other's.
func title(en, fr *string, language string) string {
	if language == "fr" && fr != nil {
		return *fr
	}
	if en != nil {
		return *en
	}
	if fr != nil {
		return *fr
	}
	return ""
}

// newPublicKey returns a petition page's key: 12 random letters and
// digits.
func newPublicKey() (string, error) {
	var raw [12]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	out := make([]byte, len(raw))
	for i, b := range raw {
		out[i] = publicKeyAlphabet[int(b)%len(publicKeyAlphabet)]
	}
	return string(out), nil
}

func encodeCursor(id uuid.UUID) string {
	return base64.RawURLEncoding.EncodeToString(id[:])
}

func decodeCursor(cursor string) (uuid.UUID, error) {
	if cursor == "" {
		return uuid.Nil, nil
	}
	raw, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil {
		return uuid.Nil, ErrInvalidCursor
	}
	id, err := uuid.FromBytes(raw)
	if err != nil || id == uuid.Nil {
		return uuid.Nil, ErrInvalidCursor
	}
	return id, nil
}

func someone(id uuid.UUID) uuid.NullUUID { return uuid.NullUUID{UUID: id, Valid: true} }

func notFoundIfNoRows(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	return err
}

func wrap(doing string, err error) error {
	if err == nil {
		return nil
	}
	var inv *InvalidError
	var con *ConflictError
	if errors.Is(err, ErrNotFound) || errors.Is(err, ErrForbidden) || errors.Is(err, ErrInvalidCursor) || errors.Is(err, ErrNoSettings) ||
		errors.Is(err, ErrMailOff) || errors.As(err, &inv) || errors.As(err, &con) {
		return err
	}
	return fmt.Errorf("petitions: %s: %w", doing, err)
}
