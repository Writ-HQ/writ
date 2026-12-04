package imports

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/contacts"
	"github.com/Writ-HQ/writ/api/internal/files"
	"github.com/Writ-HQ/writ/api/internal/imports/importsdb"
)

// readPerson is a row that can be imported.
type readPerson struct {
	row       int
	person    contacts.CheckedPerson
	duplicate bool
	// erased: one of the row's addresses or numbers belonged to someone
	// erased on request and belongs to no one live now. It is never
	// imported, whatever on_duplicate says.
	erased bool
}

type readResult struct {
	CheckResult
}

// read reads every row of an import with a mapping, exactly as the check
// and the commit both do: each row is checked as a person, and those that
// pass are matched against the people already known and the rows before
// them.
func read(ctx context.Context, tx pgx.Tx, key contacts.ErasureKey, row importsdb.Import, data []byte, mapping []ColumnMapping) (readResult, []readPerson, error) {
	delimiter := []rune(row.Delimiter)[0]
	_, rows, err := parse(data, delimiter)
	if err != nil {
		return readResult{}, nil, err
	}
	var fieldIDs []uuid.UUID
	for _, c := range mapping {
		if c.Target == TargetField {
			fieldIDs = append(fieldIDs, c.FieldID)
		}
	}
	defs, err := contacts.FieldDefs(ctx, tx, fieldIDs)
	if err != nil {
		return readResult{}, nil, err
	}
	for i, c := range mapping {
		if c.Target == TargetField {
			if _, ok := defs[c.FieldID]; !ok {
				return readResult{}, nil, invalid(fmt.Sprintf("mapping[%d].field_id", i), "mapping[%d].field_id is not one of this tenant's fields.", i)
			}
		}
	}

	result := readResult{CheckResult{Problems: []Problem{}, Preview: []PreviewRow{}}}
	problem := func(p Problem) {
		result.Errors++
		if len(result.Problems) < MaxProblems {
			result.Problems = append(result.Problems, p)
		}
	}
	var people []readPerson
	for i, r := range rows {
		number := i + 1
		in, p := rowInput(r, mapping)
		if p != nil {
			p.Row = number
			problem(*p)
			continue
		}
		checked, err := contacts.CheckPerson(in)
		if err != nil {
			var invalidErr *contacts.InvalidError
			if !errors.As(err, &invalidErr) {
				return readResult{}, nil, err
			}
			problem(Problem{Row: number, Target: targetOf(invalidErr.Field), Message: invalidErr.Message})
			continue
		}
		var fieldProblem *Problem
		for _, c := range mapping {
			if c.Target != TargetField {
				continue
			}
			value, err := contacts.ParseFieldText(defs[c.FieldID], fmt.Sprintf("Column %d", c.Column+1), cell(r, c.Column))
			if err != nil {
				var invalidErr *contacts.InvalidError
				if !errors.As(err, &invalidErr) {
					return readResult{}, nil, err
				}
				fieldProblem = &Problem{Row: number, Target: string(TargetField), Message: invalidErr.Message}
				break
			}
			if value != nil {
				checked.SetField(c.FieldID, value)
			}
		}
		if fieldProblem != nil {
			problem(*fieldProblem)
			continue
		}
		people = append(people, readPerson{row: number, person: checked})
	}

	// Duplicates: someone already known with an address or number of the
	// row, or an earlier row with one.
	var emails, numbers []string
	for _, p := range people {
		emails = append(emails, p.person.Emails()...)
		for _, ph := range p.person.Phones() {
			numbers = append(numbers, ph.Number)
		}
	}
	byEmail, byPhone, err := contacts.MatchExisting(ctx, tx, emails, numbers)
	if err != nil {
		return readResult{}, nil, err
	}
	erasedEmails, erasedNumbers, err := contacts.MatchErased(ctx, tx, key, row.TenantID, emails, numbers)
	if err != nil {
		return readResult{}, nil, err
	}
	// A row is erased if any one of its values is erased: it matches a
	// fingerprint and no live person has it (decision 0021). Values are
	// judged one by one, not the row as a whole, so that a value the
	// erased person shared with someone live (a household's landline)
	// neither keeps the row in nor blocks the live person: a row of the
	// live person's own details is an ordinary duplicate, while a row
	// carrying any of the erased person's own details is never imported,
	// even with on_duplicate create. An import never changes a live
	// person, so skipping such a row takes nothing from them.
	seenEmail, seenPhone := map[string]bool{}, map[string]bool{}
	for i := range people {
		p := &people[i]
		erased := false
		for _, e := range p.person.Emails() {
			k := strings.ToLower(e)
			_, live := byEmail[k]
			erased = erased || (erasedEmails[k] && !live)
			if live || seenEmail[k] {
				p.duplicate = true
			}
			seenEmail[k] = true
		}
		for _, ph := range p.person.Phones() {
			_, live := byPhone[ph.Number]
			erased = erased || (erasedNumbers[ph.Number] && !live)
			if live || seenPhone[ph.Number] {
				p.duplicate = true
			}
			seenPhone[ph.Number] = true
		}
		if erased {
			p.erased, p.duplicate = true, false
			result.Erased++
			// Their names are not shown again, not even in the preview.
			continue
		}
		result.OK++
		if p.duplicate {
			result.Duplicates++
		}
		if len(result.Preview) < PreviewRows {
			result.Preview = append(result.Preview, preview(*p))
		}
	}
	return result, people, nil
}

// rowInput builds a person from a row. A problem is returned for a cell
// that cannot be read at all, such as an unknown language.
func rowInput(r []string, mapping []ColumnMapping) (contacts.PersonInput, *Problem) {
	var (
		in      contacts.PersonInput
		a       contacts.Address
		address bool
	)
	for _, c := range mapping {
		v := cell(r, c.Column)
		switch c.Target {
		case TargetFirstName:
			in.FirstName = v
		case TargetLastName:
			in.LastName = v
		case TargetEmail:
			if v != "" {
				in.Emails = append(in.Emails, v)
			}
		case TargetPhone:
			if v != "" {
				in.Phones = append(in.Phones, contacts.PhoneInput{Number: v})
			}
		case TargetLanguage:
			l, ok := language(v)
			if !ok {
				return in, &Problem{Target: string(TargetLanguage), Message: "language must be English or French, or empty."}
			}
			in.Language = l
		case TargetLine1:
			a.Line1, address = v, address || v != ""
		case TargetLine2:
			a.Line2, address = v, address || v != ""
		case TargetCity:
			a.City, address = v, address || v != ""
		case TargetRegion:
			a.Region, address = region(v), address || v != ""
		case TargetPostalCode:
			a.PostalCode, address = v, address || v != ""
		case TargetCountry:
			a.Country = v
		}
	}
	if address {
		in.Address = &a
	}
	return in, nil
}

// validMapping checks a mapping against a file of n columns: each column
// once, each target known, the one-of targets once, fields with an id,
// and at least something a person can be known by.
func validMapping(mapping []ColumnMapping, n int) error {
	if len(mapping) == 0 {
		return &InvalidError{Field: "mapping", Required: true, Message: "mapping is required."}
	}
	columns, targets, fields := map[int]bool{}, map[Target]bool{}, map[uuid.UUID]bool{}
	identifies := false
	for i, c := range mapping {
		name := fmt.Sprintf("mapping[%d]", i)
		if c.Column < 0 || c.Column >= n {
			return invalid(name+".column", "%s.column is not a column of the file.", name)
		}
		if columns[c.Column] {
			return invalid(name+".column", "%s.column is mapped twice.", name)
		}
		columns[c.Column] = true
		switch c.Target {
		case TargetEmail, TargetPhone, TargetIgnore:
		case TargetField:
			if c.FieldID == uuid.Nil {
				return &InvalidError{Field: name + ".field_id", Required: true, Message: name + ".field_id is required for a field."}
			}
			if fields[c.FieldID] {
				return invalid(name+".field_id", "%s.field_id is mapped twice.", name)
			}
			fields[c.FieldID] = true
		case TargetFirstName, TargetLastName, TargetLanguage, TargetLine1, TargetLine2, TargetCity, TargetRegion,
			TargetPostalCode, TargetCountry:
			if targets[c.Target] {
				return invalid(name+".target", "%s.target is used by another column.", name)
			}
			targets[c.Target] = true
		default:
			return invalid(name+".target", "%s.target is not something a column can hold.", name)
		}
		if c.Target != TargetField && c.FieldID != uuid.Nil {
			return invalid(name+".field_id", "%s.field_id is only for a field.", name)
		}
		switch c.Target {
		case TargetFirstName, TargetLastName, TargetEmail, TargetPhone:
			identifies = true
		}
	}
	if !identifies {
		return invalid("mapping", "Map at least a column of names, email addresses or phone numbers.")
	}
	return nil
}

// targetOf names the kind of column a contacts field came from.
func targetOf(field string) string {
	switch {
	case strings.HasPrefix(field, "emails"):
		return string(TargetEmail)
	case strings.HasPrefix(field, "phones"):
		return string(TargetPhone)
	case strings.HasPrefix(field, "address."):
		return strings.TrimPrefix(field, "address.")
	default:
		return field
	}
}

func preview(p readPerson) PreviewRow {
	first, last := p.person.Names()
	phones := make([]string, 0, len(p.person.Phones()))
	for _, ph := range p.person.Phones() {
		phones = append(phones, ph.Number)
	}
	lang := string(p.person.Language())
	if lang == "" {
		lang = "unknown"
	}
	emails := p.person.Emails()
	if emails == nil {
		emails = []string{}
	}
	return PreviewRow{
		Row: p.row, FirstName: first, LastName: last, Emails: emails, Phones: phones, Language: lang, City: p.person.City(),
	}
}

func toImport(row importsdb.Import) (Import, error) {
	out := Import{
		ID: row.ID, Status: Status(row.Status), RowCount: int(row.RowCount), CreatedBy: row.CreatedBy,
		CommittedAt: row.CommittedAt, UndoneAt: row.UndoneAt, CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt,
	}
	if err := json.Unmarshal(row.Columns, &out.Columns); err != nil {
		return Import{}, err
	}
	if row.Mapping != nil {
		if err := json.Unmarshal(row.Mapping, &out.Mapping); err != nil {
			return Import{}, err
		}
	}
	if row.Options != nil {
		out.Options = &Options{}
		if err := json.Unmarshal(row.Options, out.Options); err != nil {
			return Import{}, err
		}
	}
	if row.CheckResult != nil {
		out.Check = &CheckResult{}
		if err := json.Unmarshal(row.CheckResult, out.Check); err != nil {
			return Import{}, err
		}
	}
	if row.CreatedCount.Valid {
		n := int(row.CreatedCount.Int32)
		out.Created = &n
	}
	if row.SkippedCount.Valid {
		n := int(row.SkippedCount.Int32)
		out.Skipped = &n
	}
	if row.UndoneCount.Valid {
		n := int(row.UndoneCount.Int32)
		out.Undone = &n
	}
	return out, nil
}

// A cursor is the id of the last import on the previous page.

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

// errNoFile means an import that should have its file has none: the row
// says uploaded or checked but the store has nothing under its key.
var errNoFile = errors.New("imports: the uploaded file is missing")

// fileOf reads an import's uploaded file from the store.
func fileOf(ctx context.Context, store files.Store, row importsdb.Import) ([]byte, error) {
	if row.FileKey == nil {
		return nil, errNoFile
	}
	data, err := store.Get(ctx, *row.FileKey)
	if errors.Is(err, files.ErrNotFound) {
		return nil, errNoFile
	}
	return data, err
}
