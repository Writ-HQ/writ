package imports

import (
	"archive/zip"
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"path"
	"strings"
	"time"
	"unicode"
)

// This file reads an audience exported from Mailchimp (decision 0092):
// Mailchimp's ZIP, or one of the CSVs in it, joined into the one CSV an
// import keeps, with a column that says which of Mailchimp's kinds each
// person is.

// Source is where an import's file came from.
type Source string

// The sources.
const (
	SourceCSV       Source = "csv"
	SourceMailchimp Source = "mailchimp"
)

// MailchimpKind is which of Mailchimp's files a person came from.
type MailchimpKind string

// The kinds. Unknown is a lone CSV whose name and columns did not say.
const (
	KindSubscribed    MailchimpKind = "subscribed"
	KindUnsubscribed  MailchimpKind = "unsubscribed"
	KindCleaned       MailchimpKind = "cleaned"
	KindNonSubscribed MailchimpKind = "non_subscribed"
	KindUnknown       MailchimpKind = "unknown"
)

// MailchimpStatusColumn is the column the joined file adds, holding each
// person's kind.
const MailchimpStatusColumn = "Mailchimp status"

// Limits on a Mailchimp upload: what a ZIP may unpack to, and how many
// entries it may have.
const (
	MaxUnpackedBytes = 20 << 20
	maxZipEntries    = 64
)

// MailchimpFiles is what a Mailchimp upload held: people of each kind,
// and files of the ZIP that were not read.
type MailchimpFiles struct {
	Subscribed    int `json:"subscribed"`
	Unsubscribed  int `json:"unsubscribed"`
	Cleaned       int `json:"cleaned"`
	NonSubscribed int `json:"non_subscribed"`
	Unknown       int `json:"unknown"`
	LeftOut       int `json:"left_out"`
}

func (f *MailchimpFiles) add(k MailchimpKind, n int) {
	switch k {
	case KindSubscribed:
		f.Subscribed += n
	case KindUnsubscribed:
		f.Unsubscribed += n
	case KindCleaned:
		f.Cleaned += n
	case KindNonSubscribed:
		f.NonSubscribed += n
	default:
		f.Unknown += n
	}
}

// Mailchimp's own columns that the joined file keeps for consent.
const (
	colConfirmTime = "CONFIRM_TIME"
	colOptinTime   = "OPTIN_TIME"
	colUnsubTime   = "UNSUB_TIME"
	colCleanTime   = "CLEAN_TIME"
	colLastChanged = "LAST_CHANGED"
	colTags        = "TAGS"
)

// droppedColumns are Mailchimp's columns that Writ has no use for and
// that are personal data or Mailchimp's own: they are dropped before the
// file is kept, so they are never stored. Compared exactly, so an
// audience's own field of a similar name is kept.
var droppedColumns = map[string]bool{
	"OPTIN_IP": true, "CONFIRM_IP": true, "LATITUDE": true, "LONGITUDE": true, "GMTOFF": true, "DSTOFF": true,
	"TIMEZONE": true, "CC": true, "REGION": true, "MEMBER_RATING": true, "LEID": true, "EUID": true,
}

var (
	errNotMailchimp  = errors.New("the file is not an audience exported from Mailchimp: it has no Email Address column")
	errNoMailchimp   = errors.New("the ZIP has none of Mailchimp's subscribed, unsubscribed, non-subscribed or cleaned files")
	errZipTooLarge   = fmt.Errorf("the ZIP unpacks to more than %d MB", MaxUnpackedBytes>>20)
	errZipTooMany    = fmt.Errorf("the ZIP has more than %d files", maxZipEntries)
	errZipUnreadable = errors.New("the ZIP could not be read")
)

// mailchimpFile is one CSV of an export, read.
type mailchimpFile struct {
	kind   MailchimpKind
	header []string
	rows   [][]string
}

// joined is a Mailchimp upload made into one CSV.
type joined struct {
	data   []byte
	header []string
	rows   int
	files  MailchimpFiles
	office bool
}

// isZip reports whether data starts like a ZIP archive.
func isZip(data []byte) bool {
	return bytes.HasPrefix(data, []byte("PK\x03\x04")) || bytes.HasPrefix(data, []byte("PK\x05\x06"))
}

// readMailchimp reads Mailchimp's ZIP, or one of its CSVs named filename,
// and joins the people into one CSV.
func readMailchimp(data []byte, filename string) (joined, error) {
	var (
		out   joined
		files []mailchimpFile
	)
	if isZip(data) {
		zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
		if err != nil {
			return joined{}, errZipUnreadable
		}
		if len(zr.File) > maxZipEntries {
			return joined{}, errZipTooMany
		}
		remaining := int64(MaxUnpackedBytes)
		for _, f := range zr.File {
			name := f.Name
			base := path.Base(name)
			if f.FileInfo().IsDir() || strings.HasPrefix(name, "__MACOSX/") || strings.HasPrefix(base, "._") {
				continue
			}
			kind := kindFromName(base)
			if !strings.EqualFold(path.Ext(base), ".csv") || inSMSFolder(name) || kind == KindUnknown {
				out.files.LeftOut++
				continue
			}
			if f.UncompressedSize64 > uint64(remaining) { //nolint:gosec // remaining is never negative
				return joined{}, errZipTooLarge
			}
			b, err := unpack(f, remaining)
			if err != nil {
				return joined{}, err
			}
			remaining -= int64(len(b))
			file, office, err := readMailchimpCSV(b, kind)
			if errors.Is(err, errNoRows) {
				continue
			}
			if err != nil {
				return joined{}, fmt.Errorf("%s: %w", base, err)
			}
			out.office = out.office || office
			files = append(files, file)
		}
		if len(files) == 0 {
			return joined{}, errNoMailchimp
		}
	} else {
		file, office, err := readMailchimpCSV(data, kindFromName(path.Base(filename)))
		if err != nil {
			return joined{}, err
		}
		out.office = office
		files = append(files, file)
	}
	return join(out, files)
}

// unpack reads one entry of a ZIP, refusing more than limit bytes
// whatever its header claims.
func unpack(f *zip.File, limit int64) ([]byte, error) {
	rc, err := f.Open()
	if err != nil {
		return nil, errZipUnreadable
	}
	defer func() { _ = rc.Close() }()
	b, err := io.ReadAll(io.LimitReader(rc, limit+1))
	if err != nil {
		return nil, errZipUnreadable
	}
	if int64(len(b)) > limit {
		return nil, errZipTooLarge
	}
	return b, nil
}

// readMailchimpCSV reads one of Mailchimp's CSVs. kind is what its name
// said; the unsubscribed and cleaned files' own columns win over it.
func readMailchimpCSV(data []byte, kind MailchimpKind) (mailchimpFile, bool, error) {
	data = decode(data)
	office := isOfficeExport(data)
	data = withoutMarker(data)
	header, rows, err := parse(data, delimiterOf(data))
	if err != nil {
		return mailchimpFile{}, office, err
	}
	hasEmail := false
	for _, h := range header {
		switch {
		case key(h) == "emailaddress":
			hasEmail = true
		case h == colUnsubTime:
			kind = KindUnsubscribed
		case h == colCleanTime:
			kind = KindCleaned
		}
	}
	if !hasEmail {
		return mailchimpFile{}, office, errNotMailchimp
	}
	return mailchimpFile{kind: kind, header: header, rows: rows}, office, nil
}

// join makes one CSV of the files: the union of their columns, less the
// dropped ones, and the status column last.
func join(out joined, files []mailchimpFile) (joined, error) {
	index := map[string]int{}
	var header []string
	for _, f := range files {
		for _, h := range f.header {
			if droppedColumns[h] || h == MailchimpStatusColumn {
				continue
			}
			if _, ok := index[h]; !ok {
				index[h] = len(header)
				header = append(header, h)
			}
		}
	}
	header = append(header, MailchimpStatusColumn)
	if len(header) > MaxColumns {
		return joined{}, errTooManyCols
	}
	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	if err := w.Write(header); err != nil {
		return joined{}, err
	}
	for _, f := range files {
		if out.rows+len(f.rows) > MaxRows {
			return joined{}, errTooManyRows
		}
		for _, r := range f.rows {
			record := make([]string, len(header))
			for i, h := range f.header {
				if j, ok := index[h]; ok && i < len(r) {
					record[j] = r[i]
				}
			}
			record[len(header)-1] = string(f.kind)
			if err := w.Write(record); err != nil {
				return joined{}, err
			}
		}
		out.rows += len(f.rows)
		out.files.add(f.kind, len(f.rows))
	}
	w.Flush()
	if err := w.Error(); err != nil {
		return joined{}, err
	}
	out.data, out.header = buf.Bytes(), header
	return out, nil
}

// kindFromName reads a kind from a file's name, such as
// unsubscribed_email_audience_export_1a2b.csv.
func kindFromName(name string) MailchimpKind {
	var b strings.Builder
	for _, r := range strings.ToLower(name) {
		if unicode.IsLetter(r) {
			b.WriteRune(r)
		}
	}
	n := b.String()
	switch {
	case strings.Contains(n, "nonsubscribed"):
		return KindNonSubscribed
	case strings.Contains(n, "unsubscribed"):
		return KindUnsubscribed
	case strings.Contains(n, "cleaned"):
		return KindCleaned
	case strings.Contains(n, "subscribed"), strings.Contains(n, "subscribers"):
		return KindSubscribed
	default:
		return KindUnknown
	}
}

// inSMSFolder reports whether a ZIP entry is under a folder for SMS
// contacts, which Writ does not read until it sends SMS.
func inSMSFolder(name string) bool {
	dir := path.Dir(name)
	for _, part := range strings.Split(dir, "/") {
		if strings.Contains(strings.ToLower(part), "sms") {
			return true
		}
	}
	return false
}

// mailchimpTime reads one of Mailchimp's times, which are in UTC. ok is
// false for an empty cell, anything unreadable, or a time ahead of now.
func mailchimpTime(s string, now time.Time) (time.Time, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}, false
	}
	for _, layout := range []string{"2006-01-02 15:04:05", time.RFC3339, "2006-01-02T15:04:05", "2006-01-02 15:04", "2006-01-02"} {
		if t, err := time.ParseInLocation(layout, s, time.UTC); err == nil {
			if t.After(now.Add(time.Minute)) {
				return time.Time{}, false
			}
			return t, true
		}
	}
	return time.Time{}, false
}

// splitAddress reads Mailchimp's combined address: its parts separated by
// two spaces, as line 1, line 2 (which may be missing), city, province,
// postal code and country. ok is false for anything else.
func splitAddress(s string) (line1, line2, city, prov, postal, country string, ok bool) {
	var parts []string
	for _, p := range strings.Split(strings.TrimSpace(s), "  ") {
		parts = append(parts, strings.TrimSpace(p))
	}
	switch len(parts) {
	case 6:
		return parts[0], parts[1], parts[2], parts[3], parts[4], parts[5], parts[0] != "" && parts[2] != ""
	case 5:
		return parts[0], "", parts[1], parts[2], parts[3], parts[4], parts[0] != "" && parts[1] != ""
	default:
		return "", "", "", "", "", "", false
	}
}

// tagNames reads a cell of tag names: separated by commas, each quoted
// or not, as Mailchimp's TAGS column writes them, or by semicolons, as
// Writ's own export does (decision 0020).
func tagNames(s string) []string {
	r := csv.NewReader(strings.NewReader(s))
	r.LazyQuotes, r.TrimLeadingSpace, r.FieldsPerRecord = true, true, -1
	parts, err := r.Read()
	if err != nil {
		parts = strings.Split(s, ",")
	}
	var split []string
	for _, p := range parts {
		split = append(split, strings.Split(p, ";")...)
	}
	var out []string
	seen := map[string]bool{}
	for _, part := range split {
		name := strings.TrimSpace(strings.Trim(strings.TrimSpace(part), `"`))
		if name == "" || seen[strings.ToLower(name)] {
			continue
		}
		seen[strings.ToLower(name)] = true
		out = append(out, name)
	}
	return out
}
