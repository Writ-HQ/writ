package assist

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Writ-HQ/writ/api/internal/cases"
	"github.com/Writ-HQ/writ/api/internal/contacts"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

// The case agent's proposals are checked against what it was shown
// (decision 0098). Every name and address is fictional.
func TestCaseAgentPropose(t *testing.T) {
	today := time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC)
	agency := cases.Agency{ID: uuid.New(), Name: "Passport Program", Email: "desk@example.test", ResponseDays: 15}
	asked := today.AddDate(0, 0, -10)
	run := func() *caseRun {
		return &caseRun{
			today: today, m: tenants.Membership{Tenant: tenants.Tenant{TimeZone: "America/Halifax"}},
			kase:     cases.Case{Number: 7, ConsentToAct: cases.ConsentWritten},
			person:   contacts.Person{ID: uuid.New(), Emails: []string{"alex@example.test"}},
			agencies: []cases.Agency{agency}, agencyID: &agency.ID, lastAsked: &asked,
		}
	}
	email := map[string]any{"language": "en", "subject": "About your file", "text": "Hello."}
	with := func(m map[string]any, more map[string]any) map[string]any {
		out := map[string]any{}
		for k, v := range m {
			out[k] = v
		}
		for k, v := range more {
			out[k] = v
		}
		return out
	}
	for name, tc := range map[string]struct {
		in    map[string]any
		setup func(r *caseRun)
		fix   string // "" when accepted
	}{
		"update":                {in: with(email, map[string]any{"step": "update_person", "reason": "Tell them."})},
		"update to a stranger":  {in: with(email, map[string]any{"step": "update_person", "reason": "r", "to": "else@example.test"}), fix: "constituent's addresses"},
		"no address":            {in: with(email, map[string]any{"step": "ask_document", "reason": "r"}), setup: func(r *caseRun) { r.person.Emails = nil }, fix: "no email address"},
		"no reason":             {in: with(email, map[string]any{"step": "update_person"}), fix: "reason"},
		"bad language":          {in: with(email, map[string]any{"step": "update_person", "reason": "r", "language": "de"}), fix: "language"},
		"a blank left in":       {in: with(email, map[string]any{"step": "update_person", "reason": "r", "text": "Hello.\n\n[Your Name]"}), fix: "[Your Name]"},
		"Writ's own case mark":  {in: with(email, map[string]any{"step": "update_person", "reason": "r", "subject": "Re: [Case #7] Passport"})},
		"all that is missing":   {in: map[string]any{"step": "update_person", "reason": "r"}, fix: "language must be en or fr. subject must be one line of 1 to 200 characters. text must be"},
		"two-line subject":      {in: with(email, map[string]any{"step": "update_person", "reason": "r", "subject": "a\nb"}), fix: "subject"},
		"enquiry":               {in: with(email, map[string]any{"step": "agency_enquiry", "reason": "r", "agency_id": agency.ID})},
		"unknown agency":        {in: with(email, map[string]any{"step": "agency_enquiry", "reason": "r", "agency_id": uuid.New()}), fix: "agency's id"},
		"no consent":            {in: with(email, map[string]any{"step": "agency_enquiry", "reason": "r", "agency_id": agency.ID}), setup: func(r *caseRun) { r.kase.ConsentToAct = cases.ConsentNone }, fix: "consent to act"},
		"reminder too soon":     {in: with(email, map[string]any{"step": "agency_reminder", "reason": "r", "agency_id": agency.ID}), fix: "2026-12-26"},
		"reminder on time":      {in: with(email, map[string]any{"step": "agency_reminder", "reason": "r", "agency_id": agency.ID}), setup: func(r *caseRun) { a := today.AddDate(0, 0, -15); r.lastAsked = &a }},
		"reminder, none asked":  {in: with(email, map[string]any{"step": "agency_reminder", "reason": "r", "agency_id": agency.ID}), setup: func(r *caseRun) { r.lastAsked = nil }, fix: "agency_enquiry"},
		"reply":                 {in: map[string]any{"step": "record_reply", "reason": "r", "note": "Approved.", "status": "waiting", "due_on": "2027-01-05"}},
		"reply, past due":       {in: map[string]any{"step": "record_reply", "reason": "r", "note": "Approved.", "due_on": "2026-12-01"}, fix: "due_on"},
		"reply, closed":         {in: map[string]any{"step": "record_reply", "reason": "r", "note": "Approved.", "status": "closed"}, fix: "status"},
		"close without summary": {in: map[string]any{"step": "close_case", "reason": "r"}, fix: "closing summary"},
		"wait":                  {in: map[string]any{"step": "wait", "reason": "r", "until": "2027-01-05"}},
		"wait today":            {in: map[string]any{"step": "wait", "reason": "r", "until": "2026-12-21"}, fix: "until"},
		"wait too long":         {in: map[string]any{"step": "wait", "reason": "r", "until": "2027-03-01"}, fix: "60 days"},
		"unknown step":          {in: map[string]any{"step": "phone_them", "reason": "r"}, fix: "listed steps"},
	} {
		t.Run(name, func(t *testing.T) {
			r := run()
			if tc.setup != nil {
				tc.setup(r)
			}
			b, _ := json.Marshal(tc.in)
			_, err := r.propose(t.Context(), b)
			var te *ToolError
			switch {
			case tc.fix == "" && err != nil:
				t.Fatalf("refused: %v", err)
			case tc.fix != "" && (!errors.As(err, &te) || !strings.Contains(te.Message, tc.fix)):
				t.Fatalf("err = %v, want a fix naming %q", err, tc.fix)
			case tc.fix == "" && r.proposal == nil:
				t.Fatal("nothing kept")
			}
		})
	}

	// The agency's address comes from the list, never the model; a wait
	// looks again at 9 a.m. on the workspace's clock.
	r := run()
	b, _ := json.Marshal(with(email, map[string]any{"step": "agency_enquiry", "reason": "r", "agency_id": agency.ID, "to": "else@example.test"}))
	if _, err := r.propose(t.Context(), b); err != nil || r.proposal.Email.To != agency.Email || r.proposal.Email.Agency != agency.Name {
		t.Errorf("enquiry = %+v (%v)", r.proposal, err)
	}
	r = run()
	b, _ = json.Marshal(map[string]any{"step": "wait", "reason": "r", "until": "2027-01-05"})
	if _, err := r.propose(t.Context(), b); err != nil || !r.waitUntil.Equal(time.Date(2027, 1, 5, 13, 0, 0, 0, time.UTC)) {
		t.Errorf("wait until %v (%v)", r.waitUntil, err)
	}
	if _, err := r.propose(t.Context(), b); err == nil {
		t.Error("proposed twice")
	}
}

// The agent is told plainly what has not happened yet, so that it does not
// wait for an agency nobody wrote to (decision 0100).
func TestCaseAgentTaskSaysWhatHasNotHappened(t *testing.T) {
	agency := cases.Agency{ID: uuid.New(), Name: "Passport Program", Email: "desk@example.test", ResponseDays: 15}
	r := &caseRun{
		today: time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC), kase: cases.Case{Number: 7, ConsentToAct: cases.ConsentNone},
		person: contacts.Person{ID: uuid.New(), Emails: []string{"alex@example.test"}}, agencies: []cases.Agency{agency},
	}
	const notWritten, notRecorded = "has not written to any agency", "Consent to act is not recorded"
	if task := r.task(); !strings.Contains(task, notWritten) || !strings.Contains(task, notRecorded) {
		t.Errorf("task = %s", task)
	}
	r.kase.ConsentToAct, r.agencyID = cases.ConsentWritten, &agency.ID
	if task := r.task(); strings.Contains(task, notWritten) || strings.Contains(task, notRecorded) {
		t.Errorf("task = %s", task)
	}
}
