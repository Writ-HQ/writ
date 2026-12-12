package exports

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/riverqueue/river"

	"github.com/Writ-HQ/writ/api/internal/contacts"
	"github.com/Writ-HQ/writ/api/internal/exports/exportsdb"
	"github.com/Writ-HQ/writ/api/internal/imports"
	"github.com/Writ-HQ/writ/api/internal/memberships"
	"github.com/Writ-HQ/writ/api/internal/oapi"
)

// read parses a written file back, without its byte order mark and
// marker line.
func read(t *testing.T, file []byte) [][]string {
	t.Helper()
	if !bytes.HasPrefix(file, []byte("\xef\xbb\xbf")) {
		t.Fatal("the file has no byte order mark")
	}
	file = bytes.TrimPrefix(file, []byte("\xef\xbb\xbf"))
	file = bytes.TrimPrefix(file, []byte(imports.OfficeExportMarker+"\n"))
	records, err := csv.NewReader(bytes.NewReader(file)).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	return records
}

func TestSheet(t *testing.T) {
	ward, member := uuid.New(), uuid.New()
	fields := []contacts.FieldDef{
		{ID: ward, Label: "Ward", Kind: contacts.FieldText},
		{ID: member, Label: "Member", Kind: contacts.FieldYesNo},
	}
	people := []contacts.Person{
		{
			FirstName: "Élise", LastName: "Côté", Language: contacts.LanguageFrench,
			Emails: []string{"elise@example.test", "e.cote@example.test"},
			Phones: []contacts.Phone{{Number: "+16135550101", Kind: contacts.PhoneMobile}},
			Household: &contacts.Household{Address: contacts.Address{
				Line1: "1 Example St", City: "Gatineau", Region: "QC", PostalCode: "J8X 0A1", Country: "CA",
			}},
			Tags:    []contacts.TagRef{{Name: "Housing"}, {Name: "Transit"}},
			Consent: contacts.Consent{contacts.ChannelEmail: contacts.OptedIn, contacts.ChannelSMS: contacts.OptedOut},
			Fields:  map[uuid.UUID]any{ward: "=1+1", member: true},
			Organisations: []contacts.PersonOrganisation{
				{OrganisationName: "Example Food Bank", Role: "Treasurer"}, {OrganisationName: "=Example School"},
			},
		},
		{FirstName: "Sam", LastName: "Okafor", Consent: contacts.Consent{}},
	}

	s := newSheet("en", fields, MaxFileBytes)
	if err := s.add(people); err != nil {
		t.Fatal(err)
	}
	file, err := s.bytes(false)
	if err != nil {
		t.Fatal(err)
	}
	records := read(t, file)
	wantHeader := []string{"First name", "Last name", "Email", "Email 2", "Phone", "Language", "Address", "Address 2",
		"City", "Province", "Postal code", "Country", "Tags", "Organisations", "Email consent", "Text message consent", "Phone consent",
		"Mail consent", "Ward", "Member"}
	if strings.Join(records[0], "|") != strings.Join(wantHeader, "|") {
		t.Errorf("header = %q", records[0])
	}
	wantElise := []string{"Élise", "Côté", "elise@example.test", "e.cote@example.test", "'+16135550101", "French",
		"1 Example St", "", "Gatineau", "QC", "J8X 0A1", "CA", "Housing; Transit", "Example Food Bank (Treasurer); =Example School",
		"Yes", "No", "", "", "'=1+1", "Yes"}
	if strings.Join(records[1], "|") != strings.Join(wantElise, "|") {
		t.Errorf("row 1 = %q", records[1])
	}
	if len(records) != 3 || len(records[2]) != len(wantHeader) || records[2][0] != "Sam" || records[2][3] != "" {
		t.Errorf("row 2 = %q", records[2])
	}
	if bytes.Contains(file, []byte(imports.OfficeExportMarker)) {
		t.Error("a file that is not an office's has the marker")
	}

	// In French, with the marker.
	s = newSheet("fr", fields, MaxFileBytes)
	if err := s.add(people[:1]); err != nil {
		t.Fatal(err)
	}
	file, err = s.bytes(true)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(file, []byte("\xef\xbb\xbf"+imports.OfficeExportMarker+"\n")) {
		t.Errorf("an office's file starts %q", file[:40])
	}
	records = read(t, file)
	if records[0][0] != "Prénom" || records[0][2] != "Courriel" || records[0][3] != "Courriel 2" ||
		records[0][13] != "Organisations" || records[0][14] != "Consentement courriel" || records[1][5] != "Français" ||
		records[1][14] != "Oui" || records[1][19] != "Oui" {
		t.Errorf("French file = %q", records)
	}
}

// A date field is the calendar day entered, whatever the tenant's clock:
// the days clocks change, and the first of January, are written as they
// are, never moved by a time zone (decision 0030, update of 2026-12-04).
func TestDatesAreNotMovedByAZone(t *testing.T) {
	born := uuid.New()
	fields := []contacts.FieldDef{{ID: born, Label: "Date", Kind: contacts.FieldDate}}
	days := []string{"2027-03-14", "2027-11-07", "2027-01-01"}
	people := make([]contacts.Person, len(days))
	for i, d := range days {
		people[i] = contacts.Person{FirstName: "Example", Fields: map[uuid.UUID]any{born: d}}
	}
	s := newSheet("en", fields, MaxFileBytes)
	if err := s.add(people); err != nil {
		t.Fatal(err)
	}
	file, err := s.bytes(false)
	if err != nil {
		t.Fatal(err)
	}
	records := read(t, file)
	for i, d := range days {
		if got := records[i+1][len(records[i+1])-1]; got != d {
			t.Errorf("date %s written as %q", d, got)
		}
	}
}

// A workspace with memberships gets a column of them after
// Organisations: each type's name, status and last day.
func TestMembershipsColumn(t *testing.T) {
	alex, bea := uuid.New(), uuid.New()
	annual, gold := "Annual", "Or"
	end := time.Date(2031, 6, 14, 0, 0, 0, 0, time.UTC)
	for language, want := range map[string][]string{
		"en": {"Memberships", "Annual (Active, last day 2031-06-14); Or (Ending soon)", ""},
		"fr": {"Adhésions", "Annual (Active, dernier jour 2031-06-14); Or (Prend fin bientôt)", ""},
	} {
		s := newSheet(language, nil, MaxFileBytes)
		var asked []uuid.UUID
		s.held = func(ids []uuid.UUID) (map[uuid.UUID][]memberships.Exported, error) {
			asked = ids
			return map[uuid.UUID][]memberships.Exported{alex: {
				{NameEN: &annual, Status: memberships.Active, EndsOn: &end},
				{NameFR: &gold, Status: memberships.Ending},
			}}, nil
		}
		if err := s.add([]contacts.Person{{ID: alex, FirstName: "Alex"}, {ID: bea, FirstName: "Bea"}}); err != nil {
			t.Fatal(err)
		}
		if len(asked) != 2 || asked[0] != alex || asked[1] != bea {
			t.Errorf("asked for %v", asked)
		}
		file, err := s.bytes(false)
		if err != nil {
			t.Fatal(err)
		}
		records := read(t, file)
		col := slices.Index(records[0], want[0])
		if col < 0 || records[0][col-1] != vocabulary[language].organisations {
			t.Fatalf("%s headings = %v", language, records[0])
		}
		if records[1][col] != want[1] || records[2][col] != want[2] {
			t.Errorf("%s: %q and %q", language, records[1][col], records[2][col])
		}
	}
	// Without memberships, no column.
	s := newSheet("en", nil, MaxFileBytes)
	if err := s.add([]contacts.Person{{FirstName: "Alex"}}); err != nil {
		t.Fatal(err)
	}
	file, err := s.bytes(false)
	if err != nil {
		t.Fatal(err)
	}
	if slices.Contains(read(t, file)[0], "Memberships") {
		t.Error("a workspace without memberships has the column")
	}
}

func TestRidingColumn(t *testing.T) {
	home := uuid.New()
	for language, want := range map[string][]string{
		"en": {"Riding", "Example East", ""},
		"fr": {"Circonscription", "Lakeview-Est", ""},
	} {
		s := newSheet(language, nil, MaxFileBytes)
		var asked []uuid.UUID
		s.ridings = func(households []uuid.UUID) (map[uuid.UUID][2]string, error) {
			asked = households
			return map[uuid.UUID][2]string{home: {"Example East", "Lakeview-Est"}}, nil
		}
		people := []contacts.Person{
			{FirstName: "Alex", Household: &contacts.Household{ID: home, Address: contacts.Address{Line1: "100 Example Street", Country: "CA"}}},
			{FirstName: "Bea"},
		}
		if err := s.add(people); err != nil {
			t.Fatal(err)
		}
		if len(asked) != 1 || asked[0] != home {
			t.Errorf("asked for %v", asked)
		}
		file, err := s.bytes(false)
		if err != nil {
			t.Fatal(err)
		}
		records := read(t, file)
		col := slices.Index(records[0], want[0])
		if col < 0 || records[0][col-1] != vocabulary[language].country {
			t.Fatalf("%s headings = %v", language, records[0])
		}
		if records[1][col] != want[1] || records[2][col] != want[2] {
			t.Errorf("%s: %q and %q", language, records[1][col], records[2][col])
		}
	}
	// Without boundaries, no column.
	s := newSheet("en", nil, MaxFileBytes)
	if err := s.add([]contacts.Person{{FirstName: "Alex"}}); err != nil {
		t.Fatal(err)
	}
	file, err := s.bytes(false)
	if err != nil {
		t.Fatal(err)
	}
	if slices.Contains(read(t, file)[0], "Riding") {
		t.Error("a Riding column without boundaries")
	}
}

func TestSheetLimit(t *testing.T) {
	s := newSheet("en", nil, 100)
	many := make([]contacts.Person, 10)
	for i := range many {
		many[i] = contacts.Person{FirstName: "Alexandra", LastName: "Moreau-Tremblay"}
	}
	if err := s.add(many); !errors.Is(err, errTooLarge) {
		t.Errorf("add past the limit = %v, want errTooLarge", err)
	}
}

func TestCellsAreSafe(t *testing.T) {
	for in, want := range map[string]string{
		"=SUM(A1)": "'=SUM(A1)", "+1613": "'+1613", "-2": "'-2", "@cmd": "'@cmd", "\tx": "'\tx",
		"Alex": "Alex", "": "", "1=1": "1=1",
	} {
		if got := safe(in); got != want {
			t.Errorf("safe(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestFieldText(t *testing.T) {
	s := newSheet("fr", nil, MaxFileBytes)
	for _, tt := range []struct {
		in   any
		want string
	}{
		{nil, ""}, {true, "Oui"}, {false, "Non"}, {json.Number("12.5"), "12.5"}, {"2026-12-02", "2026-12-02"}, {"Rouge", "Rouge"},
	} {
		if got := s.fieldText(tt.in); got != tt.want {
			t.Errorf("fieldText(%v) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestExpiredIsWorkedOut(t *testing.T) {
	now := time.Now()
	past, future := now.Add(-time.Minute), now.Add(time.Minute)
	if e := toExport(exportRow(StatusReady, &past), now); e.Status != StatusExpired {
		t.Errorf("a ready export past its time is %s", e.Status)
	}
	if e := toExport(exportRow(StatusReady, &future), now); e.Status != StatusReady {
		t.Errorf("a ready export within its time is %s", e.Status)
	}
}

func TestEnumsMatchTheContract(t *testing.T) {
	statuses := map[Status]oapi.ExportStatus{
		StatusPreparing: oapi.ExportStatusPreparing, StatusReady: oapi.ExportStatusReady,
		StatusFailed: oapi.ExportStatusFailed, StatusExpired: oapi.ExportStatusExpired,
	}
	for s, want := range statuses {
		if string(s) != string(want) {
			t.Errorf("status %s is %s in the contract", s, want)
		}
	}
	failures := map[Failure]oapi.ExportFailure{
		FailureTooLarge: oapi.ExportFailureTooLarge, FailureNotAllowed: oapi.ExportFailureNotAllowed,
		FailureListDeleted: oapi.ExportFailureListDeleted, FailureError: oapi.ExportFailureError,
	}
	for f, want := range failures {
		if string(f) != string(want) {
			t.Errorf("failure %s is %s in the contract", f, want)
		}
	}
	if (PrepareArgs{}).Kind() != "export.prepare" || (ExpireArgs{}).Kind() != "export.expire" {
		t.Error("a job's kind changed")
	}
	var _ river.JobArgs = PrepareArgs{}
}

func exportRow(status Status, expires *time.Time) exportsdb.GetExportRow {
	return exportsdb.GetExportRow{ID: uuid.New(), Status: string(status), Language: "en", ExpiresAt: expires}
}
