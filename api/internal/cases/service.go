package cases

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/Writ-HQ/writ/api/internal/audit"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/cases/casesdb"
	"github.com/Writ-HQ/writ/api/internal/contacts"
	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/events"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

// CaseInput is a new case. Zero ids and nil dates mean not given.
type CaseInput struct {
	PersonID        uuid.UUID
	Summary         string
	TopicID         uuid.UUID
	AssigneeID      uuid.UUID
	DueOn           *time.Time
	Agency          string
	AgencyContact   string
	AgencyReference string
	// ConsentToAct is ConsentNone when empty. ConsentToActOn is today
	// when the consent is given without a date.
	ConsentToAct   ConsentToAct
	ConsentToActOn *time.Time
}

// CaseChange is a change to a case: nil fields stay as they are, and
// Clear names the optional fields to empty.
type CaseChange struct {
	Summary         *string
	Status          *Status
	TopicID         *uuid.UUID
	AssigneeID      *uuid.UUID
	DueOn           *time.Time
	Agency          *string
	AgencyContact   *string
	AgencyReference *string
	ConsentToAct    *ConsentToAct
	ConsentToActOn  *time.Time
	Clear           []string
}

// Clearable are the fields CaseChange.Clear may name.
var Clearable = []string{"topic_id", "assignee_id", "due_on", "agency", "agency_contact", "agency_reference"}

// Filter narrows a list of cases. The zero Filter lists every case.
type Filter struct {
	Status *Status
	// Closed, if not nil, keeps closed cases (true) or the others.
	Closed     *bool
	AssigneeID uuid.UUID
	Unassigned bool
	PersonID   uuid.UUID
	TopicID    uuid.UUID
	// NeedsAttention keeps cases that are not closed and are overdue or
	// have been quiet for QuietDays.
	NeedsAttention bool
}

// ListCases returns one page of cases, newest first, and the cursor for
// the next page, "" on the last.
func (s *Service) ListCases(ctx context.Context, user auth.User, m tenants.Membership, f Filter, cursor string, limit int) ([]Case, string, error) {
	if err := allowed(m, tenants.CaseRead); err != nil {
		return nil, "", err
	}
	after, err := decodeCursor(cursor)
	if err != nil {
		return nil, "", err
	}
	if f.Status != nil {
		if err := validStatus(*f.Status); err != nil {
			return nil, "", err
		}
	}
	size := pageSize(limit)
	params := casesdb.ListCasesParams{
		Unassigned: f.Unassigned, NeedsAttention: f.NeedsAttention, QuietDays: QuietDays, Today: m.Tenant.Today(s.now()),
		After: after, PageSize: int32(size) + 1, //nolint:gosec // size is at most MaxPageSize
		AssigneeID: nullID(f.AssigneeID), PersonID: nullID(f.PersonID), TopicID: nullID(f.TopicID),
	}
	if f.Status != nil {
		status := string(*f.Status)
		params.Status = &status
	}
	if f.Closed != nil {
		params.Closed = pgtype.Bool{Bool: *f.Closed, Valid: true}
	}

	var (
		page []Case
		next string
	)
	err = database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := casesdb.New(tx)
		rows, err := q.ListCases(ctx, params)
		if err != nil {
			return err
		}
		if len(rows) > size {
			rows = rows[:size]
			next = encodeCursor(rows[size-1].ID)
		}
		page, err = s.load(ctx, tx, rows, m.Tenant.Today(s.now()))
		return err
	})
	if err != nil {
		return nil, "", wrap("listing cases", err)
	}
	return page, next, nil
}

// GetCase returns one case.
func (s *Service) GetCase(ctx context.Context, user auth.User, m tenants.Membership, id uuid.UUID) (Case, error) {
	if err := allowed(m, tenants.CaseRead); err != nil {
		return Case{}, err
	}
	var out Case
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		row, err := casesdb.New(tx).GetCase(ctx, id)
		if err != nil {
			return notFoundIfNoRows(err)
		}
		out, err = s.loadOne(ctx, tx, row, m.Tenant.Today(s.now()))
		return err
	})
	if err != nil {
		return Case{}, wrap("reading a case", err)
	}
	return out, nil
}

// CreateCase opens a case for a person, numbered after the tenant's last.
func (s *Service) CreateCase(ctx context.Context, user auth.User, m tenants.Membership, in CaseInput) (Case, error) {
	if err := allowed(m, tenants.CaseWrite); err != nil {
		return Case{}, err
	}
	if in.PersonID == uuid.Nil {
		return Case{}, required("person_id")
	}
	now := s.now()
	var err error
	if in.Summary, err = cleanText("summary", in.Summary, 1, maxSummaryRunes, false); err != nil {
		return Case{}, err
	}
	if in.Agency, in.AgencyContact, in.AgencyReference, err = validAgency(in.Agency, in.AgencyContact, in.AgencyReference); err != nil {
		return Case{}, err
	}
	if in.ConsentToAct == "" {
		in.ConsentToAct = ConsentNone
	}
	if in.ConsentToActOn, err = validConsentToAct(in.ConsentToAct, in.ConsentToActOn, nil, m.Tenant.Today(now)); err != nil {
		return Case{}, err
	}
	if in.DueOn != nil {
		d := day(*in.DueOn)
		in.DueOn = &d
	}

	var out Case
	err = database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := casesdb.New(tx)
		if err := checkPerson(ctx, tx, in.PersonID); err != nil {
			return err
		}
		if err := checkTopic(ctx, q, in.TopicID); err != nil {
			return err
		}
		if err := checkAssignee(ctx, tx, in.AssigneeID); err != nil {
			return err
		}
		number, err := q.NextCaseNumber(ctx)
		if err != nil {
			return err
		}
		row, err := q.CreateCase(ctx, casesdb.CreateCaseParams{
			Number: number, PersonID: in.PersonID, TopicID: nullID(in.TopicID), Summary: in.Summary,
			AssigneeID: nullID(in.AssigneeID), DueOn: in.DueOn, Agency: optional(in.Agency),
			AgencyContact: optional(in.AgencyContact), AgencyReference: optional(in.AgencyReference),
			ConsentToAct: string(in.ConsentToAct), ConsentToActOn: in.ConsentToActOn, CreatedBy: nullID(user.ID),
		})
		if err != nil {
			return err
		}
		if err := recordEvent(ctx, q, row.ID, user.ID, "created", nil); err != nil {
			return err
		}
		if err := s.publish(ctx, tx, events.CaseOpened, row); err != nil {
			return err
		}
		out, err = s.loadOne(ctx, tx, row, m.Tenant.Today(s.now()))
		return err
	})
	if err != nil {
		return Case{}, wrap("opening a case", err)
	}
	return out, nil
}

// UpdateCase changes a case. Closing it records when; reopening clears
// that. A change that changes nothing writes nothing.
func (s *Service) UpdateCase(ctx context.Context, user auth.User, m tenants.Membership, id uuid.UUID, c CaseChange) (Case, error) {
	if err := allowed(m, tenants.CaseWrite); err != nil {
		return Case{}, err
	}
	if err := validChange(&c); err != nil {
		return Case{}, err
	}
	now := s.now()

	var out Case
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := casesdb.New(tx)
		current, err := q.GetCaseForUpdate(ctx, id)
		if err != nil {
			return notFoundIfNoRows(err)
		}
		next, err := apply(current, c, now, m.Tenant.Today(now))
		if err != nil {
			return err
		}
		if next.TopicID != current.TopicID && next.TopicID.Valid {
			if err := checkTopic(ctx, q, next.TopicID.UUID); err != nil {
				return err
			}
		}
		if next.AssigneeID != current.AssigneeID && next.AssigneeID.Valid {
			if err := checkAssignee(ctx, tx, next.AssigneeID.UUID); err != nil {
				return err
			}
		}
		changes := diff(current, next)
		if len(changes) == 0 {
			out, err = s.loadOne(ctx, tx, current, m.Tenant.Today(s.now()))
			return err
		}
		row, err := q.UpdateCase(ctx, casesdb.UpdateCaseParams{
			ID: id, TopicID: next.TopicID, Summary: next.Summary, Status: next.Status, AssigneeID: next.AssigneeID,
			DueOn: next.DueOn, Agency: next.Agency, AgencyContact: next.AgencyContact, AgencyReference: next.AgencyReference,
			ConsentToAct: next.ConsentToAct, ConsentToActOn: next.ConsentToActOn, ClosedAt: next.ClosedAt,
		})
		if err != nil {
			return err
		}
		if err := recordEvent(ctx, q, id, user.ID, "changed", changes); err != nil {
			return err
		}
		if err := s.changed(ctx, tx, m.Tenant.ID, id); err != nil {
			return err
		}
		ev := events.CaseUpdated
		if row.Status == "closed" && current.Status != "closed" {
			ev = events.CaseClosed
		}
		if err := s.publish(ctx, tx, ev, row); err != nil {
			return err
		}
		out, err = s.loadOne(ctx, tx, row, m.Tenant.Today(s.now()))
		return err
	})
	if err != nil {
		return Case{}, wrap("changing a case", err)
	}
	return out, nil
}

// DeleteCase deletes a case: it disappears from lists, but nothing is
// erased and RestoreCase brings it back. Recorded in the audit log.
func (s *Service) DeleteCase(ctx context.Context, user auth.User, m tenants.Membership, id uuid.UUID) error {
	if err := allowed(m, tenants.CaseDelete); err != nil {
		return err
	}
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := casesdb.New(tx)
		n, err := q.DeleteCase(ctx, id)
		if err != nil {
			return err
		}
		if n != 1 {
			return ErrNotFound
		}
		if err := recordEvent(ctx, q, id, user.ID, "deleted", nil); err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.Event{
			TenantID: m.Tenant.ID, ActorUserID: user.ID, Action: "case.deleted", EntityType: "case", EntityID: id,
		})
	})
	return wrap("deleting a case", err)
}

// RestoreCase undoes DeleteCase. Recorded in the audit log.
func (s *Service) RestoreCase(ctx context.Context, user auth.User, m tenants.Membership, id uuid.UUID) (Case, error) {
	if err := allowed(m, tenants.CaseDelete); err != nil {
		return Case{}, err
	}
	var out Case
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := casesdb.New(tx)
		if _, err := q.GetDeletedCaseForUpdate(ctx, id); err != nil {
			return notFoundIfNoRows(err)
		}
		row, err := q.RestoreCase(ctx, id)
		if err != nil {
			return err
		}
		if err := recordEvent(ctx, q, id, user.ID, "restored", nil); err != nil {
			return err
		}
		if err := audit.Record(ctx, tx, audit.Event{
			TenantID: m.Tenant.ID, ActorUserID: user.ID, Action: "case.restored", EntityType: "case", EntityID: id,
		}); err != nil {
			return err
		}
		out, err = s.loadOne(ctx, tx, row, m.Tenant.Today(s.now()))
		return err
	})
	if err != nil {
		return Case{}, wrap("restoring a case", err)
	}
	return out, nil
}

// AddNote adds a note to a case, which counts as activity on it.
func (s *Service) AddNote(ctx context.Context, user auth.User, m tenants.Membership, caseID uuid.UUID, body string) (Note, error) {
	var out Note
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		var err error
		out, err = s.AddNoteTx(ctx, tx, user, m, caseID, body)
		return err
	})
	if err != nil {
		return Note{}, wrap("adding a note", err)
	}
	return out, nil
}

// AddNoteTx is AddNote inside the caller's tenant transaction.
func (s *Service) AddNoteTx(ctx context.Context, tx pgx.Tx, user auth.User, m tenants.Membership, caseID uuid.UUID, body string) (Note, error) {
	if err := allowed(m, tenants.CaseWrite); err != nil {
		return Note{}, err
	}
	body, err := cleanText("body", body, 1, maxNoteRunes, true)
	if err != nil {
		return Note{}, err
	}
	q := casesdb.New(tx)
	if _, err := q.GetCaseForUpdate(ctx, caseID); err != nil {
		return Note{}, notFoundIfNoRows(err)
	}
	row, err := q.AddCaseNote(ctx, casesdb.AddCaseNoteParams{CaseID: caseID, AuthorID: nullID(user.ID), Body: body})
	if err != nil {
		return Note{}, err
	}
	if err := q.TouchCase(ctx, caseID); err != nil {
		return Note{}, err
	}
	if err := recordEvent(ctx, q, caseID, user.ID, "note_added", map[string]Change{"note_id": {To: row.ID}}); err != nil {
		return Note{}, err
	}
	if err := s.changed(ctx, tx, m.Tenant.ID, caseID); err != nil {
		return Note{}, err
	}
	notes, err := toNotes(ctx, tx, []casesdb.CaseNote{row})
	if err != nil {
		return Note{}, err
	}
	return notes[0], nil
}

// ListNotes returns one page of a case's notes, oldest first.
func (s *Service) ListNotes(ctx context.Context, user auth.User, m tenants.Membership, caseID uuid.UUID, cursor string, limit int) ([]Note, string, error) {
	if err := allowed(m, tenants.CaseRead); err != nil {
		return nil, "", err
	}
	after, err := decodeCursor(cursor)
	if err != nil {
		return nil, "", err
	}
	size := pageSize(limit)
	var (
		out  []Note
		next string
	)
	err = database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := casesdb.New(tx)
		if _, err := q.GetCase(ctx, caseID); err != nil {
			return notFoundIfNoRows(err)
		}
		rows, err := q.ListCaseNotes(ctx, casesdb.ListCaseNotesParams{
			CaseID: caseID, After: after, PageSize: int32(size) + 1, //nolint:gosec // size is at most MaxPageSize
		})
		if err != nil {
			return err
		}
		if len(rows) > size {
			rows = rows[:size]
			next = encodeCursor(rows[size-1].ID)
		}
		out, err = toNotes(ctx, tx, rows)
		return err
	})
	if err != nil {
		return nil, "", wrap("listing notes", err)
	}
	return out, next, nil
}

// History returns one page of a case's history, newest first.
func (s *Service) History(ctx context.Context, user auth.User, m tenants.Membership, caseID uuid.UUID, cursor string, limit int) ([]Event, string, error) {
	if err := allowed(m, tenants.CaseRead); err != nil {
		return nil, "", err
	}
	after, err := decodeCursor(cursor)
	if err != nil {
		return nil, "", err
	}
	size := pageSize(limit)
	var (
		out  []Event
		next string
	)
	err = database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := casesdb.New(tx)
		if _, err := q.GetCase(ctx, caseID); err != nil {
			return notFoundIfNoRows(err)
		}
		rows, err := q.ListCaseEvents(ctx, casesdb.ListCaseEventsParams{
			CaseID: caseID, After: after, PageSize: int32(size) + 1, //nolint:gosec // size is at most MaxPageSize
		})
		if err != nil {
			return err
		}
		if len(rows) > size {
			rows = rows[:size]
			next = encodeCursor(rows[size-1].ID)
		}
		out, err = toEvents(ctx, tx, rows)
		return err
	})
	if err != nil {
		return nil, "", wrap("reading a case's history", err)
	}
	return out, next, nil
}

// Attention counts the cases that need attention: overdue, quiet for
// QuietDays, and, when assignee is zero, open with nobody assigned. With
// an assignee, only their cases count.
func (s *Service) Attention(ctx context.Context, user auth.User, m tenants.Membership, assignee uuid.UUID) (overdue, quiet, unassigned int64, err error) {
	if err := allowed(m, tenants.CaseRead); err != nil {
		return 0, 0, 0, err
	}
	err = database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		row, err := casesdb.New(tx).CountCasesNeedingAttention(ctx, casesdb.CountCasesNeedingAttentionParams{
			QuietDays: QuietDays, AssigneeID: nullID(assignee), Today: m.Tenant.Today(s.now()),
		})
		overdue, quiet, unassigned = row.Overdue, row.Quiet, row.Unassigned
		return err
	})
	if err != nil {
		return 0, 0, 0, wrap("counting cases", err)
	}
	if assignee != uuid.Nil {
		unassigned = 0
	}
	return overdue, quiet, unassigned, nil
}

func validStatus(s Status) error {
	switch s {
	case StatusOpen, StatusWaiting, StatusClosed:
		return nil
	default:
		return invalid("status", "status must be open, waiting or closed.")
	}
}

func validAgency(agency, contact, reference string) (string, string, string, error) {
	var err error
	if agency, err = cleanText("agency", agency, 0, maxAgencyRunes, false); err != nil {
		return "", "", "", err
	}
	if contact, err = cleanText("agency_contact", contact, 0, maxContactRunes, false); err != nil {
		return "", "", "", err
	}
	if reference, err = cleanText("agency_reference", reference, 0, maxReferenceRunes, false); err != nil {
		return "", "", "", err
	}
	return agency, contact, reference, nil
}

// validConsentToAct checks a consent to act and returns the day it was
// given: none for ConsentNone, else on, else current (the day already
// recorded), else today (the date on the tenant's clock). It may not be
// after today.
func validConsentToAct(kind ConsentToAct, on, current *time.Time, today time.Time) (*time.Time, error) {
	switch kind {
	case ConsentNone:
		if on != nil {
			return nil, invalid("consent_to_act_on", "consent_to_act_on is only for verbal or written consent.")
		}
		return nil, nil
	case ConsentVerbal, ConsentWritten:
	default:
		return nil, invalid("consent_to_act", "consent_to_act must be none, verbal or written.")
	}
	var d time.Time
	switch {
	case on != nil:
		d = day(*on)
	case current != nil:
		d = day(*current)
	default:
		d = day(today)
	}
	if d.After(day(today)) {
		return nil, invalid("consent_to_act_on", "consent_to_act_on cannot be in the future.")
	}
	return &d, nil
}

// validChange checks what can be checked without the case: text, status,
// and the clear list.
func validChange(c *CaseChange) error {
	if c.Summary == nil && c.Status == nil && c.TopicID == nil && c.AssigneeID == nil && c.DueOn == nil &&
		c.Agency == nil && c.AgencyContact == nil && c.AgencyReference == nil && c.ConsentToAct == nil &&
		c.ConsentToActOn == nil && len(c.Clear) == 0 {
		return &InvalidError{Field: "summary", Required: true, Message: "Send at least one change."}
	}
	if c.Summary != nil {
		s, err := cleanText("summary", *c.Summary, 1, maxSummaryRunes, false)
		if err != nil {
			return err
		}
		c.Summary = &s
	}
	if c.Status != nil {
		if err := validStatus(*c.Status); err != nil {
			return err
		}
	}
	for _, p := range []struct {
		field string
		value **string
		max   int
	}{{"agency", &c.Agency, maxAgencyRunes}, {"agency_contact", &c.AgencyContact, maxContactRunes}, {"agency_reference", &c.AgencyReference, maxReferenceRunes}} {
		if *p.value == nil {
			continue
		}
		s, err := cleanText(p.field, **p.value, 0, p.max, false)
		if err != nil {
			return err
		}
		*p.value = &s
	}
	given := map[string]bool{
		"topic_id": c.TopicID != nil, "assignee_id": c.AssigneeID != nil, "due_on": c.DueOn != nil,
		"agency": c.Agency != nil, "agency_contact": c.AgencyContact != nil, "agency_reference": c.AgencyReference != nil,
	}
	seen := map[string]bool{}
	for i, field := range c.Clear {
		name := fmt.Sprintf("clear[%d]", i)
		if !slices.Contains(Clearable, field) {
			return invalid(name, "%s must be one of topic_id, assignee_id, due_on, agency, agency_contact or agency_reference.", name)
		}
		if given[field] || seen[field] {
			return invalid(name, "%s names a field that is also set, or named twice.", name)
		}
		seen[field] = true
	}
	return nil
}

// apply returns the case as it is after the change, without writing it.
// today is the date on the tenant's clock, for the day consent was given.
func apply(current casesdb.Case, c CaseChange, now, today time.Time) (casesdb.Case, error) {
	next := current
	if c.Summary != nil {
		next.Summary = *c.Summary
	}
	if c.Status != nil {
		next.Status = string(*c.Status)
	}
	switch {
	case next.Status == string(StatusClosed) && current.Status != string(StatusClosed):
		closed := now
		next.ClosedAt = &closed
	case next.Status != string(StatusClosed):
		next.ClosedAt = nil
	}
	if c.TopicID != nil {
		next.TopicID = nullID(*c.TopicID)
	}
	if c.AssigneeID != nil {
		next.AssigneeID = nullID(*c.AssigneeID)
	}
	if c.DueOn != nil {
		d := day(*c.DueOn)
		next.DueOn = &d
	}
	if c.Agency != nil {
		next.Agency = optional(*c.Agency)
	}
	if c.AgencyContact != nil {
		next.AgencyContact = optional(*c.AgencyContact)
	}
	if c.AgencyReference != nil {
		next.AgencyReference = optional(*c.AgencyReference)
	}
	for _, field := range c.Clear {
		switch field {
		case "topic_id":
			next.TopicID = uuid.NullUUID{}
		case "assignee_id":
			next.AssigneeID = uuid.NullUUID{}
		case "due_on":
			next.DueOn = nil
		case "agency":
			next.Agency = nil
		case "agency_contact":
			next.AgencyContact = nil
		case "agency_reference":
			next.AgencyReference = nil
		}
	}
	if c.ConsentToAct != nil || c.ConsentToActOn != nil {
		kind := ConsentToAct(current.ConsentToAct)
		if c.ConsentToAct != nil {
			kind = *c.ConsentToAct
		}
		var keep *time.Time
		if kind == ConsentToAct(current.ConsentToAct) {
			keep = current.ConsentToActOn
		}
		on, err := validConsentToAct(kind, c.ConsentToActOn, keep, today)
		if err != nil {
			return casesdb.Case{}, err
		}
		next.ConsentToAct, next.ConsentToActOn = string(kind), on
	}
	return next, nil
}

// diff returns each field that differs between two versions of a case,
// with its value before and after, as the history records it.
func diff(a, b casesdb.Case) map[string]Change {
	out := map[string]Change{}
	add := func(field string, from, to any) {
		if !equalJSON(from, to) {
			out[field] = Change{From: from, To: to}
		}
	}
	add("summary", a.Summary, b.Summary)
	add("status", a.Status, b.Status)
	add("topic_id", idValue(a.TopicID), idValue(b.TopicID))
	add("assignee_id", idValue(a.AssigneeID), idValue(b.AssigneeID))
	add("due_on", dateValue(a.DueOn), dateValue(b.DueOn))
	add("agency", strValue(a.Agency), strValue(b.Agency))
	add("agency_contact", strValue(a.AgencyContact), strValue(b.AgencyContact))
	add("agency_reference", strValue(a.AgencyReference), strValue(b.AgencyReference))
	add("consent_to_act", a.ConsentToAct, b.ConsentToAct)
	add("consent_to_act_on", dateValue(a.ConsentToActOn), dateValue(b.ConsentToActOn))
	return out
}

func equalJSON(a, b any) bool {
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return string(x) == string(y)
}

func idValue(id uuid.NullUUID) any {
	if !id.Valid {
		return nil
	}
	return id.UUID.String()
}

func dateValue(t *time.Time) any {
	if t == nil {
		return nil
	}
	return t.UTC().Format(time.DateOnly)
}

func strValue(s *string) any {
	if s == nil {
		return nil
	}
	return *s
}

func recordEvent(ctx context.Context, q *casesdb.Queries, caseID, actor uuid.UUID, action string, changes map[string]Change) error {
	if changes == nil {
		changes = map[string]Change{}
	}
	encoded, err := json.Marshal(changes)
	if err != nil {
		return err
	}
	return q.RecordCaseEvent(ctx, casesdb.RecordCaseEventParams{
		CaseID: caseID, ActorID: nullID(actor), Action: action, Changes: encoded,
	})
}

func checkPerson(ctx context.Context, tx pgx.Tx, id uuid.UUID) error {
	people, err := contacts.Names(ctx, tx, []uuid.UUID{id})
	if err != nil {
		return err
	}
	if _, ok := people[id]; !ok {
		return invalid("person_id", "person_id is not a person of this tenant.")
	}
	return nil
}

func checkTopic(ctx context.Context, q *casesdb.Queries, id uuid.UUID) error {
	if id == uuid.Nil {
		return nil
	}
	if _, err := q.GetLiveTopic(ctx, id); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return invalid("topic_id", "topic_id is not one of this tenant's topics.")
		}
		return err
	}
	return nil
}

// checkAssignee requires an assignee to be an active member of the team
// whose role works on cases.
func checkAssignee(ctx context.Context, tx pgx.Tx, id uuid.UUID) error {
	if id == uuid.Nil {
		return nil
	}
	roles, err := tenants.ActiveRoles(ctx, tx, []uuid.UUID{id})
	if err != nil {
		return err
	}
	if role, ok := roles[id]; !ok || !role.Can(tenants.CaseWrite) {
		return invalid("assignee_id", "assignee_id must be a member of the team who works on cases.")
	}
	return nil
}

func (s *Service) loadOne(ctx context.Context, tx pgx.Tx, row casesdb.Case, today time.Time) (Case, error) {
	out, err := s.load(ctx, tx, []casesdb.Case{row}, today)
	if err != nil {
		return Case{}, err
	}
	return out[0], nil
}

// load fills in the people, topics and teammates of cases, with one query
// for each, whatever the number of cases.
// today is the date on the tenant's clock, for whether a case is overdue.
func (s *Service) load(ctx context.Context, tx pgx.Tx, rows []casesdb.Case, today time.Time) ([]Case, error) {
	if len(rows) == 0 {
		return []Case{}, nil
	}
	var personIDs, topicIDs, userIDs []uuid.UUID
	for _, row := range rows {
		personIDs = append(personIDs, row.PersonID)
		if row.TopicID.Valid {
			topicIDs = append(topicIDs, row.TopicID.UUID)
		}
		if row.AssigneeID.Valid {
			userIDs = append(userIDs, row.AssigneeID.UUID)
		}
		if row.CreatedBy.Valid {
			userIDs = append(userIDs, row.CreatedBy.UUID)
		}
	}
	people, err := contacts.Names(ctx, tx, personIDs)
	if err != nil {
		return nil, err
	}
	team, err := auth.People(ctx, tx, userIDs)
	if err != nil {
		return nil, err
	}
	topics := map[uuid.UUID]casesdb.CaseTopic{}
	if len(topicIDs) > 0 {
		topicRows, err := casesdb.New(tx).ListTopicsByID(ctx, topicIDs)
		if err != nil {
			return nil, err
		}
		for _, t := range topicRows {
			topics[t.ID] = t
		}
	}
	teammate := func(id uuid.NullUUID) *Teammate {
		if !id.Valid {
			return nil
		}
		return &Teammate{ID: id.UUID, DisplayName: team[id.UUID].DisplayName}
	}

	now := s.now()
	out := make([]Case, len(rows))
	for i, row := range rows {
		c := Case{
			ID: row.ID, Number: row.Number, Summary: row.Summary, Status: Status(row.Status),
			Assignee: teammate(row.AssigneeID), DueOn: row.DueOn,
			Agency: deref(row.Agency), AgencyContact: deref(row.AgencyContact), AgencyReference: deref(row.AgencyReference),
			ConsentToAct: ConsentToAct(row.ConsentToAct), ConsentToActOn: row.ConsentToActOn,
			ClosedAt: row.ClosedAt, LastActivityAt: row.LastActivityAt,
			NeedsAttention: needsAttention(Status(row.Status), row.DueOn, row.LastActivityAt, now, today),
			CreatedBy:      teammate(row.CreatedBy), CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt,
		}
		if p, ok := people[row.PersonID]; ok {
			c.Person = CasePerson{ID: p.ID, FirstName: p.FirstName, LastName: p.LastName}
		} else {
			c.Person = CasePerson{ID: row.PersonID, Deleted: true}
		}
		if row.TopicID.Valid {
			t, ok := topics[row.TopicID.UUID]
			if !ok {
				return nil, fmt.Errorf("topic %s of case %s not found", row.TopicID.UUID, row.ID)
			}
			c.Topic = &TopicRef{ID: t.ID, Name: t.Name}
		}
		out[i] = c
	}
	return out, nil
}

func toNotes(ctx context.Context, tx pgx.Tx, rows []casesdb.CaseNote) ([]Note, error) {
	var ids []uuid.UUID
	for _, row := range rows {
		if row.AuthorID.Valid {
			ids = append(ids, row.AuthorID.UUID)
		}
	}
	team, err := auth.People(ctx, tx, ids)
	if err != nil {
		return nil, err
	}
	out := make([]Note, len(rows))
	for i, row := range rows {
		out[i] = Note{ID: row.ID, Body: row.Body, CreatedAt: row.CreatedAt}
		if row.AuthorID.Valid {
			out[i].Author = &Teammate{ID: row.AuthorID.UUID, DisplayName: team[row.AuthorID.UUID].DisplayName}
		}
	}
	return out, nil
}

func toEvents(ctx context.Context, tx pgx.Tx, rows []casesdb.CaseEvent) ([]Event, error) {
	var ids []uuid.UUID
	for _, row := range rows {
		if row.ActorID.Valid {
			ids = append(ids, row.ActorID.UUID)
		}
	}
	team, err := auth.People(ctx, tx, ids)
	if err != nil {
		return nil, err
	}
	out := make([]Event, len(rows))
	for i, row := range rows {
		e := Event{ID: row.ID, Action: row.Action, CreatedAt: row.CreatedAt, Changes: map[string]Change{}}
		if err := json.Unmarshal(row.Changes, &e.Changes); err != nil {
			return nil, fmt.Errorf("decoding a case event: %w", err)
		}
		if row.ActorID.Valid {
			e.Actor = &Teammate{ID: row.ActorID.UUID, DisplayName: team[row.ActorID.UUID].DisplayName}
		}
		out[i] = e
	}
	return out, nil
}

func nullID(id uuid.UUID) uuid.NullUUID {
	return uuid.NullUUID{UUID: id, Valid: id != uuid.Nil}
}

func optional(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func notFoundIfNoRows(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	return err
}

// uniqueViolationOf reports whether err is a violation of the named unique
// constraint or index.
func uniqueViolationOf(err error, name string) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == name
}

// wrap passes the errors callers act on through unchanged and wraps
// anything else as a failure while doing what.
func wrap(what string, err error) error {
	var invalidErr *InvalidError
	switch {
	case err == nil,
		errors.Is(err, ErrNotFound), errors.Is(err, ErrForbidden), errors.Is(err, ErrInvalidCursor),
		errors.Is(err, ErrTopicNameTaken), errors.Is(err, ErrNotReady), errors.Is(err, ErrNoFiles),
		errors.Is(err, ErrNoInbound), errors.Is(err, ErrAlreadyFiled),
		errors.As(err, &invalidErr):
		return err
	default:
		return fmt.Errorf("cases: %s: %w", what, err)
	}
}

// Activity is how many cases were opened and closed in a period and the
// period before it, for "how you're doing".
type Activity struct {
	OpenedThis, OpenedLast int64
	ClosedThis, ClosedLast int64
}

// CaseActivity counts the cases opened and closed in the last days days
// and in the days before those.
func (s *Service) CaseActivity(ctx context.Context, user auth.User, m tenants.Membership, days int) (Activity, error) {
	if err := allowed(m, tenants.CaseRead); err != nil {
		return Activity{}, err
	}
	now := s.now()
	thisStart := now.AddDate(0, 0, -days)
	lastStart := thisStart.AddDate(0, 0, -days)
	var out Activity
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		row, err := casesdb.New(tx).CountCaseActivity(ctx, casesdb.CountCaseActivityParams{
			ThisStart: thisStart, LastStart: lastStart,
			ThisEnd: now.AddDate(0, 0, 1), // up to now, whatever the database clock says
		})
		out = Activity{OpenedThis: row.OpenedThis, OpenedLast: row.OpenedLast, ClosedThis: row.ClosedThis, ClosedLast: row.ClosedLast}
		return err
	})
	if err != nil {
		return Activity{}, wrap("counting case activity", err)
	}
	return out, nil
}

// Week is a workspace's casework over a week, for the weekly briefing
// (decision 0097): counts, topics, and the summaries of cases opened and
// closed. Summaries are the team's words and may name people.
type Week struct {
	Activity
	Open, Waiting, Overdue int64
	// Topics are the cases opened this week by topic, most first; "" is
	// none.
	Topics []TopicCount
	// Opened and Closed are summaries, newest first, at most WeekSummaries.
	Opened, Closed []Summary
}

// TopicCount is a number of cases with one topic.
type TopicCount struct {
	Topic string
	Cases int64
}

// Summary is a case's summary and topic.
type Summary struct {
	Summary, Topic string
}

// WeekSummaries is the most summaries Week gives of each kind.
const WeekSummaries = 100

// WeekTx reads the seven days from start (and the seven before) in the
// caller's tenant transaction. today is the day on the tenant's clock.
func WeekTx(ctx context.Context, tx pgx.Tx, start, today time.Time) (Week, error) {
	q := casesdb.New(tx)
	end := start.AddDate(0, 0, 7)
	act, err := q.CountCaseActivity(ctx, casesdb.CountCaseActivityParams{ThisStart: start, ThisEnd: end, LastStart: start.AddDate(0, 0, -7)})
	if err != nil {
		return Week{}, err
	}
	now, err := q.CountCasesOpenNow(ctx, today)
	if err != nil {
		return Week{}, err
	}
	out := Week{
		Activity: Activity{OpenedThis: act.OpenedThis, OpenedLast: act.OpenedLast, ClosedThis: act.ClosedThis, ClosedLast: act.ClosedLast},
		Open:     now.Open, Waiting: now.Waiting, Overdue: now.Overdue,
	}
	topics, err := q.CountCasesOpenedByTopic(ctx, casesdb.CountCasesOpenedByTopicParams{PeriodStart: start, PeriodEnd: end})
	if err != nil {
		return Week{}, err
	}
	for _, t := range topics {
		out.Topics = append(out.Topics, TopicCount{Topic: deref(t.Topic), Cases: t.Cases})
	}
	opened, err := q.CaseSummariesOpened(ctx, casesdb.CaseSummariesOpenedParams{PeriodStart: start, PeriodEnd: end, PageSize: WeekSummaries})
	if err != nil {
		return Week{}, err
	}
	for _, s := range opened {
		out.Opened = append(out.Opened, Summary{Summary: s.Summary, Topic: deref(s.Topic)})
	}
	closed, err := q.CaseSummariesClosed(ctx, casesdb.CaseSummariesClosedParams{PeriodStart: start, PeriodEnd: end, PageSize: WeekSummaries})
	if err != nil {
		return Week{}, err
	}
	for _, s := range closed {
		out.Closed = append(out.Closed, Summary{Summary: s.Summary, Topic: deref(s.Topic)})
	}
	return out, nil
}
