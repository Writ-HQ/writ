package assist

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Writ-HQ/writ/api/internal/assist/assistdb"
	"github.com/Writ-HQ/writ/api/internal/contacts"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

func newAskRun() *askRun {
	return &askRun{known: map[string]AskRecord{}, refOf: map[uuid.UUID]string{}, isShown: map[string]bool{}, numbers: map[string]bool{}}
}

// An answer names only records a tool returned, and uses only numbers
// Writ or the member gave (decision 0102).
func TestAskCheck(t *testing.T) {
	for name, tc := range map[string]struct{ in, want, fix string }{
		"refs and totals":        {in: "3 cases wait. [person:1] is on [case:12].", want: "3 cases wait. [person:1] is on [case:12]."},
		"bare refs":              {in: "See case:12 and person:1.", want: "See [case:12] and [person:1]."},
		"refs in one bracket":    {in: "See [case:12, person:1].", want: "See [case:12], [person:1]."},
		"names beside refs go":   {in: "Alex Example [person:1] has [case:12] 'Passport' and [case:12]: Passport.", want: "[person:1] has [case:12] and [case:12]."},
		"names become links":     {in: "'Alex Example' wrote. Alex Example's 3 cases.", want: "[person:1] wrote. Alex Example's 3 cases."},
		"a bracketed name":       {in: "For [Alex Example].", want: "For [person:1]."},
		"part of a longer name":  {in: "Alex Examples wrote.", want: "Alex Examples wrote."},
		"a one-word case stays":  {in: "The Passport case.", want: "The Passport case."},
		"a teammate's name too":  {in: "Kim Same and [person:1].", want: "Kim Same and [person:1]."},
		"other brackets go":      {in: "Write to [alex@example.test].", want: "Write to alex@example.test."},
		"a call written out":     {in: `<answer text="3 cases" />`, want: "3 cases"},
		"a call in tags":         {in: "<answer>3 cases</answer>", want: "3 cases"},
		"what others did":        {in: "Alex sent the form; I cannot email them yet.", want: "Alex sent the form; I cannot email them yet."},
		"what the team did":      {in: "We have closed 3 cases.", want: "We have closed 3 cases."},
		"a promise":              {in: "I found them and will email them.", fix: "will email"},
		"a promise, French":      {in: "J’ai envoyé le courriel.", fix: "J’ai envoyé"},
		"a field's name":         {in: "There are [total_people] people.", fix: "total_people"},
		"markdown goes":          {in: "## Result\n**3** cases", want: "Result\n3 cases"},
		"thinking goes":          {in: "<thinking>99 things</thinking>3 cases", want: "3 cases"},
		"a numbered list":        {in: "1. [case:12]\n2. [person:1]", want: "1. [case:12]\n2. [person:1]"},
		"a day without its zero": {in: "Opened 5 November 2026.", want: "Opened 5 November 2026."},
		"thousands, English":     {in: "1,234 people", want: "1,234 people"},
		"thousands, French":      {in: "1\u202f234 personnes", want: "1\u202f234 personnes"},
		"a phone in pieces":      {in: "Call 613-555-0123.", want: "Call 613-555-0123."},
		"an invented record":     {in: "See [case:99].", fix: "case:99"},
		"an invented number":     {in: "There are 47 cases.", fix: "47"},
		"an invented thousand":   {in: "There are 1,235 people.", fix: "1,235"},
		"nothing":                {in: " ** ", fix: "empty"},
		"too long":               {in: strings.Repeat("a", maxAnswer+1), fix: "too long"},
	} {
		t.Run(name, func(t *testing.T) {
			r := newAskRun()
			r.record("person", uuid.New(), 0, "Alex Example")
			r.record("case", uuid.New(), 12, "Passport")
			r.record("person", uuid.New(), 0, "Kim Same")
			r.team = []tenants.Member{{DisplayName: "Kim Same"}}
			r.sawNumbers(`{"total":3,"opened_on":"2026-11-05","people":1234,"phones":["+16135550123"]}`)
			got, err := r.check(tc.in)
			var fix *ToolError
			switch {
			case tc.fix == "" && (err != nil || got != tc.want):
				t.Errorf("got %q, %v; want %q", got, err, tc.want)
			case tc.fix != "" && (!errors.As(err, &fix) || !strings.Contains(fix.Message, tc.fix)):
				t.Errorf("err = %v, want one naming %q", err, tc.fix)
			}
		})
	}
}

// A record keeps its ref; a record of an earlier answer is kept with the
// new one only if it is named again.
func TestAskRecords(t *testing.T) {
	r := newAskRun()
	old, id := uuid.New(), uuid.New()
	r.known["person:1"], r.refOf[old] = AskRecord{Ref: "person:1", Kind: "person", ID: old, Label: "Sam"}, "person:1"
	if a, b := r.record("person", id, 0, "Alex"), r.record("person", id, 0, "Alex"); a != "person:2" || b != a || len(r.shown) != 1 {
		t.Errorf("refs %s and %s, shown %v", a, b, r.shown)
	}
	if _, err := r.check("[person:1] and [person:2]"); err != nil || len(r.shown) != 2 {
		t.Errorf("shown = %v (%v), want both", r.shown, err)
	}
	if _, err := r.resolve("case", "person:1"); err == nil {
		t.Error("a person passed as a case")
	}
	if got, err := r.resolve("person", "[person:1]"); err != nil || got.ID != old {
		t.Errorf("resolve = %v, %v", got, err)
	}
}

func TestAskPick(t *testing.T) {
	names := []string{"Passport", "Pension", "Tax credit"}
	same := func(s string) string { return s }
	for in, want := range map[string]string{"passport": "Passport", " tax ": "Tax credit", "p": "", "visa": ""} {
		got, err := pick("case topic", in, names, same)
		if got != want || (want == "") != (err != nil) {
			t.Errorf("pick(%q) = %q, %v", in, got, err)
		}
		if want == "" && !strings.Contains(err.Error(), "Pension") {
			t.Errorf("%q: %v does not list the topics", in, err)
		}
	}
	if _, err := pick("tag", "x", nil, same); err == nil || !strings.Contains(err.Error(), "none at all") {
		t.Errorf("err = %v", err)
	}
}

func TestAskFieldValue(t *testing.T) {
	for _, tc := range []struct {
		kind     contacts.FieldKind
		in, want string
	}{
		{contacts.FieldYesNo, "Oui", "true"}, {contacts.FieldYesNo, "no", "false"}, {contacts.FieldYesNo, "maybe", ""},
		{contacts.FieldNumber, "12", "12"}, {contacts.FieldNumber, "a dozen", ""}, {contacts.FieldText, "Ward 3", `"Ward 3"`},
	} {
		got, err := askFieldValue(tc.kind, tc.in)
		if string(got) != tc.want || (tc.want == "") != (err != nil) {
			t.Errorf("%s %q = %s, %v", tc.kind, tc.in, got, err)
		}
	}
}

// Blanks a model sends for filters it leaves out are no filter.
func TestAskPeopleEmpty(t *testing.T) {
	if !(askPeople{Tags: []string{""}, RidingLevel: "federal"}).empty() {
		t.Error("blanks count as a filter")
	}
	no := false
	for _, p := range []askPeople{{City: "Ottawa"}, {Tags: []string{"Seniors"}}, {HasEmail: &no}} {
		if p.empty() {
			t.Errorf("%+v is empty", p)
		}
	}
}

// A question whose job died reads as failed, and only the records an
// answer names are returned.
func TestAskMessage(t *testing.T) {
	now := time.Now()
	row := assistdb.AskMessage{Status: AskPending, CreatedAt: now.Add(-askGivenUp - time.Second), Steps: []byte("[]"), Records: []byte("[]")}
	if got, err := askMessage(row, now); err != nil || got.Status != OutcomeFailed {
		t.Errorf("status = %q, %v", got.Status, err)
	}
	row = assistdb.AskMessage{Status: AskAnswered, Answer: "See [case:2].", CreatedAt: now, Steps: []byte("[]"),
		Records: []byte(`[{"ref":"case:1","kind":"case","label":"a"},{"ref":"case:2","kind":"case","label":"b"}]`)}
	if got, err := askMessage(row, now); err != nil || len(got.Records) != 1 || got.Records[0].Label != "b" {
		t.Errorf("records = %v, %v", got.Records, err)
	}
}

func TestAskLanguage(t *testing.T) {
	for q, want := range map[string]string{
		"Quels dossiers sont en retard?": "French", "Résume le dossier 1.": "French", "Combien de personnes?": "French",
		"Which cases are overdue?": "English", "What are Hélène Fictive's cases?": "English", "Show me passport cases": "English",
	} {
		if got := languageOf(q); got != want {
			t.Errorf("%q is %s, want %s", q, got, want)
		}
	}
}

func TestAskKeepsWhatItNames(t *testing.T) {
	r := newAskRun()
	for i := range askKept + 50 {
		r.record("person", uuid.New(), 0, fmt.Sprint("Person ", i))
	}
	r.answer = "It is [person:1]."
	kept := r.kept()
	if len(kept) != askKept || kept[0].Ref != "person:1" || kept[1].Ref != "person:52" {
		t.Errorf("kept %d, first %v and %v", len(kept), kept[0], kept[1])
	}
}

// Nothing is done until the member approves it, and an answer may not say
// otherwise (decision 0103).
func TestAskClaims(t *testing.T) {
	for text, want := range map[string][2]bool{ // refused without a plan, and with one
		"I created the task.":                           {true, true},
		"I've added a note.":                            {true, true},
		"J’ai créé la tâche.":                           {true, true},
		"The task has been created.":                    {false, true},
		"La tâche a été ajoutée.":                       {false, true},
		"I prepared a task, and saved a list.":          {false, true},
		"I also saved a list.":                          {true, true},
		"J’ai aussi enregistré une liste.":              {true, true},
		"I have prepared a task.":                       {true, false},
		"J'ai préparé une tâche à approuver.":           {true, false},
		"The case was created on Monday by Sam.":        {false, false},
		"I cannot do that yet. Alex has 1 case.":        {false, false},
		"Sam added a note: the form has been received.": {false, false},
	} {
		r := newAskRun()
		if got := r.checkClaims(text) != nil; got != want[0] {
			t.Errorf("without a plan, %q refused = %v", text, got)
		}
		r.plan = []PlanItem{{Kind: PlanTask}}
		if got := r.checkClaims(text) != nil; got != want[1] {
			t.Errorf("with a plan, %q refused = %v", text, got)
		}
	}
}

// An item's text is read outside the conversation: names, not refs.
func TestPlanText(t *testing.T) {
	r := newAskRun()
	r.record("person", uuid.New(), 0, "Alex Example")
	r.record("case", uuid.New(), 12, "Passport")
	r.sawNumbers("12")
	for in, want := range map[string]string{
		"Call [person:1] about [case:12]": "Call Alex Example about case 12",
		"Follow up on case case:12":       "Follow up on case 12",
		" **Call** the office ":           "Call the office",
		"Call person:4":                   "",
		"Call about 57 forms":             "",
		"Call [name]":                     "",
		"":                                "",
		strings.Repeat("x", 201):          "",
	} {
		got, err := r.planText(in, "title", 200)
		if got != want || (err != nil) != (want == "") {
			t.Errorf("%q = %q, %v; want %q", in, got, err, want)
		}
	}
	r.french = true
	if got, err := r.planText("Appeler [person:1], [case:12]", "title", 200); err != nil || got != "Appeler Alex Example, dossier 12" {
		t.Errorf("in French: %q, %v", got, err)
	}
}

// Plans are offered only for what a question asks to have made.
func TestAsksFor(t *testing.T) {
	for q, want := range map[string]string{
		"Make a task for each overdue case":                       "task",
		"Remind me to call Alex tomorrow":                         "task",
		"Add a note to case 1 and save a list of French speakers": "case_note list",
		"Ajoute une tâche pour rappeler Luc":                      "task",
		"Crée une liste des francophones":                         "list",
		"Écris une note au dossier 4":                             "case_note",
		"Enregistre une liste des gens de Kanata":                 "list",
		"Make a list of the people whose cases are overdue":       "",
		"Fais une liste des gens avec un dossier ouvert":          "",
		"Save a list of French speakers and add a note to case 1": "case_note list",
		"What tasks do I have?":                                   "",
		"Give me my tasks for this week":                          "",
		"Give Sam Sample a task to call the office":               "task",
		"I need a list of volunteers":                             "list",
		"Which tasks need doing?":                                 "",
		"What tasks were added this week?":                        "",
		"Which tasks are overdue?":                                "",
		"Quelles sont mes tâches?":                                "",
		"List the open cases":                                     "",
		"What do the notes on case 1 say?":                        "",
		"J’ai besoin d’une liste de bénévoles":                    "list",
		"Que dit la note au dossier 1?":                           "",
		"Give me what I need to know before I call Sam":           "",
		"Close case number 2":                                     "",
		"Email Alex that the passport is coming":                  "",
	} {
		got := []string{}
		for _, k := range []string{PlanTask, PlanNote, PlanList} {
			if asksFor(q)[k] {
				got = append(got, k)
			}
		}
		if s := strings.Join(got, " "); s != want {
			t.Errorf("%q asks for %q, want %q", q, s, want)
		}
	}
}

func TestPlanDays(t *testing.T) {
	friday := time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)
	r := &askRun{asked: "Make me a task to call Sam"}
	if r.checkDay(friday) == nil {
		t.Error("took a day nobody gave")
	}
	r.asked = "Make me a task to call Sam on Monday"
	if r.checkDay(friday) == nil {
		t.Error("took a Friday for Monday")
	}
	if err := r.checkDay(friday); err != nil {
		t.Errorf("sent back twice: %v", err)
	}
	for _, asked := range []string{"Call Sam by Friday", "Rappelle Luc vendredi", "Call Sam tomorrow", "Call Sam on December 25", "Rappelle Luc demain"} {
		r = &askRun{asked: asked}
		if err := r.checkDay(friday); err != nil {
			t.Errorf("%q: %v", asked, err)
		}
	}
}

func TestNameCase(t *testing.T) {
	r := newAskRun()
	r.record("case", uuid.New(), 12, "Passport lost")
	for _, tt := range [][2]string{
		{"Follow up on [case:12].", "Follow up on [case:12] (Passport lost)"},
		{"Follow up on case:12, passport lost", "Follow up on case:12, passport lost"},
		{"Call the office", "Call the office"},
		{strings.Repeat("x", 185) + " [case:12]", strings.Repeat("x", 185) + " [case:12]"},
	} {
		if got := r.nameCase(tt[0]); got != tt[1] {
			t.Errorf("%q = %q, want %q", tt[0], got, tt[1])
		}
	}
	for q, want := range map[string]bool{"a task to call Sam on Monday": true, "une tâche pour demain": true, "a task to call Sam": false} {
		if givesDay(q) != want {
			t.Errorf("givesDay(%q) = %v", q, !want)
		}
	}
}

func TestPlanFilter(t *testing.T) {
	yes := true
	r := &askRun{asked: "Save a list of our seniors in Kanata"}
	if err := r.checkFilter(askPeople{Tags: []string{"Senior"}, City: "Kanata"}); err != nil {
		t.Error(err)
	}
	if err := r.checkFilter(askPeople{Tags: []string{"Senior", "Volunteer"}, HasEmail: &yes}); err == nil || !strings.Contains(err.Error(), "Volunteer, has_email") {
		t.Errorf("err = %v", err)
	}
	if err := r.checkFilter(askPeople{Tags: []string{"Volunteer"}}); err != nil {
		t.Errorf("sent back twice: %v", err)
	}
	r = &askRun{asked: "Save a list of those with an email"}
	if err := r.checkFilter(askPeople{HasEmail: &yes}); err != nil {
		t.Error(err)
	}
}

// An answer that leaves out that nothing was done is sent back, once.
func TestAskUndone(t *testing.T) {
	for q, texts := range map[string][2]string{ // sent back, and let through
		"Close case number 2":                           {"I am closing it.", "I can’t close cases yet."},
		"Please email Alex":                             {"Their address is alex@example.test.", "I cannot do that yet. Their address is alex@example.test."},
		"Fermez le dossier 2":                           {"C’est noté.", "Je ne peux pas encore fermer un dossier."},
		"Make a list of people whose cases are overdue": {"It is Alex.", "I cannot make a list from cases."},
		"Make me a task to call Sam":                    {"Sam has 1 case.", "I can't: nobody has that name."},
	} {
		r := &askRun{question: q, may: asksFor(q)}
		if r.checkUndone(texts[1]) != nil {
			t.Errorf("%q: sent back %q", q, texts[1])
		}
		if r.checkUndone(texts[0]) == nil || r.checkUndone(texts[0]) != nil {
			t.Errorf("%q: %q was not sent back once", q, texts[0])
		}
	}
	// Half of what was asked for is not all of it.
	q := "Make a task for each open case, and save a list of French speakers"
	r := &askRun{question: q, may: asksFor(q), plan: []PlanItem{{Kind: PlanList}}}
	if err := r.checkUndone("I prepared both."); err == nil || !strings.Contains(err.Error(), "a task") {
		t.Errorf("half a plan: %v", err)
	}
	r = &askRun{question: q, may: asksFor(q), plan: []PlanItem{{Kind: PlanList}, {Kind: PlanTask}}}
	if err := r.checkUndone("I prepared both."); err != nil {
		t.Errorf("a whole plan: %v", err)
	}
	for _, q := range []string{"Which cases are overdue?", "Who closed case 2?", "Which people agreed to get our emails?"} {
		if r := (&askRun{question: q, may: asksFor(q)}); r.checkUndone("There is 1.") != nil {
			t.Errorf("%q was sent back", q)
		}
	}
}

func TestLanguageOf(t *testing.T) {
	for text, want := range map[string]string{
		"Écris un courriel à Marie Gagnon pour lui demander si elle a reçu son passeport.":   "French",
		"Préviens Luc que le bureau est fermé lundi.":                                        "French",
		"Quels dossiers a Marie?":                                                            "French",
		"Combien d'appels cette semaine?":                                                    "French",
		"Email Léa that her son's passport is ready.":                                        "English",
		"I'd like the cases that aren't assigned.":                                           "English",
		"What's Sam's address on Rue Principale?":                                            "English",
		"I have drafted an email in English and French for [person:1]. It is ready for you.": "English",
	} {
		if got := languageOf(text); got != want {
			t.Errorf("%q: %s, want %s", text, got, want)
		}
	}
}
