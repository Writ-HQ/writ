package imports

import (
	"archive/zip"
	"bytes"
	"errors"
	"strings"
	"testing"
	"time"
)

// Fictional files in the shape of Mailchimp's audience export.
const (
	mcHeader = "Email Address,First Name,Last Name,Address,Phone Number,MEMBER_RATING,OPTIN_TIME,OPTIN_IP,CONFIRM_TIME," +
		"CONFIRM_IP,LATITUDE,LONGITUDE,GMTOFF,DSTOFF,TIMEZONE,CC,REGION,LAST_CHANGED,LEID,EUID,NOTES,TAGS"
	mcSubscribed = mcHeader + "\n" +
		`river@example.test,River,Tremblay,"12 Example St  Unit 3  Ottawa  ON  K1A 0B1  CA",613-555-0110,2,` +
		`2024-03-05 14:02:11,203.0.113.7,2024-03-05 14:05:00,203.0.113.7,45.4,-75.7,-5,-4,America/Toronto,CA,ON,` +
		`2024-03-05 14:05:00,111,aaa,,"""Volunteer"",""Newsletter"""` + "\n" +
		`sky@example.test,Sky,Nguyen,,,2,,,,,,,,,,,,2024-04-01 10:00:00,112,aab,,` + "\n"
	mcUnsubscribed = mcHeader + ",UNSUB_TIME,UNSUB_CAMPAIGN_TITLE,UNSUB_CAMPAIGN_ID,UNSUB_REASON,UNSUB_REASON_OTHER\n" +
		`jo@example.test,Jo,Leblanc,,,1,2023-01-02 09:00:00,,2023-01-02 09:01:00,,,,,,,,,2024-06-01 08:00:00,113,aac,,,` +
		`2024-06-01 08:00:00,Spring news,abc123,NORMAL,` + "\n"
	mcCleaned = mcHeader + ",CLEAN_TIME,CLEAN_CAMPAIGN_TITLE,CLEAN_CAMPAIGN_ID\n" +
		`gone@example.test,Pat,Roy,,,1,,,,,,,,,,,,2024-02-01 00:00:00,114,aad,,,2024-02-01 00:00:00,Winter news,def456` + "\n"
	mcNonSubscribed = "Email Address,First Name,Last Name,LEID,EUID\nbuyer@example.test,Kim,Lee,115,aae\n"
)

func zipOf(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	for name, body := range files {
		f, err := w.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestReadMailchimpZip(t *testing.T) {
	data := zipOf(t, map[string]string{
		"subscribed_email_audience_export_1a2b.csv":    mcSubscribed,
		"unsubscribed_email_audience_export_1a2b.csv":  mcUnsubscribed,
		"cleaned_email_audience_export_1a2b.csv":       mcCleaned,
		"nonsubscribed_email_audience_export_1a2b.csv": mcNonSubscribed,
		"sms/subscribed_sms_audience_export_1a2b.csv":  "SMS Phone Number\n+16135550199\n",
		"readme.txt": "hello",
		"__MACOSX/._subscribed_email_audience_export.csv": "junk",
	})
	j, err := readMailchimp(data, "export.zip")
	if err != nil {
		t.Fatal(err)
	}
	want := MailchimpFiles{Subscribed: 2, Unsubscribed: 1, Cleaned: 1, NonSubscribed: 1, LeftOut: 2}
	if j.files != want || j.rows != 5 || j.office {
		t.Fatalf("files = %+v, rows %d", j.files, j.rows)
	}
	for _, h := range j.header {
		if droppedColumns[h] {
			t.Errorf("%s was kept", h)
		}
	}
	if j.header[len(j.header)-1] != MailchimpStatusColumn {
		t.Errorf("header = %v", j.header)
	}
	if bytes.Contains(j.data, []byte("203.0.113.7")) || bytes.Contains(j.data, []byte("America/Toronto")) {
		t.Error("an IP address or a location was kept")
	}
	_, rows, err := parse(j.data, ',')
	if err != nil {
		t.Fatal(err)
	}
	kinds := map[string]int{}
	for _, r := range rows {
		kinds[r[len(r)-1]]++
	}
	if kinds["subscribed"] != 2 || kinds["unsubscribed"] != 1 || kinds["cleaned"] != 1 || kinds["non_subscribed"] != 1 {
		t.Errorf("kinds = %v", kinds)
	}
}

func TestReadMailchimpLoneFiles(t *testing.T) {
	// The unsubscribed file's columns say what it is, whatever its name.
	j, err := readMailchimp([]byte(mcUnsubscribed), "export.csv")
	if err != nil || j.files.Unsubscribed != 1 {
		t.Errorf("unsubscribed = %+v, %v", j.files, err)
	}
	// A subscribed file is told by its name; without one, its kind is
	// unknown and nobody is opted in.
	if j, err := readMailchimp([]byte(mcSubscribed), "subscribed_email_audience_export.csv"); err != nil || j.files.Subscribed != 2 {
		t.Errorf("subscribed = %+v, %v", j.files, err)
	}
	if j, err := readMailchimp([]byte(mcSubscribed), ""); err != nil || j.files.Unknown != 2 {
		t.Errorf("no name = %+v, %v", j.files, err)
	}
	if _, err := readMailchimp([]byte("first,email\nAlex,alex@example.test\n"), "people.csv"); !errors.Is(err, errNotMailchimp) {
		t.Errorf("a plain spreadsheet = %v", err)
	}
	office := OfficeExportMarker + "\n" + mcNonSubscribed
	if j, err := readMailchimp([]byte(office), "nonsubscribed.csv"); err != nil || !j.office {
		t.Errorf("an office's file = %+v, %v", j, err)
	}
}

func TestReadMailchimpRefusals(t *testing.T) {
	if _, err := readMailchimp(zipOf(t, map[string]string{"readme.txt": "hi"}), ""); !errors.Is(err, errNoMailchimp) {
		t.Errorf("no export in the ZIP = %v", err)
	}
	if _, err := readMailchimp([]byte("PK\x03\x04not really"), ""); !errors.Is(err, errZipUnreadable) {
		t.Errorf("a broken ZIP = %v", err)
	}
	many := map[string]string{}
	for i := range maxZipEntries + 1 {
		many[strings.Repeat("x", i+1)+".txt"] = ""
	}
	if _, err := readMailchimp(zipOf(t, many), ""); !errors.Is(err, errZipTooMany) {
		t.Errorf("too many files = %v", err)
	}
	// A file that unpacks past the limit is refused, however small the
	// ZIP: it compresses to almost nothing.
	big := mcHeader + "\n" + strings.Repeat(" ", MaxUnpackedBytes)
	if _, err := readMailchimp(zipOf(t, map[string]string{"subscribed.csv": big}), ""); !errors.Is(err, errZipTooLarge) {
		t.Errorf("a ZIP bomb = %v", err)
	}
	rows := mcHeader + "\n" + strings.Repeat("x@example.test\n", MaxRows/2+1)
	if _, err := readMailchimp(zipOf(t, map[string]string{"subscribed.csv": rows, "cleaned.csv": rows}), ""); !errors.Is(err, errTooManyRows) {
		t.Errorf("too many people in all = %v", err)
	}
}

func TestKindFromName(t *testing.T) {
	for name, want := range map[string]MailchimpKind{
		"subscribed_email_audience_export_1a.csv":   KindSubscribed,
		"subscribers_email_2024.csv":                KindSubscribed,
		"unsubscribed_email_audience_export_1a.csv": KindUnsubscribed,
		"nonsubscribed_email_audience_export.csv":   KindNonSubscribed,
		"non_subscribed_email_x.csv":                KindNonSubscribed,
		"cleaned_email_audience_export_1a.csv":      KindCleaned,
		"members_export.csv":                        KindUnknown,
	} {
		if got := kindFromName(name); got != want {
			t.Errorf("kindFromName(%q) = %s, want %s", name, got, want)
		}
	}
}

func TestMailchimpTime(t *testing.T) {
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	if got, ok := mailchimpTime("2024-03-05 14:02:11", now); !ok || !got.Equal(time.Date(2024, 3, 5, 14, 2, 11, 0, time.UTC)) {
		t.Errorf("Mailchimp's form = %v, %v", got, ok)
	}
	if _, ok := mailchimpTime("2024-03-05T14:02:11Z", now); !ok {
		t.Error("RFC 3339 was not read")
	}
	for _, s := range []string{"", "yesterday", "2027-01-01 00:00:00"} {
		if _, ok := mailchimpTime(s, now); ok {
			t.Errorf("%q was read", s)
		}
	}
}

func TestSplitAddress(t *testing.T) {
	l1, l2, city, prov, postal, country, ok := splitAddress("12 Example St  Unit 3  Ottawa  ON  K1A 0B1  CA")
	if !ok || l1 != "12 Example St" || l2 != "Unit 3" || city != "Ottawa" || prov != "ON" || postal != "K1A 0B1" || country != "CA" {
		t.Errorf("six parts = %q %q %q %q %q %q %v", l1, l2, city, prov, postal, country, ok)
	}
	if l1, l2, city, _, _, _, ok := splitAddress("12 Example St  Ottawa  ON  K1A 0B1  CA"); !ok || l1 != "12 Example St" || l2 != "" || city != "Ottawa" {
		t.Errorf("five parts = %q %q %q %v", l1, l2, city, ok)
	}
	for _, s := range []string{"", "12 Example St, Ottawa, ON", "a  b  c"} {
		if _, _, _, _, _, _, ok := splitAddress(s); ok {
			t.Errorf("%q was split", s)
		}
	}
}

func TestTagNames(t *testing.T) {
	for cell, want := range map[string]string{
		`"Volunteer","Newsletter"`: "Volunteer|Newsletter",
		`vip, customer, VIP`:       "vip|customer",
		`"Board, 2024",Donor`:      "Board, 2024|Donor",
		`Housing; Seniors`:         "Housing|Seniors",
		``:                         "",
	} {
		if got := strings.Join(tagNames(cell), "|"); got != want {
			t.Errorf("tagNames(%q) = %q, want %q", cell, got, want)
		}
	}
}

func TestSuggestForMailchimp(t *testing.T) {
	for header, want := range map[string]Target{
		"Email Address": TargetEmail, "First Name": TargetFirstName, "Address": TargetAddress, "TAGS": TargetTags,
		"Phone Number": TargetPhone, "CONFIRM_TIME": TargetIgnore, MailchimpStatusColumn: TargetIgnore, "NOTES": TargetIgnore,
	} {
		if got := suggestFor(header, SourceMailchimp); got != want {
			t.Errorf("suggestFor(%q) = %q, want %q", header, got, want)
		}
	}
	if got := suggestFor("Address", SourceCSV); got != TargetLine1 {
		t.Errorf("a spreadsheet's Address = %q", got)
	}
}

func TestMailchimpConsentOf(t *testing.T) {
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	c := mailchimpColumnsOf([]string{"Email Address", colOptinTime, colConfirmTime, colUnsubTime, colLastChanged, MailchimpStatusColumn})
	sub := c.consentOf([]string{"a@example.test", "2024-01-01 00:00:00", "2024-01-02 00:00:00", "", "", "subscribed"}, now)
	if sub.kind != KindSubscribed || !sub.at.Equal(time.Date(2024, 1, 2, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("subscribed = %+v (the confirmation time comes first)", sub)
	}
	if got := c.consentOf([]string{"a@example.test", "", "", "", "", "subscribed"}, now); !got.at.IsZero() {
		t.Errorf("subscribed with no time = %+v", got)
	}
	unsub := c.consentOf([]string{"a@example.test", "", "", "", "2024-05-01 00:00:00", "unsubscribed"}, now)
	if unsub.kind != KindUnsubscribed || unsub.at.IsZero() {
		t.Errorf("unsubscribed falls back to LAST_CHANGED = %+v", unsub)
	}
	if got := c.consentOf([]string{"a@example.test", "", "", "", "", "something"}, now); got.kind != KindUnknown {
		t.Errorf("an unknown status = %+v", got)
	}
}

func TestMailchimpMapping(t *testing.T) {
	err := validMapping([]ColumnMapping{
		{Column: 0, Target: TargetEmail}, {Column: 1, Target: TargetAddress}, {Column: 2, Target: TargetCity},
	}, 3)
	var invalidErr *InvalidError
	if !errors.As(err, &invalidErr) || invalidErr.Field != "mapping" {
		t.Errorf("a whole address and a part = %v", err)
	}
	if err := validMapping([]ColumnMapping{{Column: 0, Target: TargetEmail}, {Column: 1, Target: TargetAddress}, {Column: 2, Target: TargetTags}}, 3); err != nil {
		t.Errorf("address and tags = %v", err)
	}
}
