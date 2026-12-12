package exports

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/Writ-HQ/writ/api/internal/contacts"
	"github.com/Writ-HQ/writ/api/internal/imports"
	"github.com/Writ-HQ/writ/api/internal/memberships"
)

// errTooLarge means the file would be larger than MaxFileBytes.
var errTooLarge = errors.New("exports: the file would be too large")

// words are the column headings and the words in cells, in one language.
// The headings are ones an import recognises, so that an exported file
// imports again with its columns already matched.
type words struct {
	firstName, lastName, email, phone, language string
	line1, line2, city, region, postalCode      string
	country, tags, organisations                string
	consent                                     map[contacts.Channel]string
	yes, no, english, french                    string
	// memberships heads the column of a workspace with the nonprofit
	// pack; status words each membership's, and lastDay its last day.
	memberships, lastDay string
	status               map[memberships.Status]string
	// riding heads the column of the riding each household is in, where
	// Writ has electoral boundaries (decision 0075).
	riding string
}

var vocabulary = map[string]words{
	"en": {
		firstName: "First name", lastName: "Last name", email: "Email", phone: "Phone", language: "Language",
		line1: "Address", line2: "Address 2", city: "City", region: "Province", postalCode: "Postal code",
		country: "Country", tags: "Tags", organisations: "Organisations",
		consent: map[contacts.Channel]string{
			contacts.ChannelEmail: "Email consent", contacts.ChannelSMS: "Text message consent",
			contacts.ChannelPhone: "Phone consent", contacts.ChannelMail: "Mail consent",
		},
		yes: "Yes", no: "No", english: "English", french: "French",
		memberships: "Memberships", lastDay: "last day", riding: "Riding",
		status: map[memberships.Status]string{
			memberships.Pending: "Pending", memberships.Active: "Active", memberships.Ending: "Ending soon",
			memberships.Lapsed: "Lapsed", memberships.Cancelled: "Cancelled",
		},
	},
	"fr": {
		firstName: "Prénom", lastName: "Nom", email: "Courriel", phone: "Téléphone", language: "Langue",
		line1: "Adresse", line2: "Appartement", city: "Ville", region: "Province", postalCode: "Code postal",
		country: "Pays", tags: "Étiquettes", organisations: "Organisations",
		consent: map[contacts.Channel]string{
			contacts.ChannelEmail: "Consentement courriel", contacts.ChannelSMS: "Consentement texto",
			contacts.ChannelPhone: "Consentement téléphone", contacts.ChannelMail: "Consentement courrier",
		},
		yes: "Oui", no: "Non", english: "Anglais", french: "Français",
		memberships: "Adhésions", lastDay: "dernier jour", riding: "Circonscription",
		status: map[memberships.Status]string{
			memberships.Pending: "En attente", memberships.Active: "Active", memberships.Ending: "Prend fin bientôt",
			memberships.Lapsed: "Échue", memberships.Cancelled: "Annulée",
		},
	},
}

// sheet collects people and writes them as a CSV file. Email addresses
// and phone numbers get as many columns as the person with the most
// needs, so the file is collected whole before it is written.
//
// The file holds no times, so no time zone applies to it: consent is yes
// or no, and a date field is the calendar day entered (YYYY-MM-DD), never
// moved by a zone. A column with a time, if one is ever added, is written
// on the tenant's clock (tenants.Tenant.Location; decision 0030).
type sheet struct {
	w        words
	language string
	fields   []contacts.FieldDef
	// held, when set, gives a batch's memberships, written in a column of
	// their own (decision 0062); nil for a workspace without them.
	held func([]uuid.UUID) (map[uuid.UUID][]memberships.Exported, error)
	// ridings, when set, gives the riding of a batch's households, in
	// English and French (geo.RidingNames); nil where Writ has no
	// boundaries, and the file has no Riding column.
	ridings func(households []uuid.UUID) (map[uuid.UUID][2]string, error)
	rows    []sheetRow
	// size is roughly how many bytes the file will take.
	size      int
	maxEmails int
	maxPhones int
	limit     int
}

// sheetRow is one person: the cells before the email addresses, the
// addresses, the phone numbers, and the cells after them.
type sheetRow struct {
	names  []string
	emails []string
	phones []string
	rest   []string
}

func newSheet(language string, fields []contacts.FieldDef, limit int) *sheet {
	return &sheet{w: vocabulary[language], language: language, fields: fields, maxEmails: 1, maxPhones: 1, limit: limit}
}

// add takes a batch of people. It fails with errTooLarge once the file
// would pass the sheet's limit.
func (s *sheet) add(people []contacts.Person) error {
	var held map[uuid.UUID][]memberships.Exported
	if s.held != nil {
		ids := make([]uuid.UUID, len(people))
		for i, p := range people {
			ids[i] = p.ID
		}
		var err error
		if held, err = s.held(ids); err != nil {
			return err
		}
	}
	var ridings map[uuid.UUID][2]string
	if s.ridings != nil {
		var households []uuid.UUID
		for _, p := range people {
			if p.Household != nil {
				households = append(households, p.Household.ID)
			}
		}
		var err error
		if ridings, err = s.ridings(households); err != nil {
			return err
		}
	}
	for _, p := range people {
		r := sheetRow{names: []string{p.FirstName, p.LastName}, emails: p.Emails}
		for _, phone := range p.Phones {
			r.phones = append(r.phones, phone.Number)
		}
		var a contacts.Address
		if p.Household != nil {
			a = p.Household.Address
		}
		tags := make([]string, len(p.Tags))
		for i, t := range p.Tags {
			tags[i] = t.Name
		}
		orgs := make([]string, len(p.Organisations))
		for i, o := range p.Organisations {
			orgs[i] = o.OrganisationName
			if o.Role != "" {
				orgs[i] += " (" + o.Role + ")"
			}
		}
		r.rest = []string{s.languageText(p.Language), a.Line1, a.Line2, a.City, a.Region, a.PostalCode, a.Country}
		if s.ridings != nil {
			name := ""
			if p.Household != nil {
				names := ridings[p.Household.ID]
				name = names[0]
				if s.language == "fr" {
					name = names[1]
				}
			}
			r.rest = append(r.rest, name)
		}
		r.rest = append(r.rest, strings.Join(tags, "; "), strings.Join(orgs, "; "))
		if s.held != nil {
			r.rest = append(r.rest, s.membershipsText(held[p.ID]))
		}
		for _, c := range contacts.Channels {
			r.rest = append(r.rest, s.consentText(p.Consent[c]))
		}
		for _, f := range s.fields {
			r.rest = append(r.rest, s.fieldText(p.Fields[f.ID]))
		}
		s.maxEmails = max(s.maxEmails, len(r.emails))
		s.maxPhones = max(s.maxPhones, len(r.phones))
		for _, cells := range [][]string{r.names, r.emails, r.phones, r.rest} {
			for _, c := range cells {
				s.size += len(c) + 1
			}
		}
		if s.size > s.limit {
			return errTooLarge
		}
		s.rows = append(s.rows, r)
	}
	return nil
}

// bytes writes the file: a byte order mark, so that spreadsheet programs
// read the accents as UTF-8; for an office, the marker line that campaign
// imports refuse (decision 0008); the headings; and a row per person.
func (s *sheet) bytes(office bool) ([]byte, error) {
	var buf bytes.Buffer
	buf.WriteString("\xef\xbb\xbf")
	if office {
		buf.WriteString(imports.OfficeExportMarker + "\n")
	}
	out := csv.NewWriter(&buf)
	if err := out.Write(s.header()); err != nil {
		return nil, err
	}
	record := make([]string, 0, len(s.header()))
	for _, r := range s.rows {
		record = record[:0]
		record = append(record, r.names...)
		record = append(record, padded(r.emails, s.maxEmails)...)
		record = append(record, padded(r.phones, s.maxPhones)...)
		record = append(record, r.rest...)
		for i := range record {
			record[i] = safe(record[i])
		}
		if err := out.Write(record); err != nil {
			return nil, err
		}
	}
	out.Flush()
	if err := out.Error(); err != nil {
		return nil, err
	}
	if buf.Len() > s.limit {
		return nil, errTooLarge
	}
	return buf.Bytes(), nil
}

func (s *sheet) header() []string {
	w := s.w
	h := []string{w.firstName, w.lastName}
	h = append(h, numbered(w.email, s.maxEmails)...)
	h = append(h, numbered(w.phone, s.maxPhones)...)
	h = append(h, w.language, w.line1, w.line2, w.city, w.region, w.postalCode, w.country)
	if s.ridings != nil {
		h = append(h, w.riding)
	}
	h = append(h, w.tags, w.organisations)
	if s.held != nil {
		h = append(h, w.memberships)
	}
	for _, c := range contacts.Channels {
		h = append(h, w.consent[c])
	}
	for _, f := range s.fields {
		h = append(h, f.Label)
	}
	for i := range h {
		h[i] = safe(h[i])
	}
	return h
}

func (s *sheet) languageText(l contacts.Language) string {
	switch l {
	case contacts.LanguageEnglish:
		return s.w.english
	case contacts.LanguageFrench:
		return s.w.french
	default:
		return ""
	}
}

// membershipsText is a person's memberships: the type's name, its status
// and its last day, as "Annual (Active, last day 2031-06-14)".
func (s *sheet) membershipsText(held []memberships.Exported) string {
	out := make([]string, len(held))
	for i, m := range held {
		out[i] = m.Name(s.language) + " (" + s.w.status[m.Status]
		if m.EndsOn != nil {
			out[i] += ", " + s.w.lastDay + " " + m.EndsOn.Format(time.DateOnly)
		}
		out[i] += ")"
	}
	return strings.Join(out, "; ")
}

// consentText is yes for opted in, no for opted out, and nothing for not
// asked.
func (s *sheet) consentText(status contacts.ConsentStatus) string {
	switch status {
	case contacts.OptedIn:
		return s.w.yes
	case contacts.OptedOut:
		return s.w.no
	default:
		return ""
	}
}

// fieldText writes a custom field's value as an import reads it back.
func (s *sheet) fieldText(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case bool:
		if x {
			return s.w.yes
		}
		return s.w.no
	case json.Number:
		return x.String()
	case string:
		return x
	default:
		return fmt.Sprint(x)
	}
}

// numbered is the headings of n columns of one kind: "Email", "Email 2"
// and so on.
func numbered(heading string, n int) []string {
	out := []string{heading}
	for i := 2; i <= n; i++ {
		out = append(out, fmt.Sprintf("%s %d", heading, i))
	}
	return out
}

func padded(cells []string, n int) []string {
	out := make([]string, n)
	copy(out, cells)
	return out
}

// safe keeps a spreadsheet program from reading a cell as a formula: a
// cell starting with one of = + - @, a tab or a carriage return gets an
// apostrophe in front, which spreadsheets hide and imports remove. Phone
// numbers, which start with +, stay text this way.
func safe(cell string) string {
	if cell != "" && strings.ContainsRune("=+-@\t\r", rune(cell[0])) {
		return "'" + cell
	}
	return cell
}
