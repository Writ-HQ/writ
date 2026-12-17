package imports

import (
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
	"golang.org/x/text/encoding/charmap"

	"github.com/Writ-HQ/writ/api/internal/contacts"
	"github.com/Writ-HQ/writ/api/internal/oapi"
)

func TestDecode(t *testing.T) {
	if got := decode([]byte("\xef\xbb\xbfprénom,nom\n")); string(got) != "prénom,nom\n" {
		t.Errorf("a UTF-8 file with a byte order mark = %q", got)
	}
	latin, err := charmap.Windows1252.NewEncoder().Bytes([]byte("prénom;nom\nÉlise;Côté\n"))
	if err != nil {
		t.Fatal(err)
	}
	if got := decode(latin); string(got) != "prénom;nom\nÉlise;Côté\n" {
		t.Errorf("a Windows-1252 file = %q", got)
	}
}

func TestDelimiterAndParse(t *testing.T) {
	tests := map[string]rune{
		"first,last\nAlex,Moreau\n":                      ',',
		"prénom;nom;courriel\nÉlise;Côté;e@example.test": ';',
		"first\tlast\nAlex\tMoreau\n":                    '\t',
	}
	for file, want := range tests {
		if got := delimiterOf([]byte(file)); got != want {
			t.Errorf("delimiterOf(%q) = %q, want %q", file, got, want)
		}
	}
	header, rows, err := parse([]byte(" First , Last \n\nAlex,Moreau\n,\n\"Sam, Jr\",Okafor\n"), ',')
	if err != nil || len(header) != 2 || header[0] != "First" || len(rows) != 2 || rows[1][0] != "Sam, Jr" {
		t.Errorf("parse = %q, %q, %v", header, rows, err)
	}
	for file, want := range map[string]error{
		"":                  errEmptyFile,
		"first,last\n":      errNoRows,
		"first,last\n\n,\n": errNoRows,
		strings.Repeat("a,", MaxColumns) + "a\nx\n": errTooManyCols,
		"a\n" + strings.Repeat("x\n", MaxRows+1):    errTooManyRows,
	} {
		if _, _, err := parse([]byte(file), ','); !errors.Is(err, want) {
			t.Errorf("parse(%.20q...) = %v, want %v", file, err, want)
		}
	}
}

func TestSuggestions(t *testing.T) {
	tests := map[string]Target{
		"First name": TargetFirstName, "Prénom": TargetFirstName, "NOM": TargetLastName, "Last_Name": TargetLastName,
		"E-mail": TargetEmail, "Courriel": TargetEmail, "Téléphone": TargetPhone, "Cell": TargetPhone,
		"Langue": TargetLanguage, "Adresse": TargetLine1, "Apt": TargetLine2, "Ville": TargetCity,
		"Province": TargetRegion, "Code postal": TargetPostalCode, "Pays": TargetCountry, "Notes": "",
		// An export's further columns.
		"Email 2": TargetEmail, "Courriel 3": TargetEmail, "Téléphone 2": TargetPhone, "Address 2": TargetLine2,
		"Appartement": TargetLine2, "City 2": "", "Email consent": "",
	}
	for header, want := range tests {
		if got := suggest(header); got != want {
			t.Errorf("suggest(%q) = %q, want %q", header, got, want)
		}
	}
}

func TestRegionsAndLanguages(t *testing.T) {
	for in, want := range map[string]string{
		"Ontario": "ON", "québec": "QC", "Colombie-Britannique": "BC", "Île-du-Prince-Édouard": "PE",
		"ON": "ON", "Somewhere": "Somewhere",
	} {
		if got := region(in); got != want {
			t.Errorf("region(%q) = %q, want %q", in, got, want)
		}
	}
	for in, want := range map[string]contacts.Language{
		"": contacts.LanguageUnknown, "English": contacts.LanguageEnglish, "anglais": contacts.LanguageEnglish,
		"FR": contacts.LanguageFrench, "Français": contacts.LanguageFrench, "f": contacts.LanguageFrench,
	} {
		if got, ok := language(in); !ok || got != want {
			t.Errorf("language(%q) = %q, %v; want %q", in, got, ok, want)
		}
	}
	if _, ok := language("Deutsch"); ok {
		t.Error("an unknown language was accepted")
	}
}

func TestOfficeExportMarker(t *testing.T) {
	if !isOfficeExport([]byte(OfficeExportMarker+"\nfirst,last\n")) || !isOfficeExport([]byte("  "+OfficeExportMarker+"\n")) {
		t.Error("the marker was not seen")
	}
	if isOfficeExport([]byte("first,last\n# Writ office export\n")) {
		t.Error("the marker counts only on the first line")
	}
	// The marker line goes, even after a spreadsheet program added
	// delimiters to it; other files are left as they are.
	for in, want := range map[string]string{
		OfficeExportMarker + "\nfirst,last\nAlex,Moreau\n": "first,last\nAlex,Moreau\n",
		OfficeExportMarker + ",,,\r\nfirst,last\r\n":       "first,last\r\n",
		"first,last\n" + OfficeExportMarker + "\n":         "first,last\n" + OfficeExportMarker + "\n",
		OfficeExportMarker: "",
	} {
		if got := string(withoutMarker([]byte(in))); got != want {
			t.Errorf("withoutMarker(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestCellUndoesAnExportsApostrophe(t *testing.T) {
	row := []string{"'+16135550101", " '=1+1 ", "'tis", "'", "Alex"}
	for i, want := range []string{"+16135550101", "=1+1", "'tis", "'", "Alex"} {
		if got := cell(row, i); got != want {
			t.Errorf("cell %d = %q, want %q", i, got, want)
		}
	}
}

func TestValidMapping(t *testing.T) {
	field := uuid.New()
	ok := []ColumnMapping{
		{Column: 0, Target: TargetFirstName}, {Column: 1, Target: TargetEmail}, {Column: 2, Target: TargetEmail},
		{Column: 3, Target: TargetField, FieldID: field}, {Column: 4, Target: TargetIgnore},
	}
	if err := validMapping(ok, 5); err != nil {
		t.Errorf("validMapping = %v", err)
	}
	tests := []struct {
		mapping []ColumnMapping
		field   string
	}{
		{nil, "mapping"},
		{[]ColumnMapping{{Column: 5, Target: TargetFirstName}}, "mapping[0].column"},
		{[]ColumnMapping{{Column: 0, Target: TargetFirstName}, {Column: 0, Target: TargetLastName}}, "mapping[1].column"},
		{[]ColumnMapping{{Column: 0, Target: TargetFirstName}, {Column: 1, Target: TargetFirstName}}, "mapping[1].target"},
		{[]ColumnMapping{{Column: 0, Target: "shoe_size"}}, "mapping[0].target"},
		{[]ColumnMapping{{Column: 0, Target: TargetEmail}, {Column: 1, Target: TargetField}}, "mapping[1].field_id"},
		{[]ColumnMapping{{Column: 0, Target: TargetEmail, FieldID: field}}, "mapping[0].field_id"},
		{[]ColumnMapping{{Column: 0, Target: TargetCity}}, "mapping"},
	}
	for _, tt := range tests {
		err := validMapping(tt.mapping, 5)
		var invalidErr *InvalidError
		if !errors.As(err, &invalidErr) || invalidErr.Field != tt.field {
			t.Errorf("validMapping(%+v) = %v, want an error on %s", tt.mapping, err, tt.field)
		}
	}
}

func TestRowInput(t *testing.T) {
	mapping := []ColumnMapping{
		{Column: 0, Target: TargetFirstName}, {Column: 1, Target: TargetEmail}, {Column: 2, Target: TargetEmail},
		{Column: 3, Target: TargetLanguage}, {Column: 4, Target: TargetLine1}, {Column: 5, Target: TargetCity},
		{Column: 6, Target: TargetRegion},
	}
	in, _, _, p := rowInput([]string{" Élise ", "e@example.test", "", "Français", "1 Example St", "Gatineau", "Québec"}, mapping)
	if p != nil || in.FirstName != "Élise" || len(in.Emails) != 1 || in.Language != contacts.LanguageFrench ||
		in.Address == nil || in.Address.Region != "QC" {
		t.Errorf("rowInput = %+v, %+v", in, p)
	}
	// No address cells, no address; a short row is padded.
	if in, _, _, p := rowInput([]string{"Sam"}, mapping); p != nil || in.Address != nil || in.FirstName != "Sam" {
		t.Errorf("short row = %+v, %+v", in, p)
	}
	if _, _, _, p := rowInput([]string{"Sam", "", "", "Klingon"}, mapping); p == nil || p.Target != "language" {
		t.Errorf("an unknown language = %+v", p)
	}
	for field, want := range map[string]string{"emails[1]": "email", "phones[0].number": "phone", "address.postal_code": "postal_code", "first_name": "first_name"} {
		if got := targetOf(field); got != want {
			t.Errorf("targetOf(%q) = %q, want %q", field, got, want)
		}
	}
}

func TestEnumsMatchTheContract(t *testing.T) {
	for _, s := range []Status{StatusUploaded, StatusChecked, StatusCommitting, StatusCommitted, StatusUndone, StatusFailed} {
		switch oapi.ImportStatus(s) {
		case oapi.ImportStatusUploaded, oapi.ImportStatusChecked, oapi.ImportStatusCommitting, oapi.ImportStatusCommitted,
			oapi.ImportStatusUndone, oapi.ImportStatusFailed:
		default:
			t.Errorf("status %s is not in the contract", s)
		}
	}
	targets := []Target{TargetFirstName, TargetLastName, TargetEmail, TargetPhone, TargetLanguage, TargetLine1, TargetLine2,
		TargetCity, TargetRegion, TargetPostalCode, TargetCountry, TargetField, TargetIgnore}
	contract := map[oapi.ImportTarget]bool{
		oapi.ImportTargetFirstName: true, oapi.ImportTargetLastName: true, oapi.ImportTargetEmail: true, oapi.ImportTargetPhone: true,
		oapi.ImportTargetLanguage: true, oapi.ImportTargetLine1: true, oapi.ImportTargetLine2: true, oapi.ImportTargetCity: true,
		oapi.ImportTargetRegion: true, oapi.ImportTargetPostalCode: true, oapi.ImportTargetCountry: true, oapi.ImportTargetField: true,
		oapi.ImportTargetIgnore: true,
	}
	if len(targets) != len(contract) {
		t.Errorf("%d targets here, %d in the contract", len(targets), len(contract))
	}
	for _, target := range targets {
		if !contract[oapi.ImportTarget(target)] {
			t.Errorf("target %s is not in the contract", target)
		}
	}
	for _, d := range []OnDuplicate{DuplicateSkip, DuplicateCreate} {
		if d != OnDuplicate(oapi.Skip) && d != OnDuplicate(oapi.Create) {
			t.Errorf("on_duplicate %s is not in the contract", d)
		}
	}
	if (CommitArgs{}).Kind() != "import.commit" || (CommitArgs{}).InsertOpts().MaxAttempts != 3 {
		t.Error("the commit job's kind or attempts changed")
	}
}
