package cases

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Writ-HQ/writ/api/internal/cases/casesdb"
	"github.com/Writ-HQ/writ/api/internal/oapi"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

var now = time.Date(2026, 12, 1, 15, 30, 0, 0, time.UTC)

func date(y int, m time.Month, d int) *time.Time {
	t := time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
	return &t
}

func ptr[T any](v T) *T { return &v }

func fieldOf(err error) string {
	var invalidErr *InvalidError
	if errors.As(err, &invalidErr) {
		return invalidErr.Field
	}
	return ""
}

func TestNeedsAttention(t *testing.T) {
	recent := now.Add(-24 * time.Hour)
	quiet := now.AddDate(0, 0, -QuietDays-1)
	tests := []struct {
		name   string
		status Status
		due    *time.Time
		last   time.Time
		want   bool
	}{
		{"open and recent", StatusOpen, nil, recent, false},
		{"due today is not overdue", StatusOpen, date(2026, 12, 1), recent, false},
		{"due yesterday", StatusWaiting, date(2026, 11, 30), recent, true},
		{"quiet", StatusOpen, nil, quiet, true},
		{"closed, overdue and quiet", StatusClosed, date(2026, 1, 1), quiet, false},
		{"due later, quiet", StatusOpen, date(2027, 1, 1), quiet, true},
	}
	for _, tt := range tests {
		if got := needsAttention(tt.status, tt.due, tt.last, now, day(now)); got != tt.want {
			t.Errorf("%s: needsAttention = %v, want %v", tt.name, got, tt.want)
		}
	}
}

func TestConsentToAct(t *testing.T) {
	if on, err := validConsentToAct(ConsentNone, nil, nil, now); err != nil || on != nil {
		t.Errorf("none = %v, %v", on, err)
	}
	if on, err := validConsentToAct(ConsentVerbal, nil, nil, now); err != nil || !on.Equal(*date(2026, 12, 1)) {
		t.Errorf("verbal, no date = %v, %v; want today", on, err)
	}
	if on, err := validConsentToAct(ConsentWritten, nil, date(2026, 10, 2), now); err != nil || !on.Equal(*date(2026, 10, 2)) {
		t.Errorf("keeping the recorded date = %v, %v", on, err)
	}
	if on, err := validConsentToAct(ConsentWritten, date(2026, 11, 5), date(2026, 10, 2), now); err != nil || !on.Equal(*date(2026, 11, 5)) {
		t.Errorf("a new date = %v, %v", on, err)
	}
	for _, tt := range []struct {
		kind  ConsentToAct
		on    *time.Time
		field string
	}{
		{ConsentNone, date(2026, 11, 1), "consent_to_act_on"},
		{"signed", nil, "consent_to_act"},
		{ConsentWritten, date(2026, 12, 2), "consent_to_act_on"},
	} {
		if _, err := validConsentToAct(tt.kind, tt.on, nil, now); fieldOf(err) != tt.field {
			t.Errorf("validConsentToAct(%s, %v) = %v, want an error on %s", tt.kind, tt.on, err, tt.field)
		}
	}
}

func TestValidChange(t *testing.T) {
	ok := CaseChange{Summary: ptr("  Passport renewal  "), Agency: ptr(" Passport Program "), Clear: []string{"due_on"}}
	if err := validChange(&ok); err != nil || *ok.Summary != "Passport renewal" || *ok.Agency != "Passport Program" {
		t.Errorf("validChange = %+v, %v", ok, err)
	}
	tests := []struct {
		c     CaseChange
		field string
	}{
		{CaseChange{}, "summary"},
		{CaseChange{Summary: ptr("")}, "summary"},
		{CaseChange{Summary: ptr(strings.Repeat("x", 201))}, "summary"},
		{CaseChange{Status: ptr(Status("lost"))}, "status"},
		{CaseChange{Agency: ptr(strings.Repeat("x", 101))}, "agency"},
		{CaseChange{Clear: []string{"summary"}}, "clear[0]"},
		{CaseChange{DueOn: date(2026, 12, 9), Clear: []string{"due_on"}}, "clear[0]"},
		{CaseChange{Clear: []string{"agency", "agency"}}, "clear[1]"},
	}
	for _, tt := range tests {
		if err := validChange(&tt.c); fieldOf(err) != tt.field {
			t.Errorf("validChange(%+v) = %v, want an error on %s", tt.c, err, tt.field)
		}
	}
}

func TestApplyAndDiff(t *testing.T) {
	topic := uuid.New()
	current := casesdb.Case{
		ID: uuid.New(), Summary: "Passport renewal", Status: "open", TopicID: uuid.NullUUID{UUID: topic, Valid: true},
		DueOn: date(2026, 12, 15), Agency: ptr("Passport Program"), ConsentToAct: "none",
	}

	t.Run("closing records when, and the history has before and after", func(t *testing.T) {
		next, err := apply(current, CaseChange{Status: ptr(StatusClosed), Clear: []string{"due_on", "topic_id"}}, now, day(now))
		if err != nil {
			t.Fatal(err)
		}
		if next.ClosedAt == nil || !next.ClosedAt.Equal(now) || next.DueOn != nil || next.TopicID.Valid {
			t.Errorf("next = %+v", next)
		}
		changes := diff(current, next)
		want := map[string]Change{
			"status":   {From: "open", To: "closed"},
			"due_on":   {From: "2026-12-15", To: nil},
			"topic_id": {From: topic.String(), To: nil},
		}
		if len(changes) != len(want) {
			t.Fatalf("changes = %+v, want %+v", changes, want)
		}
		for field, c := range want {
			if !equalJSON(changes[field], c) {
				t.Errorf("%s = %+v, want %+v", field, changes[field], c)
			}
		}

		// Reopening clears closed_at; staying closed keeps it.
		closed := next
		again, _ := apply(closed, CaseChange{Agency: ptr("IRCC")}, now.Add(time.Hour), day(now))
		if again.ClosedAt == nil || !again.ClosedAt.Equal(now) {
			t.Errorf("staying closed moved closed_at: %v", again.ClosedAt)
		}
		reopened, _ := apply(closed, CaseChange{Status: ptr(StatusOpen)}, now, day(now))
		if reopened.ClosedAt != nil {
			t.Error("reopening kept closed_at")
		}
	})

	t.Run("nothing changed is no change", func(t *testing.T) {
		next, err := apply(current, CaseChange{Summary: ptr("Passport renewal"), Agency: ptr("Passport Program")}, now, day(now))
		if err != nil || len(diff(current, next)) != 0 {
			t.Errorf("diff = %+v, %v", diff(current, next), err)
		}
	})

	t.Run("an empty agency clears it", func(t *testing.T) {
		next, _ := apply(current, CaseChange{Agency: ptr("")}, now, day(now))
		if next.Agency != nil {
			t.Errorf("agency = %v", *next.Agency)
		}
	})

	t.Run("consent to act", func(t *testing.T) {
		next, err := apply(current, CaseChange{ConsentToAct: ptr(ConsentWritten)}, now, day(now))
		if err != nil || next.ConsentToAct != "written" || next.ConsentToActOn == nil || !next.ConsentToActOn.Equal(*date(2026, 12, 1)) {
			t.Errorf("written = %+v, %v", next, err)
		}
		// A date alone needs consent to have been given.
		if _, err := apply(current, CaseChange{ConsentToActOn: date(2026, 11, 1)}, now, day(now)); fieldOf(err) != "consent_to_act_on" {
			t.Errorf("a date with no consent = %v", err)
		}
		withdrawn, err := apply(next, CaseChange{ConsentToAct: ptr(ConsentNone)}, now, day(now))
		if err != nil || withdrawn.ConsentToActOn != nil {
			t.Errorf("none = %+v, %v", withdrawn, err)
		}
	})
}

func TestCleanText(t *testing.T) {
	if got, err := cleanText("body", "line one\nline two\ttabbed", 1, 100, true); err != nil || !strings.Contains(got, "\n") {
		t.Errorf("multiline = %q, %v", got, err)
	}
	if _, err := cleanText("summary", "line one\nline two", 1, 100, false); err == nil {
		t.Error("a newline in a one-line field passed")
	}
	if _, err := cleanText("body", "a\x00b", 1, 100, true); err == nil {
		t.Error("a NUL passed")
	}
}

func TestCursorAndPages(t *testing.T) {
	id := uuid.New()
	if got, err := decodeCursor(encodeCursor(id)); err != nil || got != id {
		t.Errorf("round trip = %v, %v", got, err)
	}
	if _, err := decodeCursor("%%%"); !errors.Is(err, ErrInvalidCursor) {
		t.Errorf("bad cursor = %v", err)
	}
	l := int32(0)
	if _, _, ok := pageParams(nil, &l); ok {
		t.Error("limit 0 passed")
	}
}

func TestEnumsMatchTheContract(t *testing.T) {
	for _, s := range []oapi.CaseStatus{oapi.CaseStatusOpen, oapi.CaseStatusWaiting, oapi.CaseStatusClosed} {
		if validStatus(Status(s)) != nil {
			t.Errorf("status %s refused", s)
		}
	}
	for _, c := range []oapi.ConsentToAct{oapi.None, oapi.Verbal, oapi.Written} {
		if _, err := validConsentToAct(ConsentToAct(c), nil, nil, now); err != nil {
			t.Errorf("consent to act %s refused: %v", c, err)
		}
	}
	for _, field := range []oapi.CaseClearableField{
		oapi.CaseClearableFieldTopicId, oapi.CaseClearableFieldAssigneeId, oapi.CaseClearableFieldDueOn,
		oapi.CaseClearableFieldAgency, oapi.CaseClearableFieldAgencyContact, oapi.CaseClearableFieldAgencyReference,
	} {
		c := CaseChange{Clear: []string{string(field)}}
		if err := validChange(&c); err != nil {
			t.Errorf("clearing %s refused: %v", field, err)
		}
	}
	for _, a := range []oapi.CaseEventAction{oapi.Created, oapi.Changed, oapi.NoteAdded, oapi.Deleted, oapi.Restored} {
		if a == "" {
			t.Error("empty action")
		}
	}
}

// Overdue is decided on the tenant's clock: late in the evening in
// Toronto it is already tomorrow in UTC, and a case due today is not yet
// late.
func TestOverdueOnTheTenantsClock(t *testing.T) {
	evening := time.Date(2026, 12, 2, 3, 30, 0, 0, time.UTC) // 22:30 on 1 December in Toronto
	toronto := tenants.Tenant{TimeZone: "America/Toronto"}
	dueToday := date(2026, 12, 1)
	if needsAttention(StatusOpen, dueToday, evening, evening, toronto.Today(evening)) {
		t.Error("a case due today in Toronto counts as overdue at 22:30 Toronto time")
	}
	if !needsAttention(StatusOpen, dueToday, evening, evening, day(evening)) {
		t.Error("on UTC's clock, the same case should be overdue (the case this test guards against)")
	}
}
