// Package breaches is the breaches module (decision 0070): a workspace's
// record of each breach of its people's personal information, the
// assessment of the risk it creates, and when the commissioner and the
// people affected were told.
//
// Anyone on the team may report a possible breach (BreachReport), which
// tells the owners by email. Only owners see and work breaches
// (BreachManage). A record is never deleted: the law requires keeping it.
// Text fields may describe people: never log them; the audit log and the
// history name what changed, never its values.
package breaches

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net/mail"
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
	"github.com/Writ-HQ/writ/api/internal/breaches/breachesdb"
	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/exports"
	"github.com/Writ-HQ/writ/api/internal/jobs"
	"github.com/Writ-HQ/writ/api/internal/messaging"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

// Limits, which the database also keeps.
const (
	MaxTitleRunes   = 200
	MaxTextRunes    = 5000
	MaxNotesRunes   = 2000
	MaxNameRunes    = 200
	MaxEmailRunes   = 254
	MaxPeopleCount  = 100_000_000
	DefaultPageSize = 50
	MaxPageSize     = 100
)

// The values a breach's fields take, as in the database and the API.
var (
	Informations  = []string{"names", "contact_details", "addresses", "dates_of_birth", "case_notes", "health", "financial", "government_id", "donations", "other"}
	Answers       = []string{"yes", "no", "unknown"}
	Levels        = []string{"low", "medium", "high"}
	Commissioners = []string{"federal", "quebec", "alberta", "british_columbia", "other", "none"}
	NotifiedHows  = []string{"email", "mail", "phone", "in_person", "public_notice"}
)

var (
	// ErrNotFound means the breach is not the tenant's.
	ErrNotFound = errors.New("breaches: not found")
	// ErrForbidden means the caller's role does not allow this.
	ErrForbidden = errors.New("breaches: not allowed")
	// ErrInvalidCursor means the cursor was not one this service issued.
	ErrInvalidCursor = errors.New("breaches: invalid cursor")
	// ErrClosed means the breach is closed; it changes only once reopened.
	ErrClosed = errors.New("breaches: closed")
	// ErrNotClosed means a breach that is open was asked to reopen.
	ErrNotClosed = errors.New("breaches: not closed")
)

// InvalidError means the input broke a rule; Field names the field.
type InvalidError struct {
	Field    string
	Required bool
	Message  string
}

func (e *InvalidError) Error() string { return "breaches: " + e.Message }

func invalid(field, format string, args ...any) error {
	return &InvalidError{Field: field, Message: fmt.Sprintf(format, args...)}
}

// IncompleteError means a breach cannot be closed yet; Fields names what
// is missing.
type IncompleteError struct{ Fields []string }

func (e *IncompleteError) Error() string {
	return "breaches: cannot close yet, missing " + strings.Join(e.Fields, ", ")
}

// Teammate is a member of the team as a breach shows them. DisplayName is
// empty for someone no longer on the team.
type Teammate struct {
	ID          uuid.UUID
	DisplayName string
}

// Export is the export that leaked, as the exports module tells it.
type Export struct {
	ID          uuid.UUID
	PeopleCount *int32
	ListID      *uuid.UUID
	CreatedAt   time.Time
	CreatedBy   *Teammate
}

// Breach is a breach record.
type Breach struct {
	ID                     uuid.UUID
	Number                 int32
	Title                  string
	Status                 string
	Circumstances          string
	OccurredFrom           *time.Time
	OccurredTo             *time.Time
	DiscoveredOn           time.Time
	Information            []string
	InformationNotes       string
	PeopleCount            *int32
	PeopleCountExact       bool
	Export                 *Export
	Encrypted              *string
	Recovered              *string
	Malicious              *string
	Sensitivity            *string
	MisuseLikelihood       *string
	RealRisk               *bool
	AssessmentNotes        string
	AssessedBy             *Teammate
	AssessedAt             *time.Time
	StepsTaken             string
	Commissioner           *string
	CommissionerReportedOn *time.Time
	PeopleNotifiedOn       *time.Time
	NotifiedHow            []string
	ContactName            string
	ContactEmail           string
	ReportedBy             *Teammate
	ClosedAt               *time.Time
	ClosedBy               *Teammate
	CreatedAt              time.Time
	UpdatedAt              time.Time
}

// Event is a step in a breach's history.
type Event struct {
	ID        uuid.UUID
	Action    string
	Parts     []string
	Actor     *Teammate
	CreatedAt time.Time
}

// Report is a possible breach as someone on the team reports it.
type Report struct {
	Title         string
	Circumstances string
	OccurredFrom  *time.Time
	OccurredTo    *time.Time
	DiscoveredOn  *time.Time
}

// Patch is a change to a breach: nil fields stay, and Clear names the
// fields to empty, as the API does.
type Patch struct {
	Title                  *string
	Circumstances          *string
	OccurredFrom           *time.Time
	OccurredTo             *time.Time
	DiscoveredOn           *time.Time
	Information            *[]string
	InformationNotes       *string
	PeopleCount            *int32
	PeopleCountExact       *bool
	ExportID               *uuid.UUID
	Encrypted              *string
	Recovered              *string
	Malicious              *string
	Sensitivity            *string
	MisuseLikelihood       *string
	RealRisk               *bool
	AssessmentNotes        *string
	StepsTaken             *string
	Commissioner           *string
	CommissionerReportedOn *time.Time
	PeopleNotifiedOn       *time.Time
	NotifiedHow            *[]string
	ContactName            *string
	ContactEmail           *string
	Clear                  []string
}

// Clearable are the fields Patch.Clear may name.
var Clearable = []string{
	"occurred_from", "occurred_to", "people_count", "export_id", "encrypted", "recovered", "malicious",
	"sensitivity", "misuse_likelihood", "real_risk", "commissioner", "commissioner_reported_on", "people_notified_on",
}

// partOf is the part of the record each field belongs to, as the history
// names it.
var partOf = map[string]string{
	"title": "details", "circumstances": "details", "occurred_from": "details", "occurred_to": "details",
	"discovered_on": "details",
	"information":   "affected", "information_notes": "affected", "people_count": "affected",
	"people_count_exact": "affected", "export_id": "affected",
	"encrypted": "assessment", "recovered": "assessment", "malicious": "assessment", "sensitivity": "assessment",
	"misuse_likelihood": "assessment", "real_risk": "assessment", "assessment_notes": "assessment",
	"steps_taken":  "steps",
	"commissioner": "notifying", "commissioner_reported_on": "notifying", "people_notified_on": "notifying",
	"notified_how": "notifying", "contact_name": "notifying", "contact_email": "notifying",
}

// parts lists the parts in the order the record shows them.
var parts = []string{"details", "affected", "assessment", "steps", "notifying"}

// Service implements the breaches module.
type Service struct {
	db       database.Beginner
	inserter jobs.Inserter
	notify   bool
	now      func() time.Time
}

// NewService returns a Service. With notify (the server can send email),
// reporting a breach enqueues the email to the owners.
func NewService(db database.Beginner, inserter jobs.Inserter, notify bool) *Service {
	return NewServiceWithClock(db, inserter, notify, time.Now)
}

// NewServiceWithClock returns a Service whose "today" comes from now, for
// tests.
func NewServiceWithClock(db database.Beginner, inserter jobs.Inserter, notify bool, now func() time.Time) *Service {
	return &Service{db: db, inserter: inserter, notify: notify, now: now}
}

func allowed(m tenants.Membership, p tenants.Permission) error {
	if !m.Role.Can(p) {
		return ErrForbidden
	}
	return nil
}

// Report records a possible breach, numbered next in the workspace, and
// tells the owners. Anyone on the team may report one.
func (s *Service) Report(ctx context.Context, user auth.User, m tenants.Membership, in Report) (Breach, error) {
	if err := allowed(m, tenants.BreachReport); err != nil {
		return Breach{}, err
	}
	title, err := validLine("title", in.Title, MaxTitleRunes, true)
	if err != nil {
		return Breach{}, err
	}
	circumstances, err := validText("circumstances", in.Circumstances, MaxTextRunes)
	if err != nil {
		return Breach{}, err
	}
	if in.DiscoveredOn == nil {
		return Breach{}, &InvalidError{Field: "discovered_on", Required: true, Message: "discovered_on is required."}
	}
	for field, d := range map[string]*time.Time{"discovered_on": in.DiscoveredOn, "occurred_from": in.OccurredFrom, "occurred_to": in.OccurredTo} {
		if err := validDay(field, d); err != nil {
			return Breach{}, err
		}
	}
	if err := validPeriod(in.OccurredFrom, in.OccurredTo); err != nil {
		return Breach{}, err
	}
	var out Breach
	err = database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := breachesdb.New(tx)
		if err := q.LockNumbers(ctx); err != nil {
			return err
		}
		number, err := q.NextNumber(ctx)
		if err != nil {
			return err
		}
		row, err := q.CreateBreach(ctx, breachesdb.CreateBreachParams{
			Number: number, Title: title, Circumstances: circumstances, OccurredFrom: in.OccurredFrom,
			OccurredTo: in.OccurredTo, DiscoveredOn: *in.DiscoveredOn, ReportedBy: uuid.NullUUID{UUID: user.ID, Valid: true},
		})
		if err != nil {
			return err
		}
		if err := s.record(ctx, tx, m, user, row.ID, "reported", nil); err != nil {
			return err
		}
		if s.notify {
			if _, err := s.inserter.InsertTx(ctx, tx, messaging.BreachNoticeArgs{TenantID: m.Tenant.ID, BreachID: row.ID}, nil); err != nil {
				return err
			}
		}
		out, err = loadOne(ctx, tx, row)
		return err
	})
	if err != nil {
		return Breach{}, wrap("reporting a breach", err)
	}
	return out, nil
}

// List returns one page of breaches, open ones first, and the cursor for
// the next page, "" on the last. status may be "", "open" or "closed".
func (s *Service) List(ctx context.Context, user auth.User, m tenants.Membership, status, cursor string, limit int) ([]Breach, string, error) {
	if err := allowed(m, tenants.BreachManage); err != nil {
		return nil, "", err
	}
	if limit == 0 {
		limit = DefaultPageSize
	}
	after, err := decodeCursor(cursor)
	if err != nil {
		return nil, "", err
	}
	var (
		out  []Breach
		next string
	)
	err = database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := breachesdb.New(tx)
		if after != uuid.Nil {
			ok, err := q.BreachExists(ctx, after)
			if err != nil {
				return err
			}
			if !ok {
				return ErrInvalidCursor
			}
		}
		var st *string
		if status != "" {
			st = &status
		}
		rows, err := q.ListBreaches(ctx, breachesdb.ListBreachesParams{
			Status: st, After: after, PageSize: int32(limit) + 1, //nolint:gosec // at most MaxPageSize+1
		})
		if err != nil {
			return err
		}
		if len(rows) > limit {
			rows = rows[:limit]
			next = encodeCursor(rows[limit-1].ID)
		}
		out, err = load(ctx, tx, rows)
		return err
	})
	if err != nil {
		return nil, "", wrap("listing breaches", err)
	}
	return out, next, nil
}

// Get returns a breach.
func (s *Service) Get(ctx context.Context, user auth.User, m tenants.Membership, id uuid.UUID) (Breach, error) {
	if err := allowed(m, tenants.BreachManage); err != nil {
		return Breach{}, err
	}
	var out Breach
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		row, err := breachesdb.New(tx).GetBreach(ctx, id)
		if err != nil {
			return notFoundIfNoRows(err)
		}
		out, err = loadOne(ctx, tx, row)
		return err
	})
	if err != nil {
		return Breach{}, wrap("reading a breach", err)
	}
	return out, nil
}

// Update records a step of an open breach. The decision on real risk, the
// day the commissioner was told and the day the people were told each go
// in the audit log and the history; other changes go in the history by
// part.
func (s *Service) Update(ctx context.Context, user auth.User, m tenants.Membership, id uuid.UUID, p Patch) (Breach, error) {
	if err := allowed(m, tenants.BreachManage); err != nil {
		return Breach{}, err
	}
	clears := map[string]bool{}
	for _, f := range p.Clear {
		if !slices.Contains(Clearable, f) {
			return Breach{}, invalid("clear", "clear names a field that cannot be cleared.")
		}
		clears[f] = true
	}
	var out Breach
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := breachesdb.New(tx)
		row, err := q.GetBreachForUpdate(ctx, id)
		if err != nil {
			return notFoundIfNoRows(err)
		}
		if row.Status == "closed" {
			return ErrClosed
		}
		params, changed, err := s.apply(ctx, tx, user, row, p, clears)
		if err != nil {
			return err
		}
		if len(changed) == 0 {
			out, err = loadOne(ctx, tx, row)
			return err
		}
		updated, err := q.UpdateBreach(ctx, params)
		if err != nil {
			return notFoundIfNoRows(err)
		}
		if err := s.recordChanges(ctx, tx, m, user, updated, changed); err != nil {
			return err
		}
		out, err = loadOne(ctx, tx, updated)
		return err
	})
	if err != nil {
		return Breach{}, wrap("changing a breach", err)
	}
	return out, nil
}

// apply works out the breach after the patch, and which fields changed.
func (s *Service) apply(ctx context.Context, tx pgx.Tx, user auth.User, row breachesdb.Breach, p Patch, clears map[string]bool) (breachesdb.UpdateBreachParams, map[string]bool, error) {
	v := breachesdb.UpdateBreachParams{
		ID: row.ID, Title: row.Title, Circumstances: row.Circumstances, OccurredFrom: row.OccurredFrom,
		OccurredTo: row.OccurredTo, DiscoveredOn: row.DiscoveredOn, Information: row.Information,
		InformationNotes: row.InformationNotes, PeopleCount: row.PeopleCount, PeopleCountExact: row.PeopleCountExact,
		ExportID: row.ExportID, Encrypted: row.Encrypted, Recovered: row.Recovered, Malicious: row.Malicious,
		Sensitivity: row.Sensitivity, MisuseLikelihood: row.MisuseLikelihood, RealRisk: row.RealRisk,
		AssessmentNotes: row.AssessmentNotes, AssessedBy: row.AssessedBy, AssessedAt: row.AssessedAt,
		StepsTaken: row.StepsTaken, Commissioner: row.Commissioner, CommissionerReportedOn: row.CommissionerReportedOn,
		PeopleNotifiedOn: row.PeopleNotifiedOn, NotifiedHow: row.NotifiedHow, ContactName: row.ContactName,
		ContactEmail: row.ContactEmail,
	}
	set := map[string]bool{}
	mark := func(field string) error {
		if clears[field] {
			return invalid("clear", "clear cannot name %s, which is also being set.", field)
		}
		set[field] = true
		return nil
	}
	var err error
	// Text.
	texts := []struct {
		field string
		in    *string
		to    *string
		max   int
		line  bool
	}{
		{"title", p.Title, &v.Title, MaxTitleRunes, true},
		{"circumstances", p.Circumstances, &v.Circumstances, MaxTextRunes, false},
		{"information_notes", p.InformationNotes, &v.InformationNotes, MaxNotesRunes, false},
		{"assessment_notes", p.AssessmentNotes, &v.AssessmentNotes, MaxTextRunes, false},
		{"steps_taken", p.StepsTaken, &v.StepsTaken, MaxTextRunes, false},
		{"contact_name", p.ContactName, &v.ContactName, MaxNameRunes, true},
	}
	for _, t := range texts {
		if t.in == nil {
			continue
		}
		_ = mark(t.field)
		if t.line {
			*t.to, err = validLine(t.field, *t.in, t.max, t.field == "title")
		} else {
			*t.to, err = validText(t.field, *t.in, t.max)
		}
		if err != nil {
			return v, nil, err
		}
	}
	if p.ContactEmail != nil {
		_ = mark("contact_email")
		if v.ContactEmail, err = validEmail(*p.ContactEmail); err != nil {
			return v, nil, err
		}
	}
	// Days.
	days := []struct {
		field string
		in    *time.Time
		to    **time.Time
	}{
		{"occurred_from", p.OccurredFrom, &v.OccurredFrom},
		{"occurred_to", p.OccurredTo, &v.OccurredTo},
		{"commissioner_reported_on", p.CommissionerReportedOn, &v.CommissionerReportedOn},
		{"people_notified_on", p.PeopleNotifiedOn, &v.PeopleNotifiedOn},
	}
	for _, d := range days {
		if d.in != nil {
			if err := mark(d.field); err != nil {
				return v, nil, err
			}
			if err := validDay(d.field, d.in); err != nil {
				return v, nil, err
			}
			*d.to = d.in
		}
		if clears[d.field] {
			*d.to = nil
		}
	}
	if p.DiscoveredOn != nil {
		_ = mark("discovered_on")
		if err := validDay("discovered_on", p.DiscoveredOn); err != nil {
			return v, nil, err
		}
		v.DiscoveredOn = *p.DiscoveredOn
	}
	if err := validPeriod(v.OccurredFrom, v.OccurredTo); err != nil {
		return v, nil, err
	}
	// Choices.
	choices := []struct {
		field string
		in    *string
		to    **string
		of    []string
	}{
		{"encrypted", p.Encrypted, &v.Encrypted, Answers},
		{"recovered", p.Recovered, &v.Recovered, Answers},
		{"malicious", p.Malicious, &v.Malicious, Answers},
		{"sensitivity", p.Sensitivity, &v.Sensitivity, Levels},
		{"misuse_likelihood", p.MisuseLikelihood, &v.MisuseLikelihood, Levels},
		{"commissioner", p.Commissioner, &v.Commissioner, Commissioners},
	}
	for _, c := range choices {
		if c.in != nil {
			if err := mark(c.field); err != nil {
				return v, nil, err
			}
			if !slices.Contains(c.of, *c.in) {
				return v, nil, invalid(c.field, "%s must be one of %s.", c.field, strings.Join(c.of, ", "))
			}
			val := *c.in
			*c.to = &val
		}
		if clears[c.field] {
			*c.to = nil
		}
	}
	// Sets.
	if p.Information != nil {
		_ = mark("information")
		if v.Information, err = validSet("information", *p.Information, Informations); err != nil {
			return v, nil, err
		}
	}
	if p.NotifiedHow != nil {
		_ = mark("notified_how")
		if v.NotifiedHow, err = validSet("notified_how", *p.NotifiedHow, NotifiedHows); err != nil {
			return v, nil, err
		}
	}
	// How many people, and the export.
	if p.PeopleCount != nil {
		if err := mark("people_count"); err != nil {
			return v, nil, err
		}
		if *p.PeopleCount < 0 || *p.PeopleCount > MaxPeopleCount {
			return v, nil, invalid("people_count", "people_count must be between 0 and %d.", MaxPeopleCount)
		}
		v.PeopleCount = pgtype.Int4{Int32: *p.PeopleCount, Valid: true}
	}
	if clears["people_count"] {
		v.PeopleCount = pgtype.Int4{}
	}
	if p.PeopleCountExact != nil {
		_ = mark("people_count_exact")
		v.PeopleCountExact = *p.PeopleCountExact
	}
	if p.ExportID != nil {
		if err := mark("export_id"); err != nil {
			return v, nil, err
		}
		facts, ok, err := exports.FindFacts(ctx, tx, *p.ExportID)
		if err != nil {
			return v, nil, err
		}
		if !ok {
			return v, nil, invalid("export_id", "export_id must be one of the workspace's exports.")
		}
		v.ExportID = uuid.NullUUID{UUID: facts.ID, Valid: true}
		// The export says how many people it held, unless the owner said.
		if !v.PeopleCount.Valid && facts.PeopleCount != nil {
			v.PeopleCount = pgtype.Int4{Int32: *facts.PeopleCount, Valid: true}
			v.PeopleCountExact = true
		}
	}
	if clears["export_id"] {
		v.ExportID = uuid.NullUUID{}
	}
	// The decision.
	if p.RealRisk != nil {
		if err := mark("real_risk"); err != nil {
			return v, nil, err
		}
		v.RealRisk = pgtype.Bool{Bool: *p.RealRisk, Valid: true}
	}
	if clears["real_risk"] {
		v.RealRisk = pgtype.Bool{}
	}

	changed := map[string]bool{}
	note := func(field string, same bool) {
		if !same {
			changed[field] = true
		}
	}
	note("title", v.Title == row.Title)
	note("circumstances", v.Circumstances == row.Circumstances)
	note("occurred_from", sameDay(v.OccurredFrom, row.OccurredFrom))
	note("occurred_to", sameDay(v.OccurredTo, row.OccurredTo))
	note("discovered_on", v.DiscoveredOn.Equal(row.DiscoveredOn))
	note("information", slices.Equal(v.Information, row.Information))
	note("information_notes", v.InformationNotes == row.InformationNotes)
	note("people_count", v.PeopleCount == row.PeopleCount)
	note("people_count_exact", v.PeopleCountExact == row.PeopleCountExact)
	note("export_id", v.ExportID == row.ExportID)
	note("encrypted", sameText(v.Encrypted, row.Encrypted))
	note("recovered", sameText(v.Recovered, row.Recovered))
	note("malicious", sameText(v.Malicious, row.Malicious))
	note("sensitivity", sameText(v.Sensitivity, row.Sensitivity))
	note("misuse_likelihood", sameText(v.MisuseLikelihood, row.MisuseLikelihood))
	note("real_risk", v.RealRisk == row.RealRisk)
	note("assessment_notes", v.AssessmentNotes == row.AssessmentNotes)
	note("steps_taken", v.StepsTaken == row.StepsTaken)
	note("commissioner", sameText(v.Commissioner, row.Commissioner))
	note("commissioner_reported_on", sameDay(v.CommissionerReportedOn, row.CommissionerReportedOn))
	note("people_notified_on", sameDay(v.PeopleNotifiedOn, row.PeopleNotifiedOn))
	note("notified_how", slices.Equal(v.NotifiedHow, row.NotifiedHow))
	note("contact_name", v.ContactName == row.ContactName)
	note("contact_email", v.ContactEmail == row.ContactEmail)

	// Deciding, or changing the decision, records who and when.
	if changed["real_risk"] {
		if v.RealRisk.Valid {
			now := s.now()
			v.AssessedBy, v.AssessedAt = uuid.NullUUID{UUID: user.ID, Valid: true}, &now
		} else {
			v.AssessedBy, v.AssessedAt = uuid.NullUUID{}, nil
		}
	}
	return v, changed, nil
}

// recordChanges writes the history and the audit log for a change. The
// three steps the law cares about are events of their own; the rest are
// named by part.
func (s *Service) recordChanges(ctx context.Context, tx pgx.Tx, m tenants.Membership, user auth.User, b breachesdb.Breach, changed map[string]bool) error {
	rest := map[string]bool{}
	for f := range changed {
		rest[f] = true
	}
	if changed["real_risk"] && b.RealRisk.Valid {
		delete(rest, "real_risk")
		if err := s.record(ctx, tx, m, user, b.ID, "assessed", map[string]any{"real_risk": b.RealRisk.Bool}); err != nil {
			return err
		}
	}
	if changed["commissioner_reported_on"] && b.CommissionerReportedOn != nil {
		delete(rest, "commissioner_reported_on")
		if err := s.record(ctx, tx, m, user, b.ID, "commissioner_reported", nil); err != nil {
			return err
		}
	}
	if changed["people_notified_on"] && b.PeopleNotifiedOn != nil {
		delete(rest, "people_notified_on")
		if err := s.record(ctx, tx, m, user, b.ID, "people_notified", nil); err != nil {
			return err
		}
	}
	if len(rest) == 0 {
		return nil
	}
	var touched []string
	for _, part := range parts {
		for f := range rest {
			if partOf[f] == part {
				touched = append(touched, part)
				break
			}
		}
	}
	return breachesdb.New(tx).AddEvent(ctx, breachesdb.AddEventParams{
		BreachID: b.ID, ActorID: uuid.NullUUID{UUID: user.ID, Valid: true}, Action: "changed", Parts: touched,
	})
}

// record adds a step to the breach's history and, for every step but a
// change, to the audit log as "breach.<action>".
func (s *Service) record(ctx context.Context, tx pgx.Tx, m tenants.Membership, user auth.User, id uuid.UUID, action string, metadata map[string]any) error {
	if err := breachesdb.New(tx).AddEvent(ctx, breachesdb.AddEventParams{
		BreachID: id, ActorID: uuid.NullUUID{UUID: user.ID, Valid: true}, Action: action, Parts: []string{},
	}); err != nil {
		return err
	}
	return audit.Record(ctx, tx, audit.Event{
		TenantID: m.Tenant.ID, ActorUserID: user.ID, Action: "breach." + action, EntityType: "breach", EntityID: id,
		Metadata: metadata,
	})
}

// Missing lists what a breach still needs before it can close: a decision
// on real risk and, with a real risk, which commissioner, the day they
// were told (unless none) and the day the people were told.
func Missing(b Breach) []string {
	var out []string
	if b.RealRisk == nil {
		return []string{"real_risk"}
	}
	if *b.RealRisk {
		if b.Commissioner == nil {
			out = append(out, "commissioner")
		} else if *b.Commissioner != "none" && b.CommissionerReportedOn == nil {
			out = append(out, "commissioner_reported_on")
		}
		if b.PeopleNotifiedOn == nil {
			out = append(out, "people_notified_on")
		}
	}
	return out
}

// Close closes a breach once it has what it needs.
func (s *Service) Close(ctx context.Context, user auth.User, m tenants.Membership, id uuid.UUID) (Breach, error) {
	return s.setStatus(ctx, user, m, id, true)
}

// Reopen opens a closed breach again, to record more about it.
func (s *Service) Reopen(ctx context.Context, user auth.User, m tenants.Membership, id uuid.UUID) (Breach, error) {
	return s.setStatus(ctx, user, m, id, false)
}

func (s *Service) setStatus(ctx context.Context, user auth.User, m tenants.Membership, id uuid.UUID, closing bool) (Breach, error) {
	if err := allowed(m, tenants.BreachManage); err != nil {
		return Breach{}, err
	}
	var out Breach
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := breachesdb.New(tx)
		row, err := q.GetBreachForUpdate(ctx, id)
		if err != nil {
			return notFoundIfNoRows(err)
		}
		params := breachesdb.SetStatusParams{ID: id, Status: "open"}
		action := "reopened"
		if closing {
			if row.Status == "closed" {
				return ErrClosed
			}
			b, err := loadOne(ctx, tx, row)
			if err != nil {
				return err
			}
			if missing := Missing(b); len(missing) > 0 {
				return &IncompleteError{Fields: missing}
			}
			now := s.now()
			params = breachesdb.SetStatusParams{ID: id, Status: "closed", ClosedAt: &now, ClosedBy: uuid.NullUUID{UUID: user.ID, Valid: true}}
			action = "closed"
		} else if row.Status != "closed" {
			return ErrNotClosed
		}
		row, err = q.SetStatus(ctx, params)
		if err != nil {
			return err
		}
		if err := s.record(ctx, tx, m, user, id, action, nil); err != nil {
			return err
		}
		out, err = loadOne(ctx, tx, row)
		return err
	})
	if err != nil {
		return Breach{}, wrap("closing or reopening a breach", err)
	}
	return out, nil
}

// Events returns a breach's history, oldest first.
func (s *Service) Events(ctx context.Context, user auth.User, m tenants.Membership, id uuid.UUID) ([]Event, error) {
	if err := allowed(m, tenants.BreachManage); err != nil {
		return nil, err
	}
	var out []Event
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := breachesdb.New(tx)
		if _, err := q.GetBreach(ctx, id); err != nil {
			return notFoundIfNoRows(err)
		}
		rows, err := q.ListEvents(ctx, id)
		if err != nil {
			return err
		}
		var ids []uuid.UUID
		for _, r := range rows {
			if r.ActorID.Valid {
				ids = append(ids, r.ActorID.UUID)
			}
		}
		team, err := auth.People(ctx, tx, ids)
		if err != nil {
			return err
		}
		out = make([]Event, len(rows))
		for i, r := range rows {
			out[i] = Event{ID: r.ID, Action: r.Action, Parts: r.Parts, Actor: mate(team, r.ActorID), CreatedAt: r.CreatedAt}
		}
		return nil
	})
	if err != nil {
		return nil, wrap("reading a breach's history", err)
	}
	return out, nil
}

func validLine(field, s string, maxRunes int, required bool) (string, error) {
	s = strings.TrimSpace(s)
	if s == "" && required {
		return "", &InvalidError{Field: field, Required: true, Message: field + " is required."}
	}
	if utf8.RuneCountInString(s) > maxRunes || !utf8.ValidString(s) || strings.ContainsFunc(s, unicode.IsControl) {
		return "", invalid(field, "%s must be one line of at most %d characters.", field, maxRunes)
	}
	return s, nil
}

func validText(field, s string, maxRunes int) (string, error) {
	s = strings.TrimSpace(s)
	bad := func(r rune) bool { return unicode.IsControl(r) && r != '\n' && r != '\r' && r != '\t' }
	if utf8.RuneCountInString(s) > maxRunes || !utf8.ValidString(s) || strings.ContainsFunc(s, bad) {
		return "", invalid(field, "%s must be text of at most %d characters.", field, maxRunes)
	}
	return s, nil
}

func validEmail(s string) (string, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", nil
	}
	a, err := mail.ParseAddress(s)
	if err != nil || a.Address != s || utf8.RuneCountInString(s) > MaxEmailRunes {
		return "", invalid("contact_email", "contact_email must be an email address.")
	}
	return s, nil
}

func validDay(field string, d *time.Time) error {
	if d == nil {
		return nil
	}
	if d.Year() < 2000 || d.Year() > 2999 {
		return invalid(field, "%s must be a day between 2000 and 2999.", field)
	}
	return nil
}

func validPeriod(from, to *time.Time) error {
	if from != nil && to != nil && to.Before(*from) {
		return invalid("occurred_to", "occurred_to must not be before occurred_from.")
	}
	return nil
}

// validSet checks each value is one of allowed and returns them once each,
// in allowed's order.
func validSet(field string, in, allowed []string) ([]string, error) {
	out := []string{}
	for _, a := range allowed {
		if slices.Contains(in, a) {
			out = append(out, a)
		}
	}
	for _, v := range in {
		if !slices.Contains(allowed, v) {
			return nil, invalid(field, "%s may hold only %s.", field, strings.Join(allowed, ", "))
		}
	}
	return out, nil
}

func sameDay(a, b *time.Time) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return a.Equal(*b)
}

func sameText(a, b *string) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

func mate(team map[uuid.UUID]auth.Person, id uuid.NullUUID) *Teammate {
	if !id.Valid {
		return nil
	}
	return &Teammate{ID: id.UUID, DisplayName: team[id.UUID].DisplayName}
}

func loadOne(ctx context.Context, tx pgx.Tx, row breachesdb.Breach) (Breach, error) {
	out, err := load(ctx, tx, []breachesdb.Breach{row})
	if err != nil {
		return Breach{}, err
	}
	return out[0], nil
}

// load fills in the teammates and exports of breaches.
func load(ctx context.Context, tx pgx.Tx, rows []breachesdb.Breach) ([]Breach, error) {
	facts := map[uuid.UUID]exports.Facts{}
	var users []uuid.UUID
	for _, r := range rows {
		for _, u := range []uuid.NullUUID{r.AssessedBy, r.ReportedBy, r.ClosedBy} {
			if u.Valid {
				users = append(users, u.UUID)
			}
		}
		if r.ExportID.Valid {
			f, ok, err := exports.FindFacts(ctx, tx, r.ExportID.UUID)
			if err != nil {
				return nil, err
			}
			if ok {
				facts[f.ID] = f
				users = append(users, f.CreatedBy)
			}
		}
	}
	team, err := auth.People(ctx, tx, users)
	if err != nil {
		return nil, err
	}
	out := make([]Breach, len(rows))
	for i, r := range rows {
		b := Breach{
			ID: r.ID, Number: r.Number, Title: r.Title, Status: r.Status, Circumstances: r.Circumstances,
			OccurredFrom: r.OccurredFrom, OccurredTo: r.OccurredTo, DiscoveredOn: r.DiscoveredOn,
			Information: r.Information, InformationNotes: r.InformationNotes, PeopleCountExact: r.PeopleCountExact,
			Encrypted: r.Encrypted, Recovered: r.Recovered, Malicious: r.Malicious, Sensitivity: r.Sensitivity,
			MisuseLikelihood: r.MisuseLikelihood, AssessmentNotes: r.AssessmentNotes, AssessedBy: mate(team, r.AssessedBy),
			AssessedAt: r.AssessedAt, StepsTaken: r.StepsTaken, Commissioner: r.Commissioner,
			CommissionerReportedOn: r.CommissionerReportedOn, PeopleNotifiedOn: r.PeopleNotifiedOn,
			NotifiedHow: r.NotifiedHow, ContactName: r.ContactName, ContactEmail: r.ContactEmail,
			ReportedBy: mate(team, r.ReportedBy), ClosedAt: r.ClosedAt, ClosedBy: mate(team, r.ClosedBy),
			CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
		}
		if r.PeopleCount.Valid {
			n := r.PeopleCount.Int32
			b.PeopleCount = &n
		}
		if r.RealRisk.Valid {
			v := r.RealRisk.Bool
			b.RealRisk = &v
		}
		if r.ExportID.Valid {
			e := &Export{ID: r.ExportID.UUID}
			if f, ok := facts[r.ExportID.UUID]; ok {
				e.PeopleCount, e.ListID, e.CreatedAt = f.PeopleCount, f.ListID, f.CreatedAt
				e.CreatedBy = mate(team, uuid.NullUUID{UUID: f.CreatedBy, Valid: true})
			}
			b.Export = e
		}
		out[i] = b
	}
	return out, nil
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

func notFoundIfNoRows(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	return err
}

func wrap(doing string, err error) error {
	var inv *InvalidError
	var inc *IncompleteError
	if errors.Is(err, ErrNotFound) || errors.Is(err, ErrForbidden) || errors.Is(err, ErrInvalidCursor) ||
		errors.Is(err, ErrClosed) || errors.Is(err, ErrNotClosed) || errors.As(err, &inv) || errors.As(err, &inc) {
		return err
	}
	return fmt.Errorf("breaches: %s: %w", doing, err)
}
