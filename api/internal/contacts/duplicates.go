package contacts

import (
	"bytes"
	"context"
	"errors"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/audit"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/contacts/contactsdb"
	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

// ErrMerged means the person was merged into another and cannot be
// restored on their own.
var ErrMerged = errors.New("contacts: the person was merged into another")

// ErrErased means the deleted person has an email address or phone number
// of someone erased on request that no one live has, so they cannot be
// restored (decision 0021).
var ErrErased = errors.New("contacts: the person has details of someone erased on request")

// Reason says why two records may be the same person.
type Reason string

// The reasons.
const (
	ReasonEmail     Reason = "email"
	ReasonPhone     Reason = "phone"
	ReasonName      Reason = "name"
	ReasonHousehold Reason = "household"
)

// Duplicate is a person who may be the same as another, and why.
type Duplicate struct {
	Person  Person
	Reasons []Reason
}

// MaxDuplicates is how many possible duplicates are suggested at once.
const MaxDuplicates = 20

// MergeHook runs inside a merge's transaction, after the duplicate's
// details have been carried over and before it is deleted. Other modules
// use it to move what they hold about the duplicate (cases) to the person
// kept. Hooks are set when the server is wired, so this module never
// imports theirs.
type MergeHook func(ctx context.Context, tx pgx.Tx, actor, from, to uuid.UUID) error

// OnMerge adds a hook that every merge runs.
func (s *Service) OnMerge(hook MergeHook) {
	s.mergeHooks = append(s.mergeHooks, hook)
}

// FindDuplicates suggests people who may be the same as this one: sharing
// an email address or phone number, or with the same first and last name.
func (s *Service) FindDuplicates(ctx context.Context, user auth.User, m tenants.Membership, id uuid.UUID) ([]Duplicate, error) {
	if err := allowed(m, tenants.PersonRead); err != nil {
		return nil, err
	}
	var out []Duplicate
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := contactsdb.New(tx)
		if _, err := q.GetPerson(ctx, id); err != nil {
			return notFoundIfNoRows(err)
		}
		rows, err := q.FindDuplicatesOf(ctx, contactsdb.FindDuplicatesOfParams{PersonID: id, MaxResults: MaxDuplicates})
		if err != nil {
			return err
		}
		ids := make([]uuid.UUID, len(rows))
		for i, row := range rows {
			ids[i] = row.ID
		}
		people, err := loadByID(ctx, q, ids)
		if err != nil {
			return err
		}
		out = make([]Duplicate, 0, len(rows))
		for _, row := range rows {
			d := Duplicate{Person: people[row.ID], Reasons: []Reason{}}
			for _, r := range []struct {
				ok     bool
				reason Reason
			}{{row.SameEmail, ReasonEmail}, {row.SamePhone, ReasonPhone}, {row.SameName, ReasonName}, {row.SameHousehold, ReasonHousehold}} {
				if r.ok {
					d.Reasons = append(d.Reasons, r.reason)
				}
			}
			out = append(out, d)
		}
		return nil
	})
	if err != nil {
		return nil, wrap("finding duplicates", err)
	}
	return out, nil
}

// Merge merges the person duplicateID into keepID, as a member of the team
// has confirmed. The person kept gains what only the duplicate had: email
// addresses and phone numbers (up to the usual limits), tags, field
// values, a name or language where theirs is empty, a household if they
// have none, and the duplicate's consent history. Other modules move what
// they hold through their merge hooks. The duplicate is then deleted, and
// can never be restored on its own. Recorded in the audit log.
func (s *Service) Merge(ctx context.Context, user auth.User, m tenants.Membership, keepID, duplicateID uuid.UUID) (Person, error) {
	if !m.Role.Can(tenants.PersonWrite) || !m.Role.Can(tenants.PersonDelete) {
		return Person{}, ErrForbidden
	}
	if duplicateID == uuid.Nil {
		return Person{}, required("duplicate_id")
	}
	if duplicateID == keepID {
		return Person{}, invalid("duplicate_id", "duplicate_id is the person being kept.")
	}

	var out Person
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := contactsdb.New(tx)
		// Lock both, in id order, so that two merges of the same pair the
		// other way round cannot deadlock.
		first, second := keepID, duplicateID
		if bytes.Compare(second[:], first[:]) < 0 {
			first, second = second, first
		}
		rows := map[uuid.UUID]contactsdb.Person{}
		for _, id := range []uuid.UUID{first, second} {
			row, err := q.GetPersonForUpdate(ctx, id)
			switch {
			case errors.Is(err, pgx.ErrNoRows) && id == keepID:
				return ErrNotFound
			case errors.Is(err, pgx.ErrNoRows):
				return invalid("duplicate_id", "duplicate_id is not a person of this tenant.")
			case err != nil:
				return err
			}
			rows[id] = row
		}
		people, err := load(ctx, q, []contactsdb.Person{rows[keepID], rows[duplicateID]})
		if err != nil {
			return err
		}
		keep, dup := people[0], people[1]

		emails := unionFold(keep.Emails, dup.Emails)
		if len(emails) > MaxEmails {
			return invalid("emails", "Together they have more than %d email addresses; remove some first.", MaxEmails)
		}
		phones := keep.Phones
		for _, p := range dup.Phones {
			if !containsNumber(phones, p.Number) {
				phones = append(phones, p)
			}
		}
		if len(phones) > MaxPhones {
			return invalid("phones", "Together they have more than %d phone numbers; remove some first.", MaxPhones)
		}

		first2, last, language := keep.FirstName, keep.LastName, keep.Language
		if first2 == "" {
			first2 = dup.FirstName
		}
		if last == "" {
			last = dup.LastName
		}
		if language == LanguageUnknown {
			language = dup.Language
		}
		if _, err := q.UpdatePerson(ctx, contactsdb.UpdatePersonParams{
			ID: keepID, FirstName: first2, LastName: last, Language: languageParam(language),
		}); err != nil {
			return err
		}
		if keep.Household == nil && dup.Household != nil {
			if _, err := q.SetPersonHousehold(ctx, contactsdb.SetPersonHouseholdParams{
				ID: keepID, HouseholdID: uuid.NullUUID{UUID: dup.Household.ID, Valid: true},
			}); err != nil {
				return err
			}
		}
		if len(emails) > len(keep.Emails) {
			if err := q.RemoveEmailsOf(ctx, keepID); err != nil {
				return err
			}
			if err := addEmails(ctx, q, keepID, emails); err != nil {
				return err
			}
		}
		if len(phones) > len(keep.Phones) {
			if err := q.RemovePhonesOf(ctx, keepID); err != nil {
				return err
			}
			if err := addPhones(ctx, q, keepID, phones); err != nil {
				return err
			}
		}
		tags := make([]uuid.UUID, 0, len(keep.Tags)+len(dup.Tags))
		seenTag := map[uuid.UUID]bool{}
		for _, t := range append(append([]TagRef{}, keep.Tags...), dup.Tags...) {
			if !seenTag[t.ID] {
				seenTag[t.ID] = true
				tags = append(tags, t.ID)
			}
		}
		if err := setTags(ctx, q, keepID, tags); err != nil {
			return err
		}
		for fieldID, v := range dup.Fields {
			if _, ok := keep.Fields[fieldID]; ok {
				continue
			}
			raw, err := jsonValue(v)
			if err != nil {
				return err
			}
			if err := q.SetFieldValue(ctx, contactsdb.SetFieldValueParams{PersonID: keepID, FieldID: fieldID, Value: raw}); err != nil {
				return err
			}
		}
		events, err := q.ListConsentEventsOf(ctx, duplicateID)
		if err != nil {
			return err
		}
		for _, e := range events {
			if _, err := q.RecordConsent(ctx, contactsdb.RecordConsentParams{
				PersonID: keepID, Channel: e.Channel, Status: e.Status, Source: e.Source, Note: e.Note,
				OccurredAt: e.OccurredAt, RecordedBy: e.RecordedBy,
			}); err != nil {
				return err
			}
		}
		if err := mergeConnections(ctx, q, keepID, duplicateID); err != nil {
			return err
		}
		for _, hook := range s.mergeHooks {
			if err := hook(ctx, tx, user.ID, duplicateID, keepID); err != nil {
				return err
			}
		}
		if n, err := q.MergePersonInto(ctx, contactsdb.MergePersonIntoParams{ID: duplicateID, IntoPerson: keepID}); err != nil {
			return err
		} else if n != 1 {
			return ErrConflict
		}
		if err := audit.Record(ctx, tx, audit.Event{
			TenantID: m.Tenant.ID, ActorUserID: user.ID, Action: "person.merged", EntityType: "person", EntityID: keepID,
			Metadata: map[string]any{"merged": duplicateID},
		}); err != nil {
			return err
		}
		if err := s.publishMerged(ctx, tx, keepID, duplicateID); err != nil {
			return err
		}
		row, err := q.GetPerson(ctx, keepID)
		if err != nil {
			return err
		}
		out, err = loadOne(ctx, q, row)
		return err
	})
	if err != nil {
		return Person{}, wrap("merging people", err)
	}
	return out, nil
}

// loadByID loads people by id, keyed by id.
func loadByID(ctx context.Context, q *contactsdb.Queries, ids []uuid.UUID) (map[uuid.UUID]Person, error) {
	out := make(map[uuid.UUID]Person, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	rows := make([]contactsdb.Person, 0, len(ids))
	for _, id := range ids {
		row, err := q.GetPerson(ctx, id)
		if err != nil {
			return nil, err
		}
		rows = append(rows, row)
	}
	people, err := load(ctx, q, rows)
	if err != nil {
		return nil, err
	}
	for _, p := range people {
		out[p.ID] = p
	}
	return out, nil
}

// unionFold returns a then the strings of b not in a, ignoring case.
func unionFold(a, b []string) []string {
	out := append([]string{}, a...)
	for _, s := range b {
		found := false
		for _, t := range out {
			if strings.EqualFold(s, t) {
				found = true
				break
			}
		}
		if !found {
			out = append(out, s)
		}
	}
	return out
}

func containsNumber(phones []Phone, number string) bool {
	for _, p := range phones {
		if p.Number == number {
			return true
		}
	}
	return false
}
