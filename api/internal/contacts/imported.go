package contacts

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/contacts/contactsdb"
)

// This file is the contacts module's side of CSV import (package imports,
// decision 0019): checking a person without writing them, finding the
// people already known, writing a checked person, and undoing an import.
// Every function that takes a tx expects one from database.WithTenant.

// CheckedPerson is a person ready to be created by an import: checked and
// normalised as CreatePerson would, but not written.
type CheckedPerson struct {
	firstName, lastName string
	language            Language
	emails              []string
	phones              []Phone
	address             *Address
	fields              map[uuid.UUID][]byte
}

// Emails returns the person's addresses, normalised.
func (c CheckedPerson) Emails() []string { return c.emails }

// Phones returns the person's numbers, in E.164 form.
func (c CheckedPerson) Phones() []Phone { return c.phones }

// Names returns the person's first and last names.
func (c CheckedPerson) Names() (first, last string) { return c.firstName, c.lastName }

// Language returns the person's language.
func (c CheckedPerson) Language() Language { return c.language }

// City returns the city of their address, or "".
func (c CheckedPerson) City() string {
	if c.address == nil {
		return ""
	}
	return c.address.City
}

// SetField sets a value checked by ParseFieldText.
func (c *CheckedPerson) SetField(id uuid.UUID, value []byte) {
	if c.fields == nil {
		c.fields = map[uuid.UUID][]byte{}
	}
	c.fields[id] = value
}

// CheckPerson checks a person to import: names, language, email
// addresses, phone numbers, the rule that they have one of those, and the
// address if any. Errors are *InvalidError with the field's name.
func CheckPerson(in PersonInput) (CheckedPerson, error) {
	var (
		c   CheckedPerson
		err error
	)
	if c.firstName, err = validName("first_name", in.FirstName); err != nil {
		return CheckedPerson{}, err
	}
	if c.lastName, err = validName("last_name", in.LastName); err != nil {
		return CheckedPerson{}, err
	}
	if err := validLanguage("language", in.Language); err != nil {
		return CheckedPerson{}, err
	}
	c.language = in.Language
	if c.emails, err = validEmails(in.Emails); err != nil {
		return CheckedPerson{}, err
	}
	if c.phones, err = validPhones(in.Phones); err != nil {
		return CheckedPerson{}, err
	}
	if err := identifiable(c.firstName, c.lastName, c.emails, c.phones); err != nil {
		return CheckedPerson{}, err
	}
	if in.Address != nil {
		a, err := validAddress("address", *in.Address)
		if err != nil {
			return CheckedPerson{}, err
		}
		c.address = &a
	}
	return c, nil
}

// FieldDef is a custom field as an import needs it.
type FieldDef struct {
	ID      uuid.UUID
	Label   string
	Kind    FieldKind
	Options []string
}

// FieldDefs returns the tenant's live fields among ids.
func FieldDefs(ctx context.Context, tx pgx.Tx, ids []uuid.UUID) (map[uuid.UUID]FieldDef, error) {
	out := make(map[uuid.UUID]FieldDef, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := contactsdb.New(tx).ListFieldsByID(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("contacts: reading fields: %w", err)
	}
	for _, row := range rows {
		out[row.ID] = FieldDef{ID: row.ID, Label: row.Label, Kind: FieldKind(row.Kind), Options: row.Options}
	}
	return out, nil
}

// ParseFieldText turns a cell of a spreadsheet into a value of the field,
// as stored: nil for an empty cell. Numbers may use a comma for the
// decimal point; yes and no may be written yes, no, oui, non, true,
// false, y, n, o, 1 or 0, in any case.
func ParseFieldText(def FieldDef, name, text string) ([]byte, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil, nil
	}
	var raw json.RawMessage
	switch def.Kind {
	case FieldNumber:
		f, err := strconv.ParseFloat(strings.ReplaceAll(text, ",", "."), 64)
		if err != nil {
			return nil, invalid(name, "%s must be a number.", name)
		}
		raw, _ = json.Marshal(f)
	case FieldYesNo:
		switch strings.ToLower(text) {
		case "yes", "oui", "true", "y", "o", "1":
			raw = json.RawMessage("true")
		case "no", "non", "false", "n", "0":
			raw = json.RawMessage("false")
		default:
			return nil, invalid(name, "%s must be yes or no.", name)
		}
	default:
		raw, _ = json.Marshal(text)
	}
	return validFieldValue(name, def.Kind, def.Options, raw)
}

// CheckTags returns the ids among ids that are the tenant's live tags.
func CheckTags(ctx context.Context, tx pgx.Tx, ids []uuid.UUID) ([]uuid.UUID, error) {
	var live []uuid.UUID
	q := contactsdb.New(tx)
	for _, id := range ids {
		n, err := q.CountLiveTags(ctx, []uuid.UUID{id})
		if err != nil {
			return nil, fmt.Errorf("contacts: checking tags: %w", err)
		}
		if n == 1 {
			live = append(live, id)
		}
	}
	return live, nil
}

// MatchExisting returns the live people who have any of these email
// addresses (keyed in lower case) or phone numbers (E.164).
func MatchExisting(ctx context.Context, tx pgx.Tx, emails, numbers []string) (byEmail, byPhone map[string]uuid.UUID, err error) {
	q := contactsdb.New(tx)
	byEmail, byPhone = map[string]uuid.UUID{}, map[string]uuid.UUID{}
	if len(emails) > 0 {
		lower := make([]string, len(emails))
		for i, e := range emails {
			lower[i] = strings.ToLower(e)
		}
		rows, err := q.MatchEmails(ctx, lower)
		if err != nil {
			return nil, nil, fmt.Errorf("contacts: matching addresses: %w", err)
		}
		for _, row := range rows {
			byEmail[row.Email] = row.PersonID
		}
	}
	if len(numbers) > 0 {
		rows, err := q.MatchPhones(ctx, numbers)
		if err != nil {
			return nil, nil, fmt.Errorf("contacts: matching numbers: %w", err)
		}
		for _, row := range rows {
			byPhone[row.Number] = row.PersonID
		}
	}
	return byEmail, byPhone, nil
}

// ImportedConsent is the change of consent an import records for a
// person it creates: the import's one choice for everyone (source
// import, now), or one read from the file (source mailchimp, with
// Mailchimp's time).
type ImportedConsent struct {
	Channel Channel
	Status  ConsentStatus
	Source  ConsentSource
	At      time.Time
}

// CreateImported writes a checked person as created by an import, with
// tags (already checked live) and, when consent is not nil, that change
// of consent, recorded by actor.
func CreateImported(ctx context.Context, tx pgx.Tx, p CheckedPerson, importID uuid.UUID, tagIDs []uuid.UUID,
	consent *ImportedConsent, actor uuid.UUID) (uuid.UUID, error) {
	q := contactsdb.New(tx)
	var household uuid.NullUUID
	if p.address != nil {
		h, err := findOrCreateHousehold(ctx, q, *p.address)
		if err != nil {
			return uuid.Nil, err
		}
		household = uuid.NullUUID{UUID: h.ID, Valid: true}
	}
	row, err := q.CreatePerson(ctx, contactsdb.CreatePersonParams{
		HouseholdID: household, FirstName: p.firstName, LastName: p.lastName, Language: languageParam(p.language),
		ImportID: uuid.NullUUID{UUID: importID, Valid: true},
	})
	if err != nil {
		return uuid.Nil, err
	}
	if err := addEmails(ctx, q, row.ID, p.emails); err != nil {
		return uuid.Nil, err
	}
	if err := addPhones(ctx, q, row.ID, p.phones); err != nil {
		return uuid.Nil, err
	}
	for _, tag := range tagIDs {
		if err := q.AddPersonTag(ctx, contactsdb.AddPersonTagParams{PersonID: row.ID, TagID: tag}); err != nil {
			return uuid.Nil, err
		}
	}
	for field, value := range p.fields {
		if err := q.SetFieldValue(ctx, contactsdb.SetFieldValueParams{PersonID: row.ID, FieldID: field, Value: value}); err != nil {
			return uuid.Nil, err
		}
	}
	if consent != nil {
		if _, err := q.RecordConsent(ctx, contactsdb.RecordConsentParams{
			PersonID: row.ID, Channel: string(consent.Channel), Status: string(consent.Status), Source: string(consent.Source),
			OccurredAt: consent.At, RecordedBy: uuid.NullUUID{UUID: actor, Valid: actor != uuid.Nil},
		}); err != nil {
			return uuid.Nil, err
		}
	}
	return row.ID, nil
}

// CheckTagName checks and cleans a tag name read from an import's file.
func CheckTagName(name string) (string, error) { return validTagName(name) }

// TagsByName returns the live tags with these names, keyed by the name
// in lower case, and the names no tag has. With create, it makes those
// first, so every name is found and none is missing. The names must have
// passed CheckTagName.
func TagsByName(ctx context.Context, tx pgx.Tx, names []string, create bool) (map[string]uuid.UUID, []string, error) {
	q := contactsdb.New(tx)
	lower := make([]string, 0, len(names))
	byLower := map[string]string{}
	for _, n := range names {
		k := strings.ToLower(n)
		if _, ok := byLower[k]; !ok {
			byLower[k] = n
			lower = append(lower, k)
		}
	}
	found := map[string]uuid.UUID{}
	if len(lower) == 0 {
		return found, nil, nil
	}
	rows, err := q.TagsByName(ctx, lower)
	if err != nil {
		return nil, nil, fmt.Errorf("contacts: finding tags by name: %w", err)
	}
	for _, r := range rows {
		found[r.Name] = r.ID
	}
	var missing []string
	for _, k := range lower {
		if _, ok := found[k]; ok {
			continue
		}
		if !create {
			missing = append(missing, k)
			continue
		}
		row, err := q.CreateTag(ctx, byLower[k])
		if err != nil {
			return nil, nil, fmt.Errorf("contacts: making a tag: %w", err)
		}
		found[k] = row.ID
	}
	return found, missing, nil
}

// OptOutByEmail records that the live people with any of these
// addresses withdrew consent to email, at when, as OptOutOfEmail does
// for one person (decision 0092: an opt-out read from an import reaches
// people already known). It returns the people whose consent changed.
func OptOutByEmail(ctx context.Context, tx pgx.Tx, emails []string, source ConsentSource, when time.Time) ([]uuid.UUID, error) {
	if len(emails) == 0 {
		return nil, nil
	}
	lower := make([]string, len(emails))
	for i, e := range emails {
		lower[i] = strings.ToLower(e)
	}
	rows, err := contactsdb.New(tx).MatchEmails(ctx, lower)
	if err != nil {
		return nil, fmt.Errorf("contacts: matching addresses: %w", err)
	}
	var changed []uuid.UUID
	seen := map[uuid.UUID]bool{}
	for _, r := range rows {
		if seen[r.PersonID] {
			continue
		}
		seen[r.PersonID] = true
		added, err := OptOutOfEmail(ctx, tx, r.PersonID, source, when)
		if err != nil {
			return nil, err
		}
		if added {
			changed = append(changed, r.PersonID)
		}
	}
	return changed, nil
}

// UndoImport deletes the live people an import created, except those
// other records were merged into, and returns how many were deleted and
// how many kept.
func UndoImport(ctx context.Context, tx pgx.Tx, importID uuid.UUID) (deleted, kept int64, err error) {
	q := contactsdb.New(tx)
	if deleted, err = q.DeleteImported(ctx, importID); err != nil {
		return 0, 0, fmt.Errorf("contacts: undoing an import: %w", err)
	}
	if kept, err = q.CountKeptFromImport(ctx, importID); err != nil {
		return 0, 0, fmt.Errorf("contacts: undoing an import: %w", err)
	}
	return deleted, kept, nil
}

// ValidConsentCondition checks a channel and status.
func ValidConsentCondition(c ConsentCondition) error {
	switch c.Channel {
	case ChannelEmail, ChannelSMS, ChannelPhone, ChannelMail:
	default:
		return invalid("options.consent.channel", "options.consent.channel must be email, sms, phone or mail.")
	}
	switch c.Status {
	case OptedIn, OptedOut, NotAsked:
	default:
		return invalid("options.consent.status", "options.consent.status must be opted_in, opted_out or not_asked.")
	}
	return nil
}
