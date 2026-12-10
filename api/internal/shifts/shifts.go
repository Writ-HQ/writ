// Package shifts is the volunteer shifts module (decision 0063): the
// skills a workspace asks volunteers for, each person's skills and
// availability, shifts and who is on them, and the hours volunteers gave.
// Volunteers are people in contacts; they never sign in.
//
// It is part of the nonprofit pack. Owners, admins and staff read and
// work with shifts (ShiftRead, ShiftWrite); owners and admins keep the
// list of skills and delete shifts (ShiftManage). The public asks for a
// place on a shift's page, confirmed by an email link (public.go). Notes
// and what a stranger typed are personal data: never log them.
package shifts

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/audit"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/events"
	"github.com/Writ-HQ/writ/api/internal/jobs"
	"github.com/Writ-HQ/writ/api/internal/shifts/shiftsdb"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

// Limits, which the database also keeps where it can.
const (
	MaxSkills         = 50
	MaxShiftSkills    = 20
	MaxNameRunes      = 100
	MaxTitleRunes     = 200
	MaxDescRunes      = 4000
	MaxPlaceRunes     = 300
	MaxNoteRunes      = 500
	MaxSpots          = 1000
	MaxShiftLength    = 24 * time.Hour
	MaxMinutes        = 1440
	DefaultPageSize   = 50
	MaxPageSize       = 100
	HoldLifetime      = 24 * time.Hour
	publicKeyAlphabet = "abcdefghijklmnopqrstuvwxyz0123456789"
)

var (
	// ErrNotFound means the skill, shift, sign-up, person or hours do not
	// exist in the tenant, or have been deleted.
	ErrNotFound = errors.New("shifts: not found")
	// ErrForbidden means the caller's role does not allow this.
	ErrForbidden = errors.New("shifts: not allowed")
	// ErrInvalidCursor means the cursor was not one this service issued.
	ErrInvalidCursor = errors.New("shifts: invalid cursor")
	// ErrFull means no place is left on the shift.
	ErrFull = errors.New("shifts: the shift is full")
	// ErrMailOff means this deployment cannot send email (MAIL_FROM), so
	// no one could confirm a place asked for on a shift's page.
	ErrMailOff = errors.New("shifts: email is not set up on this server")
)

// ConflictError means the request clashes with how things stand.
type ConflictError struct{ Message string }

func (e *ConflictError) Error() string { return "shifts: " + e.Message }

func conflict(msg string) error { return &ConflictError{Message: msg} }

// InvalidError means the input broke a rule; Field names the field.
type InvalidError struct {
	Field    string
	Required bool
	Message  string
}

func (e *InvalidError) Error() string { return "shifts: " + e.Message }

func invalid(field, format string, args ...any) error {
	return &InvalidError{Field: field, Message: fmt.Sprintf(format, args...)}
}

// Teammate is a member of the team as a shift shows them.
type Teammate struct {
	ID          uuid.UUID
	DisplayName string
}

// Skill is a skill a shift may want.
type Skill struct {
	ID                   uuid.UUID
	NameEN, NameFR       *string
	Archived             bool
	CreatedAt, UpdatedAt time.Time
}

// SkillInput is a skill as sent.
type SkillInput struct {
	NameEN, NameFR *string
	Archived       bool
}

// ShiftDetails is what a shift is: what, where and when. The team's
// shifts and their public pages share it.
type ShiftDetails struct {
	TitleEN, TitleFR             *string
	DescriptionEN, DescriptionFR string
	Place                        string
	StartsAt, EndsAt             time.Time
}

// Shift is a volunteer shift.
type Shift struct {
	ID uuid.UUID
	ShiftDetails
	Spots int
	// Taken counts places filled, and holds still waiting to be
	// confirmed.
	Taken                int
	SkillIDs             []uuid.UUID
	Public               bool
	PublicKey            string
	CreatedAt, UpdatedAt time.Time
}

// ShiftInput is a shift as sent.
type ShiftInput struct {
	ShiftDetails
	Spots    int
	SkillIDs []uuid.UUID
	Public   bool
}

// When picks the shifts a list shows.
type When string

// The lists of shifts.
const (
	Upcoming When = "upcoming"
	Past     When = "past"
)

// Service implements the shifts module.
type Service struct {
	db       database.Beginner
	inserter jobs.Inserter
	events   events.Publisher
	mailOn   bool
	now      func() time.Time
}

// NewService returns a Service. inserter queues confirmation links;
// mailOn says whether this deployment can send email; events, if not nil,
// is told of people added from a shift's page.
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

// ---- Skills ----

// ListSkills returns every skill, archived ones last.
func (s *Service) ListSkills(ctx context.Context, user auth.User, m tenants.Membership) ([]Skill, error) {
	if err := allowed(m, tenants.ShiftRead); err != nil {
		return nil, err
	}
	var out []Skill
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		rows, err := shiftsdb.New(tx).ListSkills(ctx)
		out = make([]Skill, len(rows))
		for i, r := range rows {
			out[i] = toSkill(r)
		}
		return err
	})
	return out, wrap("listing skills", err)
}

// CreateSkill adds a skill.
func (s *Service) CreateSkill(ctx context.Context, user auth.User, m tenants.Membership, in SkillInput) (Skill, error) {
	if err := allowed(m, tenants.ShiftManage); err != nil {
		return Skill{}, err
	}
	if err := validNames(&in.NameEN, &in.NameFR, "name", MaxNameRunes); err != nil {
		return Skill{}, err
	}
	var out Skill
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := shiftsdb.New(tx)
		if err := roomForSkill(ctx, q); err != nil {
			return err
		}
		row, err := q.CreateSkill(ctx, shiftsdb.CreateSkillParams{NameEn: in.NameEN, NameFr: in.NameFR, CreatedBy: someone(user.ID)})
		if err != nil {
			return err
		}
		out = toSkill(row)
		return audit.Record(ctx, tx, audit.Event{
			TenantID: m.Tenant.ID, ActorUserID: user.ID, Action: "volunteer_skill.created", EntityType: "volunteer_skill", EntityID: row.ID,
		})
	})
	return out, wrap("adding a skill", err)
}

// UpdateSkill replaces a skill's names, and archives it or takes it out
// of the archive.
func (s *Service) UpdateSkill(ctx context.Context, user auth.User, m tenants.Membership, id uuid.UUID, in SkillInput) (Skill, error) {
	if err := allowed(m, tenants.ShiftManage); err != nil {
		return Skill{}, err
	}
	if err := validNames(&in.NameEN, &in.NameFR, "name", MaxNameRunes); err != nil {
		return Skill{}, err
	}
	var out Skill
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := shiftsdb.New(tx)
		was, err := q.GetSkillForUpdate(ctx, id)
		if err != nil {
			return notFoundIfNoRows(err)
		}
		if was.ArchivedAt != nil && !in.Archived {
			if err := roomForSkill(ctx, q); err != nil {
				return err
			}
		}
		row, err := q.UpdateSkill(ctx, shiftsdb.UpdateSkillParams{ID: id, NameEn: in.NameEN, NameFr: in.NameFR, Archived: in.Archived})
		if err != nil {
			return err
		}
		out = toSkill(row)
		return audit.Record(ctx, tx, audit.Event{
			TenantID: m.Tenant.ID, ActorUserID: user.ID, Action: "volunteer_skill.updated", EntityType: "volunteer_skill", EntityID: id,
			Metadata: map[string]any{"archived": in.Archived},
		})
	})
	return out, wrap("changing a skill", err)
}

// roomForSkill says whether the workspace may have one more skill not
// archived.
func roomForSkill(ctx context.Context, q *shiftsdb.Queries) error {
	n, err := q.CountLiveSkills(ctx)
	if err != nil {
		return err
	}
	if n >= MaxSkills {
		return conflict(fmt.Sprintf("A workspace has at most %d skills not archived.", MaxSkills))
	}
	return nil
}

// checkSkills returns ids without repeats, if each is a skill not
// archived, or one the thing already had (kept).
func checkSkills(ctx context.Context, q *shiftsdb.Queries, ids, kept []uuid.UUID, most int) ([]uuid.UUID, error) {
	const field = "skill_ids"
	out := make([]uuid.UUID, 0, len(ids))
	for _, id := range ids {
		if !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	if len(out) > most {
		return nil, invalid(field, "%s may name at most %d skills.", field, most)
	}
	live, err := q.LiveSkillsAmong(ctx, out)
	if err != nil {
		return nil, err
	}
	for _, id := range out {
		if !slices.Contains(live, id) && !slices.Contains(kept, id) {
			return nil, invalid(field, "%s must name the workspace's skills that are not archived.", field)
		}
	}
	return out, nil
}

// ---- Shifts ----

// ListShifts returns one page of shifts, and the cursor for the next page
// ("" for the last).
func (s *Service) ListShifts(ctx context.Context, user auth.User, m tenants.Membership, when When, cursor string, limit int) ([]Shift, string, error) {
	if err := allowed(m, tenants.ShiftRead); err != nil {
		return nil, "", err
	}
	after, err := decodeCursor(cursor)
	if err != nil {
		return nil, "", err
	}
	if limit <= 0 {
		limit = DefaultPageSize
	}
	var out []Shift
	var next string
	err = database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := shiftsdb.New(tx)
		var afterAt *time.Time
		if after != uuid.Nil {
			at, err := q.ShiftStartsAt(ctx, after)
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrInvalidCursor
			}
			if err != nil {
				return err
			}
			afterAt = &at
		}
		page := shiftsdb.ListUpcomingShiftsParams{Now: s.now(), AfterAt: afterAt, AfterID: after, PageSize: int32(limit + 1)} //nolint:gosec // a page size
		var rows []shiftsdb.GetShiftRow
		var err error
		if when == Past {
			rows, err = shiftRows(q.ListPastShifts(ctx, shiftsdb.ListPastShiftsParams(page)))
		} else {
			rows, err = shiftRows(q.ListUpcomingShifts(ctx, page))
		}
		if err != nil {
			return err
		}
		if len(rows) > limit {
			rows = rows[:limit]
			next = encodeCursor(rows[limit-1].ID)
		}
		out = make([]Shift, len(rows))
		for i, r := range rows {
			out[i] = toShift(r)
		}
		return nil
	})
	return out, next, wrap("listing shifts", err)
}

// listedShift is a row of either list of shifts: both are a shift and
// the places taken, as GetShift returns them.
type listedShift interface {
	shiftsdb.ListPastShiftsRow | shiftsdb.ListUpcomingShiftsRow
}

func shiftRows[R listedShift](got []R, err error) ([]shiftsdb.GetShiftRow, error) {
	out := make([]shiftsdb.GetShiftRow, len(got))
	for i, r := range got {
		out[i] = shiftsdb.GetShiftRow(r)
	}
	return out, err
}

// GetShift returns a shift.
func (s *Service) GetShift(ctx context.Context, user auth.User, m tenants.Membership, id uuid.UUID) (Shift, error) {
	if err := allowed(m, tenants.ShiftRead); err != nil {
		return Shift{}, err
	}
	var out Shift
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		row, err := shiftsdb.New(tx).GetShift(ctx, id)
		out = toShift(row)
		return notFoundIfNoRows(err)
	})
	return out, wrap("reading a shift", err)
}

// CreateShift adds a shift.
func (s *Service) CreateShift(ctx context.Context, user auth.User, m tenants.Membership, in ShiftInput) (Shift, error) {
	if err := allowed(m, tenants.ShiftWrite); err != nil {
		return Shift{}, err
	}
	if err := validShift(&in); err != nil {
		return Shift{}, err
	}
	key, err := newPublicKey()
	if err != nil {
		return Shift{}, err
	}
	var out Shift
	err = database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := shiftsdb.New(tx)
		skills, err := checkSkills(ctx, q, in.SkillIDs, nil, MaxShiftSkills)
		if err != nil {
			return err
		}
		id, err := q.CreateShift(ctx, shiftsdb.CreateShiftParams{
			TitleEn: in.TitleEN, TitleFr: in.TitleFR, DescriptionEn: in.DescriptionEN, DescriptionFr: in.DescriptionFR, Place: in.Place,
			StartsAt: in.StartsAt, EndsAt: in.EndsAt, Spots: int32(in.Spots), SkillIds: skills, Public: in.Public, PublicKey: key, //nolint:gosec // checked against MaxSpots
			CreatedBy: someone(user.ID),
		})
		if err != nil {
			return err
		}
		row, err := q.GetShift(ctx, id)
		if err != nil {
			return err
		}
		out = toShift(row)
		return audit.Record(ctx, tx, audit.Event{
			TenantID: m.Tenant.ID, ActorUserID: user.ID, Action: "shift.created", EntityType: "shift", EntityID: id,
			Metadata: map[string]any{"public": in.Public},
		})
	})
	return out, wrap("adding a shift", err)
}

// UpdateShift replaces everything about a shift but its key. Its spots
// cannot fall below the places taken, and once anyone on it has been
// marked attended or a no-show it cannot be moved to start later than
// now. Hours from its attended places, as they were logged, follow its
// new times; hours the team changed stay as they are.
func (s *Service) UpdateShift(ctx context.Context, user auth.User, m tenants.Membership, id uuid.UUID, in ShiftInput) (Shift, error) {
	if err := allowed(m, tenants.ShiftWrite); err != nil {
		return Shift{}, err
	}
	if err := validShift(&in); err != nil {
		return Shift{}, err
	}
	var out Shift
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := shiftsdb.New(tx)
		was, err := lockShift(ctx, q, id)
		if err != nil {
			return err
		}
		skills, err := checkSkills(ctx, q, in.SkillIDs, was.SkillIDs, MaxShiftSkills)
		if err != nil {
			return err
		}
		if was.Taken > in.Spots {
			return conflict(fmt.Sprintf("%d places are taken: spots cannot be fewer.", was.Taken))
		}
		if in.StartsAt.After(s.now()) {
			marked, err := q.ShiftHasMarkedPlaces(ctx, id)
			if err != nil {
				return err
			}
			if marked {
				return conflict("People on the shift have been marked attended or a no-show: it cannot start later than now.")
			}
		}
		if err := q.UpdateShift(ctx, shiftsdb.UpdateShiftParams{
			ID: id, TitleEn: in.TitleEN, TitleFr: in.TitleFR, DescriptionEn: in.DescriptionEN, DescriptionFr: in.DescriptionFR, Place: in.Place,
			StartsAt: in.StartsAt, EndsAt: in.EndsAt, Spots: int32(in.Spots), SkillIds: skills, Public: in.Public, //nolint:gosec // checked against MaxSpots
		}); err != nil {
			return err
		}
		if !in.StartsAt.Equal(was.StartsAt) || !in.EndsAt.Equal(was.EndsAt) {
			if _, err := q.MoveShiftHours(ctx, shiftsdb.MoveShiftHoursParams{
				ShiftID: someone(id),
				OldDay:  m.Tenant.Today(was.StartsAt), OldMinutes: int32(shiftMinutes(was.StartsAt, was.EndsAt)), //nolint:gosec // at most MaxMinutes
				NewDay: m.Tenant.Today(in.StartsAt), NewMinutes: int32(shiftMinutes(in.StartsAt, in.EndsAt)), //nolint:gosec // at most MaxMinutes
			}); err != nil {
				return err
			}
		}
		row, err := q.GetShift(ctx, id)
		if err != nil {
			return err
		}
		out = toShift(row)
		return audit.Record(ctx, tx, audit.Event{
			TenantID: m.Tenant.ID, ActorUserID: user.ID, Action: "shift.updated", EntityType: "shift", EntityID: id,
			Metadata: map[string]any{"public": in.Public},
		})
	})
	return out, wrap("changing a shift", err)
}

// DeleteShift deletes a shift. Hours given on it stay the volunteers'.
func (s *Service) DeleteShift(ctx context.Context, user auth.User, m tenants.Membership, id uuid.UUID) error {
	if err := allowed(m, tenants.ShiftManage); err != nil {
		return err
	}
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := shiftsdb.New(tx)
		if _, err := q.GetShiftForUpdate(ctx, id); err != nil {
			return notFoundIfNoRows(err)
		}
		if err := q.DeleteShift(ctx, id); err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.Event{
			TenantID: m.Tenant.ID, ActorUserID: user.ID, Action: "shift.deleted", EntityType: "shift", EntityID: id,
		})
	})
	return wrap("deleting a shift", err)
}

func validShift(in *ShiftInput) error {
	if err := validNames(&in.TitleEN, &in.TitleFR, "title", MaxTitleRunes); err != nil {
		return err
	}
	for _, d := range []struct {
		field string
		text  *string
	}{{"description_en", &in.DescriptionEN}, {"description_fr", &in.DescriptionFR}} {
		*d.text = strings.TrimSpace(*d.text)
		if utf8.RuneCountInString(*d.text) > MaxDescRunes || !utf8.ValidString(*d.text) {
			return invalid(d.field, "%s must be at most %d characters.", d.field, MaxDescRunes)
		}
	}
	in.Place = strings.TrimSpace(in.Place)
	if utf8.RuneCountInString(in.Place) > MaxPlaceRunes || strings.ContainsFunc(in.Place, unicode.IsControl) {
		return invalid("place", "place must be one line of at most %d characters.", MaxPlaceRunes)
	}
	if in.StartsAt.IsZero() {
		return &InvalidError{Field: "starts_at", Required: true, Message: "starts_at is required."}
	}
	if !in.EndsAt.After(in.StartsAt) || in.EndsAt.Sub(in.StartsAt) > MaxShiftLength {
		return invalid("ends_at", "ends_at must be after starts_at, and at most 24 hours after it.")
	}
	if in.Spots < 1 || in.Spots > MaxSpots {
		return invalid("spots", "spots must be from 1 to %d.", MaxSpots)
	}
	return nil
}

// validNames trims an English and a French name, each one line of at most
// most characters, and needs at least one.
func validNames(en, fr **string, field string, most int) error {
	for _, n := range []struct {
		field string
		name  **string
	}{{field + "_en", en}, {field + "_fr", fr}} {
		if *n.name == nil {
			continue
		}
		v := strings.TrimSpace(**n.name)
		if v == "" {
			*n.name = nil
			continue
		}
		if utf8.RuneCountInString(v) > most || strings.ContainsFunc(v, unicode.IsControl) {
			return invalid(n.field, "%s must be one line of at most %d characters.", n.field, most)
		}
		*n.name = &v
	}
	if *en == nil && *fr == nil {
		return &InvalidError{Field: field + "_en", Required: true, Message: field + "_en or " + field + "_fr is required."}
	}
	return nil
}

func toSkill(r shiftsdb.VolunteerSkill) Skill {
	return Skill{ID: r.ID, NameEN: r.NameEn, NameFR: r.NameFr, Archived: r.ArchivedAt != nil, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt}
}

func toShift(r shiftsdb.GetShiftRow) Shift {
	return Shift{
		ID: r.ID, ShiftDetails: detailsOf(r), Spots: int(r.Spots), Taken: int(r.Taken), SkillIDs: r.SkillIds, Public: r.Public,
		PublicKey: r.PublicKey, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
	}
}

func detailsOf(r shiftsdb.GetShiftRow) ShiftDetails {
	return ShiftDetails{
		TitleEN: r.TitleEn, TitleFR: r.TitleFr, DescriptionEN: r.DescriptionEn, DescriptionFR: r.DescriptionFr, Place: r.Place,
		StartsAt: r.StartsAt, EndsAt: r.EndsAt,
	}
}

// title is a shift's title in a language, or the other's.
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

// newPublicKey returns a shift page's key: 12 random letters and digits.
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
	if errors.Is(err, ErrNotFound) || errors.Is(err, ErrForbidden) || errors.Is(err, ErrInvalidCursor) || errors.Is(err, ErrFull) ||
		errors.Is(err, ErrMailOff) || errors.As(err, &inv) || errors.As(err, &con) {
		return err
	}
	return fmt.Errorf("shifts: %s: %w", doing, err)
}
