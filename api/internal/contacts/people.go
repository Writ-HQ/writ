package contacts

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Writ-HQ/writ/api/internal/audit"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/contacts/contactsdb"
	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/events"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

// Filter narrows a list of people. The zero Filter lists everyone.
type Filter struct {
	// Search is search text, or nil for no search. It matches names and
	// email addresses containing it, and phone numbers containing its
	// digits when it looks like part of one.
	Search *string
	// TagID, if not zero, keeps people with that tag.
	TagID uuid.UUID
	// Language, if not nil, keeps people with that language;
	// LanguageUnknown keeps people whose language is not known.
	Language *Language
}

// PersonInput is a new person. Address and HouseholdID say where they
// live; at most one may be set.
type PersonInput struct {
	FirstName   string
	LastName    string
	Language    Language
	Emails      []string
	Phones      []PhoneInput
	TagIDs      []uuid.UUID
	Address     *Address
	HouseholdID uuid.UUID
	Fields      FieldValues
}

// PersonChange is a change to a person: nil fields stay as they are. The
// lists replace the person's lists whole.
type PersonChange struct {
	FirstName *string
	LastName  *string
	Language  *Language
	Emails    *[]string
	Phones    *[]PhoneInput
	TagIDs    *[]uuid.UUID
	// Fields sets the values given and leaves the others; nil changes
	// none.
	Fields FieldValues
}

// Where says where a person lives: the household at Address, or the
// household HouseholdID, or, with both empty, no household.
type Where struct {
	Address     *Address
	HouseholdID uuid.UUID
}

// ListPeople returns one page of the tenant's people in list order (by
// last name, then first name) and the cursor for the next page, "" on the
// last. limit of 0 means DefaultPageSize.
func (s *Service) ListPeople(ctx context.Context, user auth.User, m tenants.Membership, f Filter, cursor string, limit int) ([]Person, string, error) {
	if err := allowed(m, tenants.PersonRead); err != nil {
		return nil, "", err
	}
	after, err := decodeCursor(cursor)
	if err != nil {
		return nil, "", err
	}
	size := pageSize(limit)
	params := contactsdb.ListPeopleParams{
		After:    after,
		PageSize: int32(size) + 1, //nolint:gosec // size is at most MaxPageSize
	}
	if f.TagID != uuid.Nil {
		params.TagID = uuid.NullUUID{UUID: f.TagID, Valid: true}
	}
	if f.Language != nil {
		if err := validLanguage("language", *f.Language); err != nil {
			return nil, "", err
		}
		params.FilterLanguage = true
		params.Language = languageParam(*f.Language)
	}
	if f.Search != nil {
		pattern, phonePattern, err := searchPatterns(*f.Search)
		if err != nil {
			return nil, "", err
		}
		params.Pattern = &pattern
		if phonePattern != "" {
			params.PhonePattern = &phonePattern
		}
	}

	return s.listPeople(ctx, user, m, params, size)
}

// listPeople runs ListPeople with params, whose After and PageSize are
// set from the cursor and size, and loads the page. The caller has
// checked the permission.
func (s *Service) listPeople(ctx context.Context, user auth.User, m tenants.Membership, params contactsdb.ListPeopleParams, size int) ([]Person, string, error) {
	var (
		page []Person
		next string
	)
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := contactsdb.New(tx)
		rows, err := q.ListPeople(ctx, params)
		if err != nil {
			return err
		}
		// One more than asked for, to learn whether there is a next page.
		if len(rows) > size {
			rows = rows[:size]
			next = encodeCursor(rows[size-1].ID)
		}
		page, err = load(ctx, q, rows)
		return err
	})
	if err != nil {
		return nil, "", wrap("listing people", err)
	}
	return page, next, nil
}

// GetPerson returns one person.
func (s *Service) GetPerson(ctx context.Context, user auth.User, m tenants.Membership, id uuid.UUID) (Person, error) {
	if err := allowed(m, tenants.PersonRead); err != nil {
		return Person{}, err
	}
	var out Person
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := contactsdb.New(tx)
		row, err := q.GetPerson(ctx, id)
		if err != nil {
			return notFoundIfNoRows(err)
		}
		out, err = loadOne(ctx, q, row)
		return err
	})
	if err != nil {
		return Person{}, wrap("reading a person", err)
	}
	return out, nil
}

// CreatePerson adds a person. They need at least a name, an email address
// or a phone number.
func (s *Service) CreatePerson(ctx context.Context, user auth.User, m tenants.Membership, in PersonInput) (Person, error) {
	// Permission before validation.
	if err := allowed(m, tenants.PersonWrite); err != nil {
		return Person{}, err
	}
	var err error
	if in.FirstName, err = validName("first_name", in.FirstName); err != nil {
		return Person{}, err
	}
	if in.LastName, err = validName("last_name", in.LastName); err != nil {
		return Person{}, err
	}
	if err := validLanguage("language", in.Language); err != nil {
		return Person{}, err
	}
	emails, err := validEmails(in.Emails)
	if err != nil {
		return Person{}, err
	}
	phones, err := validPhones(in.Phones)
	if err != nil {
		return Person{}, err
	}
	if err := validTagIDs(in.TagIDs); err != nil {
		return Person{}, err
	}
	if err := identifiable(in.FirstName, in.LastName, emails, phones); err != nil {
		return Person{}, err
	}
	where, err := validWhere(Where{Address: in.Address, HouseholdID: in.HouseholdID})
	if err != nil {
		return Person{}, err
	}

	var out Person
	err = database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := contactsdb.New(tx)
		household, err := resolveWhere(ctx, q, where)
		if err != nil {
			return err
		}
		row, err := q.CreatePerson(ctx, contactsdb.CreatePersonParams{
			HouseholdID: household, FirstName: in.FirstName, LastName: in.LastName,
			Language: languageParam(in.Language),
		})
		if err != nil {
			return err
		}
		if err := addEmails(ctx, q, row.ID, emails); err != nil {
			return err
		}
		if err := addPhones(ctx, q, row.ID, phones); err != nil {
			return err
		}
		if err := setTags(ctx, q, row.ID, in.TagIDs); err != nil {
			return err
		}
		if err := setFieldValues(ctx, q, row.ID, in.Fields); err != nil {
			return err
		}
		if err := s.publish(ctx, tx, events.PersonCreated, row.ID, nil); err != nil {
			return err
		}
		out, err = loadOne(ctx, q, row)
		return err
	})
	if err != nil {
		return Person{}, wrap("adding a person", err)
	}
	return out, nil
}

// UpdatePerson changes a person's details. Afterwards they must still have
// a name, an email address or a phone number.
func (s *Service) UpdatePerson(ctx context.Context, user auth.User, m tenants.Membership, id uuid.UUID, c PersonChange) (Person, error) {
	if err := allowed(m, tenants.PersonWrite); err != nil {
		return Person{}, err
	}
	if c.FirstName == nil && c.LastName == nil && c.Language == nil && c.Emails == nil && c.Phones == nil &&
		c.TagIDs == nil && c.Fields == nil {
		return Person{}, &InvalidError{Field: "first_name", Required: true,
			Message: "Send at least one of first_name, last_name, language, emails, phones, tag_ids or fields."}
	}
	if c.FirstName != nil {
		name, err := validName("first_name", *c.FirstName)
		if err != nil {
			return Person{}, err
		}
		c.FirstName = &name
	}
	if c.LastName != nil {
		name, err := validName("last_name", *c.LastName)
		if err != nil {
			return Person{}, err
		}
		c.LastName = &name
	}
	if c.Language != nil {
		if err := validLanguage("language", *c.Language); err != nil {
			return Person{}, err
		}
	}
	var (
		emails []string
		phones []Phone
		err    error
	)
	if c.Emails != nil {
		if emails, err = validEmails(*c.Emails); err != nil {
			return Person{}, err
		}
	}
	if c.Phones != nil {
		if phones, err = validPhones(*c.Phones); err != nil {
			return Person{}, err
		}
	}
	if c.TagIDs != nil {
		if err := validTagIDs(*c.TagIDs); err != nil {
			return Person{}, err
		}
	}

	var out Person
	err = database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := contactsdb.New(tx)
		row, err := q.GetPersonForUpdate(ctx, id)
		if err != nil {
			return notFoundIfNoRows(err)
		}
		current, err := loadOne(ctx, q, row)
		if err != nil {
			return err
		}

		first, last, language := current.FirstName, current.LastName, current.Language
		if c.FirstName != nil {
			first = *c.FirstName
		}
		if c.LastName != nil {
			last = *c.LastName
		}
		if c.Language != nil {
			language = *c.Language
		}
		if c.Emails == nil {
			emails = current.Emails
		}
		if c.Phones == nil {
			phones = current.Phones
		}
		if err := identifiable(first, last, emails, phones); err != nil {
			return err
		}

		// Always written, so that updated_at says when the person last
		// changed, whichever part it was.
		row, err = q.UpdatePerson(ctx, contactsdb.UpdatePersonParams{
			ID: id, FirstName: first, LastName: last, Language: languageParam(language),
		})
		if err != nil {
			return err
		}
		if !slices.Equal(emails, current.Emails) {
			if err := q.RemoveEmailsOf(ctx, id); err != nil {
				return err
			}
			if err := addEmails(ctx, q, id, emails); err != nil {
				return err
			}
		}
		if !slices.Equal(phones, current.Phones) {
			if err := q.RemovePhonesOf(ctx, id); err != nil {
				return err
			}
			if err := addPhones(ctx, q, id, phones); err != nil {
				return err
			}
		}
		if c.TagIDs != nil {
			if err := setTags(ctx, q, id, *c.TagIDs); err != nil {
				return err
			}
		}
		if err := setFieldValues(ctx, q, id, c.Fields); err != nil {
			return err
		}
		if err := s.publish(ctx, tx, events.PersonUpdated, row.ID, nil); err != nil {
			return err
		}
		out, err = loadOne(ctx, q, row)
		return err
	})
	if err != nil {
		return Person{}, wrap("changing a person", err)
	}
	return out, nil
}

// DeletePerson deletes a person: they disappear from lists, searches and
// their household, but nothing is erased, and RestorePerson brings them
// back. The deletion is recorded in the audit log.
func (s *Service) DeletePerson(ctx context.Context, user auth.User, m tenants.Membership, id uuid.UUID) error {
	if err := allowed(m, tenants.PersonDelete); err != nil {
		return err
	}
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		n, err := contactsdb.New(tx).DeletePerson(ctx, id)
		if err != nil {
			return err
		}
		if n != 1 {
			return ErrNotFound
		}
		if err := s.publish(ctx, tx, events.PersonDeleted, id, nil); err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.Event{
			TenantID: m.Tenant.ID, ActorUserID: user.ID,
			Action: "person.deleted", EntityType: "person", EntityID: id,
		})
	})
	return wrap("deleting a person", err)
}

// RestorePerson undoes DeletePerson. The person comes back with their
// details, tags and household. Recorded in the audit log.
func (s *Service) RestorePerson(ctx context.Context, user auth.User, m tenants.Membership, id uuid.UUID) (Person, error) {
	if err := allowed(m, tenants.PersonDelete); err != nil {
		return Person{}, err
	}
	var out Person
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := contactsdb.New(tx)
		deleted, err := q.GetDeletedPersonForUpdate(ctx, id)
		if err != nil {
			return notFoundIfNoRows(err)
		}
		if deleted.MergedInto.Valid {
			return ErrMerged
		}
		// An erased person's own details never come back, not even
		// through a deleted copy of them that the erasure did not reach.
		erased, err := holdsErasedValue(ctx, tx, s.erasureKey, m.Tenant.ID, id)
		if err != nil {
			return err
		}
		if erased {
			return ErrErased
		}
		row, err := q.RestorePerson(ctx, id)
		if err != nil {
			return err
		}
		if err := audit.Record(ctx, tx, audit.Event{
			TenantID: m.Tenant.ID, ActorUserID: user.ID,
			Action: "person.restored", EntityType: "person", EntityID: id,
		}); err != nil {
			return err
		}
		if err := s.publish(ctx, tx, events.PersonRestored, id, nil); err != nil {
			return err
		}
		out, err = loadOne(ctx, q, row)
		return err
	})
	if err != nil {
		return Person{}, wrap("restoring a person", err)
	}
	return out, nil
}

// MovePerson changes where one person lives. The others in their
// household stay where they are.
func (s *Service) MovePerson(ctx context.Context, user auth.User, m tenants.Membership, id uuid.UUID, to Where) (Person, error) {
	if err := allowed(m, tenants.PersonWrite); err != nil {
		return Person{}, err
	}
	to, err := validWhere(to)
	if err != nil {
		return Person{}, err
	}
	var out Person
	err = database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := contactsdb.New(tx)
		if _, err := q.GetPersonForUpdate(ctx, id); err != nil {
			return notFoundIfNoRows(err)
		}
		household, err := resolveWhere(ctx, q, to)
		if err != nil {
			return err
		}
		row, err := q.SetPersonHousehold(ctx, contactsdb.SetPersonHouseholdParams{ID: id, HouseholdID: household})
		if err != nil {
			return err
		}
		if err := s.publish(ctx, tx, events.PersonUpdated, row.ID, nil); err != nil {
			return err
		}
		out, err = loadOne(ctx, q, row)
		return err
	})
	if err != nil {
		return Person{}, wrap("moving a person", err)
	}
	return out, nil
}

// identifiable is the rule that a person has at least a name, an email
// address or a phone number.
func identifiable(first, last string, emails []string, phones []Phone) error {
	if first == "" && last == "" && len(emails) == 0 && len(phones) == 0 {
		return &InvalidError{Field: "first_name", Required: true,
			Message: "A person needs at least a first name, a last name, an email address or a phone number."}
	}
	return nil
}

func validTagIDs(ids []uuid.UUID) error {
	if len(ids) > MaxTags {
		return invalid("tag_ids", "A person can have at most %d tags.", MaxTags)
	}
	seen := make(map[uuid.UUID]bool, len(ids))
	for i, id := range ids {
		if seen[id] {
			return invalid(fmt.Sprintf("tag_ids[%d]", i), "tag_ids[%d] repeats a tag already in the list.", i)
		}
		seen[id] = true
	}
	return nil
}

// validWhere checks that at most one of the address and the household is
// given, and normalises the address.
func validWhere(w Where) (Where, error) {
	if w.Address != nil && w.HouseholdID != uuid.Nil {
		return Where{}, invalid("household_id", "Send address or household_id, not both.")
	}
	if w.Address != nil {
		a, err := validAddress("address", *w.Address)
		if err != nil {
			return Where{}, err
		}
		w.Address = &a
	}
	return w, nil
}

// resolveWhere finds the household a person is to live in: the one at the
// address, created if the tenant has none there yet, or the household
// given, which must be one of the tenant's. It returns a null id for no
// household.
func resolveWhere(ctx context.Context, q *contactsdb.Queries, w Where) (uuid.NullUUID, error) {
	switch {
	case w.Address != nil:
		h, err := findOrCreateHousehold(ctx, q, *w.Address)
		if err != nil {
			return uuid.NullUUID{}, err
		}
		return uuid.NullUUID{UUID: h.ID, Valid: true}, nil
	case w.HouseholdID != uuid.Nil:
		h, err := q.GetHousehold(ctx, w.HouseholdID)
		if errors.Is(err, pgx.ErrNoRows) {
			return uuid.NullUUID{}, invalid("household_id", "household_id is not a household of this tenant.")
		}
		if err != nil {
			return uuid.NullUUID{}, err
		}
		return uuid.NullUUID{UUID: h.ID, Valid: true}, nil
	default:
		return uuid.NullUUID{}, nil
	}
}

func addEmails(ctx context.Context, q *contactsdb.Queries, personID uuid.UUID, emails []string) error {
	for i, email := range emails {
		err := q.AddEmail(ctx, contactsdb.AddEmailParams{PersonID: personID, Email: email, Ordinal: int16(i)}) //nolint:gosec // at most MaxEmails
		if err != nil {
			return err
		}
	}
	return nil
}

func addPhones(ctx context.Context, q *contactsdb.Queries, personID uuid.UUID, phones []Phone) error {
	for i, p := range phones {
		err := q.AddPhone(ctx, contactsdb.AddPhoneParams{
			PersonID: personID, Number: p.Number, Kind: string(p.Kind), Ordinal: int16(i), //nolint:gosec // at most MaxPhones
		})
		if err != nil {
			return err
		}
	}
	return nil
}

func loadOne(ctx context.Context, q *contactsdb.Queries, row contactsdb.Person) (Person, error) {
	people, err := load(ctx, q, []contactsdb.Person{row})
	if err != nil {
		return Person{}, err
	}
	return people[0], nil
}

// load fills in the contact details, households and tags of people, with
// one query for each, whatever the number of people.
func load(ctx context.Context, q *contactsdb.Queries, rows []contactsdb.Person) ([]Person, error) {
	if len(rows) == 0 {
		return []Person{}, nil
	}
	ids := make([]uuid.UUID, len(rows))
	var householdIDs []uuid.UUID
	for i, row := range rows {
		ids[i] = row.ID
		if row.HouseholdID.Valid {
			householdIDs = append(householdIDs, row.HouseholdID.UUID)
		}
	}

	emails := map[uuid.UUID][]string{}
	emailRows, err := q.ListEmailsOf(ctx, ids)
	if err != nil {
		return nil, err
	}
	for _, e := range emailRows {
		emails[e.PersonID] = append(emails[e.PersonID], e.Email)
	}
	phones := map[uuid.UUID][]Phone{}
	phoneRows, err := q.ListPhonesOf(ctx, ids)
	if err != nil {
		return nil, err
	}
	for _, p := range phoneRows {
		phones[p.PersonID] = append(phones[p.PersonID], Phone{Number: p.Number, Kind: PhoneKind(p.Kind)})
	}
	tags := map[uuid.UUID][]TagRef{}
	tagRows, err := q.ListTagsOf(ctx, ids)
	if err != nil {
		return nil, err
	}
	for _, t := range tagRows {
		tags[t.PersonID] = append(tags[t.PersonID], TagRef{ID: t.ID, Name: t.Name})
	}
	consent, err := consentOf(ctx, q, ids)
	if err != nil {
		return nil, err
	}
	fields, err := fieldValuesOf(ctx, q, ids)
	if err != nil {
		return nil, err
	}
	households := map[uuid.UUID]Household{}
	if len(householdIDs) > 0 {
		householdRows, err := q.ListHouseholds(ctx, householdIDs)
		if err != nil {
			return nil, err
		}
		for _, h := range householdRows {
			households[h.ID] = toHousehold(h)
		}
	}

	out := make([]Person, len(rows))
	for i, row := range rows {
		p := Person{
			ID: row.ID, FirstName: row.FirstName, LastName: row.LastName, Language: languageOf(row.Language),
			Emails: orEmpty(emails[row.ID]), Phones: orEmpty(phones[row.ID]), Tags: orEmpty(tags[row.ID]),
			Consent: consent[row.ID], Fields: orEmptyMap(fields[row.ID]),
			CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt,
		}
		if row.HouseholdID.Valid {
			h, ok := households[row.HouseholdID.UUID]
			if !ok {
				return nil, fmt.Errorf("household %s of person %s not found", row.HouseholdID.UUID, row.ID)
			}
			p.Household = &h
		}
		out[i] = p
	}
	return out, nil
}

func orEmptyMap[K comparable, V any](m map[K]V) map[K]V {
	if m == nil {
		return map[K]V{}
	}
	return m
}

func orEmpty[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}

func languageParam(l Language) *string {
	if l == LanguageUnknown {
		return nil
	}
	s := string(l)
	return &s
}

func languageOf(s *string) Language {
	if s == nil {
		return LanguageUnknown
	}
	return Language(*s)
}

func notFoundIfNoRows(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	return err
}

// PostgreSQL's code for a unique constraint violation.
const uniqueViolation = "23505"

// uniqueViolationOf reports whether err is a violation of the named unique
// constraint or index.
func uniqueViolationOf(err error, name string) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == uniqueViolation && pgErr.ConstraintName == name
}

// wrap passes the errors callers act on through unchanged and wraps
// anything else as a failure while doing what.
func wrap(what string, err error) error {
	var invalidErr *InvalidError
	switch {
	case err == nil,
		errors.Is(err, ErrNotFound), errors.Is(err, ErrForbidden), errors.Is(err, ErrInvalidCursor),
		errors.Is(err, ErrTagNameTaken), errors.Is(err, ErrConflict), errors.As(err, &invalidErr),
		errors.Is(err, ErrFieldLabelTaken), errors.Is(err, ErrTooManyFields), errors.Is(err, ErrOptionInUse),
		errors.Is(err, ErrListNameTaken), errors.Is(err, ErrMerged), errors.Is(err, ErrErased),
		errors.Is(err, ErrAlreadyLinked), errors.Is(err, ErrAlreadyRelated):
		return err
	default:
		return fmt.Errorf("contacts: %s: %w", what, err)
	}
}
