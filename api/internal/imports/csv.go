package imports

import (
	"bytes"
	"encoding/csv"
	"errors"
	"io"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/unicode/norm"

	"github.com/Writ-HQ/writ/api/internal/contacts"
)

// OfficeExportMarker is the first line of every file exported from an
// office tenant. A campaign tenant refuses to import a file that starts
// with it, so office data cannot reach a campaign through a spreadsheet
// (decision 0008). Exports must write it.
const OfficeExportMarker = "# Writ office export"

// Limits on a file.
const (
	MaxFileBytes = 5 << 20
	MaxRows      = 10000
	MaxColumns   = 50
)

var (
	errEmptyFile    = errors.New("the file has no header row")
	errNoRows       = errors.New("the file has a header row but no people")
	errTooManyRows  = errors.New("the file has more rows than an import may")
	errTooManyCols  = errors.New("the file has more columns than an import may")
	errNotCSV       = errors.New("the file is not a CSV file")
	errOfficeExport = errors.New("the file was exported from a constituency office")
)

// decode returns the file as UTF-8 without a byte order mark. A file that
// is not valid UTF-8 is read as Windows-1252, which is what spreadsheets
// on Windows save French accents in.
func decode(data []byte) []byte {
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	if utf8.Valid(data) {
		return data
	}
	out, err := charmap.Windows1252.NewDecoder().Bytes(data)
	if err != nil {
		return data
	}
	return out
}

// isOfficeExport reports whether the file starts with OfficeExportMarker.
func isOfficeExport(data []byte) bool {
	return bytes.HasPrefix(bytes.TrimSpace(data), []byte(OfficeExportMarker))
}

// withoutMarker drops the marker line from an office's export, so that an
// office (or anyone else allowed to) can import it: the headings are on
// the next line. A spreadsheet program that saved the file again may have
// added delimiters to the marker line; the whole line goes.
func withoutMarker(data []byte) []byte {
	if !isOfficeExport(data) {
		return data
	}
	_, rest, _ := bytes.Cut(bytes.TrimLeft(data, " \t\r\n"), []byte("\n"))
	return rest
}

// delimiterOf guesses the delimiter from the header line: a comma, a
// semicolon (what French spreadsheets use) or a tab, whichever is most
// common.
func delimiterOf(data []byte) rune {
	line, _, _ := bytes.Cut(data, []byte("\n"))
	best, count := ',', bytes.Count(line, []byte(","))
	for _, d := range []rune{';', '\t'} {
		if n := bytes.Count(line, []byte(string(d))); n > count {
			best, count = d, n
		}
	}
	return best
}

// parse reads a decoded file: the header and the data rows. Blank lines
// are skipped.
func parse(data []byte, delimiter rune) (header []string, rows [][]string, err error) {
	r := csv.NewReader(bytes.NewReader(data))
	r.Comma = delimiter
	r.FieldsPerRecord = -1
	r.LazyQuotes = true
	r.ReuseRecord = false
	for {
		record, err := r.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, nil, errNotCSV
		}
		if blank(record) {
			continue
		}
		if header == nil {
			if len(record) > MaxColumns {
				return nil, nil, errTooManyCols
			}
			header = make([]string, len(record))
			for i, h := range record {
				header[i] = strings.TrimSpace(h)
			}
			continue
		}
		if len(rows) == MaxRows {
			return nil, nil, errTooManyRows
		}
		rows = append(rows, record)
	}
	if header == nil {
		return nil, nil, errEmptyFile
	}
	if len(rows) == 0 {
		return nil, nil, errNoRows
	}
	return header, rows, nil
}

func blank(record []string) bool {
	for _, f := range record {
		if strings.TrimSpace(f) != "" {
			return false
		}
	}
	return true
}

// cell returns a row's value in a column, trimmed; "" past its end.
func cell(row []string, column int) string {
	if column < 0 || column >= len(row) {
		return ""
	}
	return strings.TrimSpace(unescape(strings.TrimSpace(row[column])))
}

// unescape removes the apostrophe an export puts in front of a cell that a
// spreadsheet program would read as a formula, such as a phone number
// starting with +.
func unescape(s string) string {
	if len(s) > 1 && s[0] == '\'' && strings.ContainsRune("=+-@\t\r", rune(s[1])) {
		return s[1:]
	}
	return s
}

// key reduces a header or a word to lower-case letters and digits without
// accents, to compare them.
func key(s string) string {
	var b strings.Builder
	for _, r := range norm.NFD.String(strings.ToLower(s)) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// headerTargets are the headers an import recognises, in English and
// French, reduced by key.
var headerTargets = map[string]Target{
	"firstname": TargetFirstName, "first": TargetFirstName, "givenname": TargetFirstName, "prenom": TargetFirstName,
	"lastname": TargetLastName, "last": TargetLastName, "surname": TargetLastName, "familyname": TargetLastName,
	"nom": TargetLastName, "nomdefamille": TargetLastName,
	"email": TargetEmail, "emailaddress": TargetEmail, "mail": TargetEmail, "courriel": TargetEmail,
	"adressecourriel": TargetEmail, "adressedecourriel": TargetEmail,
	"phone": TargetPhone, "phonenumber": TargetPhone, "telephone": TargetPhone, "tel": TargetPhone,
	"mobile": TargetPhone, "cell": TargetPhone, "cellphone": TargetPhone, "cellulaire": TargetPhone, //nolint:misspell // French
	"language": TargetLanguage, "langue": TargetLanguage, "lang": TargetLanguage,
	"address": TargetLine1, "address1": TargetLine1, "addressline1": TargetLine1, "street": TargetLine1,
	"streetaddress": TargetLine1, "adresse": TargetLine1, "rue": TargetLine1,
	"address2": TargetLine2, "addressline2": TargetLine2, "apartment": TargetLine2, "apt": TargetLine2,
	"unit": TargetLine2, "suite": TargetLine2, "appartement": TargetLine2, "app": TargetLine2,
	"city": TargetCity, "town": TargetCity, "ville": TargetCity, "municipality": TargetCity, "municipalite": TargetCity,
	"province": TargetRegion, "region": TargetRegion, "state": TargetRegion, "prov": TargetRegion,
	"provinceterritory": TargetRegion, "provinceouterritoire": TargetRegion,
	"postalcode": TargetPostalCode, "postcode": TargetPostalCode, "zip": TargetPostalCode, "zipcode": TargetPostalCode,
	"codepostal": TargetPostalCode,
	"country":    TargetCountry, "pays": TargetCountry,
	"tags": TargetTags, "tag": TargetTags, "etiquettes": TargetTags, "etiquette": TargetTags,
}

// suggest guesses what a column holds from its header, or "" for nothing.
// "Email 2" and "Téléphone 3", an export's further columns, are email and
// phone columns too.
func suggest(header string) Target {
	k := key(header)
	if t, ok := headerTargets[k]; ok {
		return t
	}
	if trimmed := strings.TrimRight(k, "0123456789"); trimmed != k {
		if t := headerTargets[trimmed]; t == TargetEmail || t == TargetPhone {
			return t
		}
	}
	return ""
}

// suggestFor is suggest for an import from source. In Mailchimp's
// export, Address is a whole address in one cell and TAGS its tags;
// Mailchimp's own columns, read for consent or of no use to Writ, are
// suggested to be left out.
func suggestFor(header string, source Source) Target {
	if source == SourceMailchimp {
		switch header {
		case "Address":
			return TargetAddress
		case colTags:
			return TargetTags
		case MailchimpStatusColumn, colConfirmTime, colOptinTime, colUnsubTime, colCleanTime, colLastChanged, "NOTES",
			"UNSUB_CAMPAIGN_TITLE", "UNSUB_CAMPAIGN_ID", "UNSUB_REASON", "UNSUB_REASON_OTHER",
			"CLEAN_CAMPAIGN_TITLE", "CLEAN_CAMPAIGN_ID":
			return TargetIgnore
		}
	}
	return suggest(header)
}

// provinces maps province and territory names, in English and French and
// reduced by key, to their codes.
var provinces = map[string]string{
	"alberta": "AB", "britishcolumbia": "BC", "colombiebritannique": "BC", "manitoba": "MB",
	"newbrunswick": "NB", "nouveaubrunswick": "NB", "newfoundlandandlabrador": "NL", "newfoundland": "NL",
	"terreneuveetlabrador": "NL", "novascotia": "NS", "nouvelleecosse": "NS", "northwestterritories": "NT",
	"territoiresdunordouest": "NT", "nunavut": "NU", "ontario": "ON", "princeedwardisland": "PE",
	"ileduprinceedouard": "PE", "quebec": "QC", "saskatchewan": "SK", "yukon": "YT",
}

// region turns a province name into its code; anything else is returned
// as it is, for the address check to judge.
func region(s string) string {
	if code, ok := provinces[key(s)]; ok {
		return code
	}
	return s
}

// language reads a language cell: English or French in either language,
// or the codes. ok is false for anything else.
func language(s string) (contacts.Language, bool) {
	switch key(s) {
	case "":
		return contacts.LanguageUnknown, true
	case "en", "e", "eng", "english", "anglais":
		return contacts.LanguageEnglish, true
	case "fr", "f", "fra", "fre", "french", "francais":
		return contacts.LanguageFrench, true
	default:
		return "", false
	}
}
