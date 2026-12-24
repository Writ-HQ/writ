package assist

import (
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Dates a model writes out. A member who says "Monday" may be answered
// with "December 28, 2026", though they gave neither number.

var monthOf = func() map[string]time.Month {
	out := map[string]time.Month{}
	for i, fr := range strings.Fields("janvier février mars avril mai juin juillet août septembre octobre novembre décembre") {
		m := time.Month(i + 1)
		out[fr], out[strings.ToLower(m.String())] = m, m
	}
	return out
}()

var (
	dateEN = regexp.MustCompile(`(?i)\b(january|february|march|april|may|june|july|august|september|october|november|december) (\d{1,2})(?:st|nd|rd|th)?\b(?:,? (\d{4})\b)?`)
	dateFR = regexp.MustCompile(`(?i)\b(\d{1,2})(?:er)? (janvier|février|mars|avril|mai|juin|juillet|août|septembre|octobre|novembre|décembre)(?: (\d{4})\b)?`)
	sayTo  = regexp.MustCompile(`(?i)\b(?:tomorrow|demain)\b`)
	sayNow = regexp.MustCompile(`(?i)\b(?:today|tonight)\b|aujourd['’]hui`)
)

// withoutDates takes out of a text the dates that what the member asked
// supports, so that the numbers left are those to look up.
func (r *askRun) withoutDates(text string) string {
	text = dateEN.ReplaceAllStringFunc(text, func(s string) string {
		m := dateEN.FindStringSubmatch(s)
		return r.withoutDate(s, m[2], m[1], m[3])
	})
	return dateFR.ReplaceAllStringFunc(text, func(s string) string {
		m := dateFR.FindStringSubmatch(s)
		return r.withoutDate(s, m[1], m[2], m[3])
	})
}

// withoutDate is written unless it is a day of the coming year that they
// gave: by its number, or as "Monday" or "tomorrow".
func (r *askRun) withoutDate(written, day, month, year string) string {
	n, _ := strconv.Atoi(day)
	d := time.Date(r.today.Year(), monthOf[strings.ToLower(month)], n, 0, 0, 0, 0, r.today.Location())
	if d.Day() != n {
		return written
	}
	if d.Before(r.today) {
		d = d.AddDate(1, 0, 0)
	}
	if year != "" && year != strconv.Itoa(d.Year()) {
		return written
	}
	ahead := int(d.Sub(r.today).Hours()/24 + 0.5)
	switch {
	case r.gave(day),
		ahead <= 14 && weekdays[d.Weekday()].MatchString(r.asked),
		ahead == 1 && sayTo.MatchString(r.asked),
		ahead == 0 && sayNow.MatchString(r.asked):
		return ""
	}
	return written
}

var aYear = regexp.MustCompile(`\b20\d\d\b`)

// coming is the day a model meant when, near the end of a year, it wrote
// "January 4" with the year that is ending: more than half a year ago,
// when they gave no year themselves.
func (r *askRun) coming(d time.Time) time.Time {
	if next := d.AddDate(1, 0, 0); !aYear.MatchString(r.asked) && d.Before(r.today.AddDate(0, -6, 0)) && !next.Before(r.today) {
		return next
	}
	return d
}

// comingYear puts that right in a text, for the days they gave.
func (r *askRun) comingYear(text string) string {
	fix := func(s, day, month, year string) string {
		n, _ := strconv.Atoi(day)
		y, _ := strconv.Atoi(year)
		if year == "" || !r.gave(day) {
			return s
		}
		d := r.coming(time.Date(y, monthOf[strings.ToLower(month)], n, 0, 0, 0, 0, r.today.Location()))
		return strings.TrimSuffix(s, year) + strconv.Itoa(d.Year())
	}
	text = dateEN.ReplaceAllStringFunc(text, func(s string) string {
		m := dateEN.FindStringSubmatch(s)
		return fix(s, m[2], m[1], m[3])
	})
	return dateFR.ReplaceAllStringFunc(text, func(s string) string {
		m := dateFR.FindStringSubmatch(s)
		return fix(s, m[1], m[2], m[3])
	})
}
