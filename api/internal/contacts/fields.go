package contacts

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/audit"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/contacts/contactsdb"
	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

// FieldKind decides what values a custom field takes.
type FieldKind string

// The kinds of field.
const (
	FieldText   FieldKind = "text"
	FieldNumber FieldKind = "number"
	FieldDate   FieldKind = "date"
	FieldYesNo  FieldKind = "yes_no"
	FieldChoice FieldKind = "choice"
)

// Field is one of a tenant's custom fields.
type Field struct {
	ID    uuid.UUID
	Label string
	Kind  FieldKind
	// Options are the choices of a choice field, in order.
	Options   []string
	CreatedAt time.Time
	UpdatedAt time.Time
}

// FieldInput is a new field.
type FieldInput struct {
	Label   string
	Kind    FieldKind
	Options []string
}

// FieldChange is a change to a field; nil parts stay as they are. A
// field's kind never changes.
type FieldChange struct {
	Label   *string
	Options *[]string
}

// FieldValues are a person's values by field. A value is a string (text,
// a date as YYYY-MM-DD, or a choice), a json.Number, or a bool. When
// setting, a JSON null clears the value.
type FieldValues map[uuid.UUID]json.RawMessage

const (
	// MaxFields is how many live fields a tenant may have.
	MaxFields          = 50
	maxFieldLabelRunes = 60
	maxOptions         = 50
	maxOptionRunes     = 60
	maxTextValueRunes  = 1000
	dateLayout         = time.DateOnly
)

// The unique index that keeps live field labels unique in a tenant.
const fieldLabelIndex = "custom_fields_label_key"

// ListFields returns one page of the tenant's fields in the order they
// were made, and the cursor for the next page, "" on the last.
func (s *Service) ListFields(ctx context.Context, user auth.User, m tenants.Membership, cursor string, limit int) ([]Field, string, error) {
	if err := allowed(m, tenants.PersonRead); err != nil {
		return nil, "", err
	}
	after, err := decodeCursor(cursor)
	if err != nil {
		return nil, "", err
	}
	size := pageSize(limit)
	var (
		rows []contactsdb.CustomField
		next string
	)
	err = database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		var err error
		rows, err = contactsdb.New(tx).ListFields(ctx, contactsdb.ListFieldsParams{
			After: after, PageSize: int32(size) + 1, //nolint:gosec // size is at most MaxPageSize
		})
		if err != nil {
			return err
		}
		if len(rows) > size {
			rows = rows[:size]
			next = encodeCursor(rows[size-1].ID)
		}
		return nil
	})
	if err != nil {
		return nil, "", wrap("listing fields", err)
	}
	out := make([]Field, len(rows))
	for i, row := range rows {
		out[i] = toField(row)
	}
	return out, next, nil
}

// CreateField adds a field. A label the tenant already uses, ignoring
// case, is ErrFieldLabelTaken; a tenant with MaxFields fields gets
// ErrTooManyFields.
func (s *Service) CreateField(ctx context.Context, user auth.User, m tenants.Membership, in FieldInput) (Field, error) {
	if err := allowed(m, tenants.FieldManage); err != nil {
		return Field{}, err
	}
	label, err := cleanText("label", in.Label, 1, maxFieldLabelRunes)
	if err != nil {
		return Field{}, err
	}
	switch in.Kind {
	case "":
		return Field{}, required("kind")
	case FieldText, FieldNumber, FieldDate, FieldYesNo, FieldChoice:
	default:
		return Field{}, invalid("kind", "kind must be text, number, date, yes_no or choice.")
	}
	options, err := validOptions(in.Kind, in.Options)
	if err != nil {
		return Field{}, err
	}

	var out Field
	err = database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := contactsdb.New(tx)
		n, err := q.CountLiveFields(ctx)
		if err != nil {
			return err
		}
		if n >= MaxFields {
			return ErrTooManyFields
		}
		row, err := q.CreateField(ctx, contactsdb.CreateFieldParams{Label: label, Kind: string(in.Kind), Options: options})
		if uniqueViolationOf(err, fieldLabelIndex) {
			return ErrFieldLabelTaken
		}
		if err != nil {
			return err
		}
		out = toField(row)
		return audit.Record(ctx, tx, audit.Event{
			TenantID: m.Tenant.ID, ActorUserID: user.ID,
			Action: "field.created", EntityType: "custom_field", EntityID: row.ID,
			Metadata: map[string]any{"kind": in.Kind},
		})
	})
	if err != nil {
		return Field{}, wrap("adding a field", err)
	}
	return out, nil
}

// UpdateField renames a field or changes its choices. A choice may be
// added, reordered or, if nobody has it, removed: removing one somebody
// has is ErrOptionInUse.
func (s *Service) UpdateField(ctx context.Context, user auth.User, m tenants.Membership, id uuid.UUID, c FieldChange) (Field, error) {
	if err := allowed(m, tenants.FieldManage); err != nil {
		return Field{}, err
	}
	if c.Label == nil && c.Options == nil {
		return Field{}, &InvalidError{Field: "label", Required: true, Message: "Send label, options, or both."}
	}
	if c.Label != nil {
		label, err := cleanText("label", *c.Label, 1, maxFieldLabelRunes)
		if err != nil {
			return Field{}, err
		}
		c.Label = &label
	}

	var out Field
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := contactsdb.New(tx)
		current, err := q.GetFieldForUpdate(ctx, id)
		if err != nil {
			return notFoundIfNoRows(err)
		}
		label, options := current.Label, current.Options
		var changed []string
		if c.Label != nil && *c.Label != current.Label {
			label = *c.Label
			changed = append(changed, "label")
		}
		if c.Options != nil {
			if options, err = validOptions(FieldKind(current.Kind), *c.Options); err != nil {
				return err
			}
			if removed := missing(current.Options, options); len(removed) > 0 {
				n, err := q.CountValuesAmong(ctx, contactsdb.CountValuesAmongParams{FieldID: id, Choices: removed})
				if err != nil {
					return err
				}
				if n > 0 {
					return ErrOptionInUse
				}
			}
			if !slices.Equal(options, current.Options) {
				changed = append(changed, "options")
			}
		}
		if len(changed) == 0 {
			out = toField(current)
			return nil
		}
		row, err := q.UpdateField(ctx, contactsdb.UpdateFieldParams{ID: id, Label: label, Options: options})
		if uniqueViolationOf(err, fieldLabelIndex) {
			return ErrFieldLabelTaken
		}
		if err != nil {
			return err
		}
		out = toField(row)
		return audit.Record(ctx, tx, audit.Event{
			TenantID: m.Tenant.ID, ActorUserID: user.ID,
			Action: "field.updated", EntityType: "custom_field", EntityID: id,
			Metadata: map[string]any{"changed": changed},
		})
	})
	if err != nil {
		return Field{}, wrap("changing a field", err)
	}
	return out, nil
}

// DeleteField deletes a field. Its values stay, hidden, and nothing is
// erased. Recorded in the audit log with the number of people who had a
// value.
func (s *Service) DeleteField(ctx context.Context, user auth.User, m tenants.Membership, id uuid.UUID) error {
	if err := allowed(m, tenants.FieldManage); err != nil {
		return err
	}
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := contactsdb.New(tx)
		if _, err := q.GetFieldForUpdate(ctx, id); err != nil {
			return notFoundIfNoRows(err)
		}
		values, err := q.CountValuesOf(ctx, id)
		if err != nil {
			return err
		}
		if _, err := q.DeleteField(ctx, id); err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.Event{
			TenantID: m.Tenant.ID, ActorUserID: user.ID,
			Action: "field.deleted", EntityType: "custom_field", EntityID: id,
			Metadata: map[string]any{"people": values},
		})
	})
	return wrap("deleting a field", err)
}

// setFieldValues checks values against their fields, which must be the
// tenant's live fields, and sets them on a person. The caller holds the
// person's lock.
func setFieldValues(ctx context.Context, q *contactsdb.Queries, personID uuid.UUID, values FieldValues) error {
	if len(values) == 0 {
		return nil
	}
	ids := make([]uuid.UUID, 0, len(values))
	for id := range values {
		ids = append(ids, id)
	}
	rows, err := q.ListFieldsByID(ctx, ids)
	if err != nil {
		return err
	}
	fields := make(map[uuid.UUID]contactsdb.CustomField, len(rows))
	for _, row := range rows {
		fields[row.ID] = row
	}
	for _, id := range ids {
		field, ok := fields[id]
		if !ok {
			return invalid("fields."+id.String(), "fields.%s is not one of this tenant's fields.", id)
		}
		value, err := validFieldValue("fields."+id.String(), FieldKind(field.Kind), field.Options, values[id])
		if err != nil {
			return err
		}
		if err := q.SetFieldValue(ctx, contactsdb.SetFieldValueParams{PersonID: personID, FieldID: id, Value: value}); err != nil {
			return err
		}
	}
	return nil
}

// validFieldValue checks one value against its field's kind and returns
// it as it is stored: nil to clear the value.
func validFieldValue(name string, kind FieldKind, options []string, raw json.RawMessage) ([]byte, error) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		return nil, nil
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, invalid(name, "%s is not a value.", name)
	}
	bad := func(what string) error { return invalid(name, "%s must be %s.", name, what) }

	switch kind {
	case FieldText:
		s, ok := v.(string)
		if !ok {
			return nil, bad("text")
		}
		s, err := cleanText(name, s, 0, maxTextValueRunes)
		if err != nil {
			return nil, err
		}
		if s == "" {
			return nil, nil
		}
		return json.Marshal(s)
	case FieldNumber:
		n, ok := v.(json.Number)
		if !ok {
			return nil, bad("a number")
		}
		f, err := n.Float64()
		if err != nil || math.IsInf(f, 0) || math.IsNaN(f) {
			return nil, bad("a number")
		}
		return []byte(n.String()), nil
	case FieldDate:
		s, ok := v.(string)
		if !ok {
			return nil, bad("a date, as YYYY-MM-DD")
		}
		d, err := time.Parse(dateLayout, s)
		if err != nil || d.Year() < 1800 || d.Year() > 2200 {
			return nil, bad("a date, as YYYY-MM-DD")
		}
		return json.Marshal(d.Format(dateLayout))
	case FieldYesNo:
		b, ok := v.(bool)
		if !ok {
			return nil, bad("true or false")
		}
		return json.Marshal(b)
	case FieldChoice:
		s, ok := v.(string)
		if !ok {
			return nil, bad("one of the field's options")
		}
		for _, option := range options {
			if strings.EqualFold(strings.TrimSpace(s), option) {
				return json.Marshal(option)
			}
		}
		return nil, bad("one of the field's options")
	default:
		return nil, fmt.Errorf("field kind %q", kind)
	}
}

// validOptions checks the choices of a field: one to maxOptions for a
// choice field, each different ignoring case, and none for any other kind.
func validOptions(kind FieldKind, options []string) ([]string, error) {
	if kind != FieldChoice {
		if len(options) > 0 {
			return nil, invalid("options", "Only a choice field has options.")
		}
		return []string{}, nil
	}
	if len(options) == 0 {
		return nil, required("options")
	}
	if len(options) > maxOptions {
		return nil, invalid("options", "A field can have at most %d options.", maxOptions)
	}
	out := make([]string, len(options))
	seen := make(map[string]bool, len(options))
	for i, option := range options {
		field := fmt.Sprintf("options[%d]", i)
		option, err := cleanText(field, option, 1, maxOptionRunes)
		if err != nil {
			return nil, err
		}
		key := strings.ToLower(option)
		if seen[key] {
			return nil, invalid(field, "%s repeats an option already in the list.", field)
		}
		seen[key] = true
		out[i] = option
	}
	return out, nil
}

// missing returns the strings of before that are not in after.
func missing(before, after []string) []string {
	keep := make(map[string]bool, len(after))
	for _, s := range after {
		keep[s] = true
	}
	var out []string
	for _, s := range before {
		if !keep[s] {
			out = append(out, s)
		}
	}
	return out
}

// fieldValuesOf returns each person's values in live fields, decoded.
func fieldValuesOf(ctx context.Context, q *contactsdb.Queries, ids []uuid.UUID) (map[uuid.UUID]map[uuid.UUID]any, error) {
	rows, err := q.ListFieldValuesOf(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID]map[uuid.UUID]any, len(ids))
	for _, row := range rows {
		dec := json.NewDecoder(bytes.NewReader(row.Value))
		dec.UseNumber()
		var v any
		if err := dec.Decode(&v); err != nil {
			return nil, fmt.Errorf("decoding a field value: %w", err)
		}
		if out[row.PersonID] == nil {
			out[row.PersonID] = map[uuid.UUID]any{}
		}
		out[row.PersonID][row.FieldID] = v
	}
	return out, nil
}

func toField(row contactsdb.CustomField) Field {
	options := row.Options
	if options == nil {
		options = []string{}
	}
	return Field{
		ID: row.ID, Label: row.Label, Kind: FieldKind(row.Kind), Options: options,
		CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt,
	}
}

// jsonValue encodes a decoded field value back to JSON, as stored.
func jsonValue(v any) ([]byte, error) {
	return json.Marshal(v)
}
