package assist

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/Writ-HQ/writ/api/internal/contacts"
)

// Emails are offered only when a question asks for one to be written
// (decision 0104).
func TestAsksForEmail(t *testing.T) {
	for q, want := range map[string]bool{
		"Email everyone with an overdue passport case that we are on it":   true,
		"Email Alex that the passport is coming":                           true,
		"Please email them":                                                true,
		"Can you email Alex about it?":                                     true,
		"Write to Alex and say that the office is closed":                  true,
		"Write to everyone with an overdue case":                           true,
		"Send an email to Alex":                                            true,
		"Draft a short, polite email to Sam about the pension":             true,
		"Prepare a message for each person who is waiting":                 true,
		"Let everyone with a passport case know that the office is closed": true,
		"Find the overdue cases and email the people":                      true,
		"Make me a task to call Sam, and send Sam an email":                true,
		"I want to email Alex":                                             true,
		"Tell Marie that the form arrived":                                 true,
		"Reply to Sam that we got the form":                                true,
		"Écris un courriel à Marie":                                        true,
		"Écris à Marie que le formulaire est arrivé":                       true,
		"Envoie un courriel à tous les gens en retard":                     true,
		"Peux-tu écrire à Luc?":                                            true,
		"Préviens Luc que le bureau est fermé":                             true,
		"Informe Marie que le bureau est fermé":                            true,
		"Rédige un court message pour Luc":                                 true,

		"Email the people in Kanata that our office is closed": true,
		"Write to the people that the office is closed":        true,
		"Écris à Luc que le bureau est fermé":                  true,

		"Make me a task to email Alex":                              false,
		"Remind me to email Alex tomorrow":                          false,
		"Add a note that she agreed to get our emails":              false,
		"Write a note on case 1 that Marie sent an email":           false,
		"Create a list of French speakers who agreed to get emails": false,
		"Which people agreed to get our emails?":                    false,
		"Who has no email address?":                                 false,
		"What is Alex Example's email address?":                     false,
		"Which people in Ottawa can I email?":                       false,
		"What did the last email on case 1 say?":                    false,
		"Tell me about Sam's case":                                  false,
		"Tell me which cases are overdue":                           false,
		"Ajoute une tâche pour écrire à Luc":                        false,
		"Crée une liste des gens qui acceptent nos courriels":       false,
		"Quel est le courriel de Marie?":                            false,
		"Send an email to the passport office about Alex's case":    false,
		"Email the passport office about Alex":                      false,
		"Write to the ministry about case 3":                        false,
		"Write to IRCC about case 3":                                false,
		"Écris au bureau des passeports":                            false,
		"Écris une note au dossier 4":                               false,
		"Dis-moi quels dossiers sont en retard":                     false,
		"Give me what I need to know before I write to Sam":         false,
	} {
		if got := asksFor(q)[PlanEmail]; got != want {
			t.Errorf("%q asks for an email = %v, want %v", q, got, want)
		}
	}
}

// Each person gets the message in their language with their own details,
// and never anybody else's.
func TestWriteTo(t *testing.T) {
	r := newAskRun()
	r.me = "Jo Member"
	alex, luc := uuid.New(), uuid.New()
	r.record("person", alex, 0, "Alex Example")
	r.record("person", luc, 0, "Luc Inventé")
	r.record("case", uuid.New(), 12, "Passport")
	r.record("case", uuid.New(), 15, "Pension")
	to := func(id uuid.UUID, first string, l contacts.Language, cases ...string) *recipient {
		out := &recipient{person: contacts.Person{ID: id, FirstName: first, Language: l}, ref: r.refOf[id]}
		for _, c := range cases {
			out.cases = append(out.cases, r.known[c])
		}
		return out
	}
	both := planMessage{
		SubjectEN: "Your case {case_number}", TextEN: "Hello {first_name},\n\nWe are on it.\n\n{my_name}",
		SubjectFR: "Votre dossier {case_number}", TextFR: "Bonjour {first_name},\n\nNous y travaillons.\n\n[Votre nom]",
	}
	for _, tt := range []struct {
		to            *recipient
		in            planMessage
		subject, text string
		fix           string
	}{
		{to: to(alex, "Alex", contacts.LanguageEnglish, "case:12"), in: both, subject: "Your case 12", text: "Hello Alex,\n\nWe are on it.\n\nJo Member"},
		{to: to(luc, "Luc", contacts.LanguageFrench, "case:12", "case:15"), in: both, subject: "Votre dossier 12 et 15", text: "Bonjour Luc,\n\nNous y travaillons.\n\nJo Member"},
		{to: to(alex, "", contacts.LanguageUnknown, "case:12"), in: both, subject: "Your case 12", text: "Hello Alex Example,\n\nWe are on it.\n\nJo Member"},
		{to: to(luc, "Luc", contacts.LanguageFrench), in: planMessage{SubjectEN: "Hi", TextEN: "Hello"}, fix: "text_fr"},
		{to: to(alex, "Alex", contacts.LanguageEnglish), in: planMessage{SubjectFR: "Salut", TextFR: "Bonjour"}, fix: "text_en"},
		{to: to(alex, "Alex", contacts.LanguageEnglish), in: both, fix: "without a case"},
		{to: to(alex, "Alex", contacts.LanguageEnglish), in: planMessage{SubjectEN: "Hi", TextEN: "Hello {last_visit}"}, fix: "cannot fill in"},
		{to: to(alex, "Alex", contacts.LanguageEnglish), in: planMessage{SubjectEN: "Hi", TextEN: "Hello [date]"}, fix: "gap"},
		{to: to(alex, "Alex", contacts.LanguageEnglish), in: planMessage{SubjectEN: "Hi", TextEN: "It takes 57 days"}, fix: "57"},
		{to: to(alex, "Alex", contacts.LanguageEnglish), in: planMessage{SubjectEN: "Hi", TextEN: "Like luc inventé, you wait"}, fix: "someone else"},
		{to: to(alex, "Alex", contacts.LanguageEnglish), in: planMessage{SubjectEN: "Hi", TextEN: "Like [person:2], you wait"}, fix: "someone else"},
		{to: to(alex, "Alex", contacts.LanguageEnglish, "case:12"), in: planMessage{SubjectEN: "Hi", TextEN: "About [case:15]"}, fix: "case 15"},
		{to: to(luc, "Luc", contacts.LanguageFrench), in: planMessage{SubjectFR: "Salut", TextFR: "Chère Luc,\nMerci."}, subject: "Salut", text: "Bonjour Luc,\nMerci."},
		{to: to(alex, "Alex", contacts.LanguageEnglish), in: planMessage{SubjectEN: "Hi", TextEN: "Dear Passport Office,\nPlease help."}, fix: "greets"},
		{to: to(alex, "Alex", contacts.LanguageEnglish), in: planMessage{SubjectEN: "Hi", TextEN: "Hello,\nWe are closed."}, subject: "Hi", text: "Hello,\nWe are closed."},
	} {
		subject, text, err := r.writeTo(tt.to, tt.in)
		if tt.fix != "" {
			if err == nil || !strings.Contains(err.Error(), tt.fix) {
				t.Errorf("%+v: %q, %v; want a refusal with %q", tt.in, text, err, tt.fix)
			}
			continue
		}
		if err != nil || subject != tt.subject || text != tt.text {
			t.Errorf("%q / %q, %v; want %q / %q", subject, text, err, tt.subject, tt.text)
		}
	}
	// The member may name someone else themselves.
	r.question = "Tell Alex that Luc Inventé will call"
	if _, _, err := r.writeTo(to(alex, "Alex", contacts.LanguageEnglish), planMessage{SubjectEN: "Hi", TextEN: "Luc Inventé will call you."}); err != nil {
		t.Error(err)
	}
}

func TestNamePlaceholders(t *testing.T) {
	r := &askRun{me: "Jo Member"}
	if got := r.namePlaceholders("It says: Hello {first_name}, {my_name} {odd}"); got != "It says: Hello their name, Jo Member {odd}" {
		t.Errorf("%q", got)
	}
}

// An answer may not promise an email the plan does not hold.
func TestCheckEmailed(t *testing.T) {
	r := newAskRun()
	alex, sam := uuid.New(), uuid.New()
	r.record("person", alex, 0, "Alex Example")
	r.record("person", sam, 0, "Sam Sample")
	r.plan = []PlanItem{{Kind: PlanEmail, Status: PlanProposed, PersonID: &alex}, {Kind: PlanEmail, Status: PlanLeftOut, PersonID: &sam}}
	for text, refused := range map[string]bool{
		"I prepared an email to [person:1].":                                         false,
		"I prepared emails to [person:1] and [person:2].":                            true,
		"I prepared an email to [person:1]. [person:2] has no email address.":        false,
		"I prepared emails, but [person:2] opted out of email.":                      false,
		"I prepared an email to [person:1].\nI also prepared a task for [person:2].": false,
	} {
		r.emailDoubt = false
		if got := r.checkEmailed(text) != nil; got != refused {
			t.Errorf("%q refused = %v", text, got)
		}
	}
	if r.emailDoubt = false; r.checkEmailed("Emails for [person:2].") == nil || r.checkEmailed("Emails for [person:2].") != nil {
		t.Error("want it sent back once")
	}
}

func TestCheckLanguage(t *testing.T) {
	r := &askRun{french: true}
	if err := r.checkLanguage("J’ai préparé un courriel pour Marie, à approuver dans la liste."); err != nil {
		t.Error(err)
	}
	english := "I have prepared an email for Marie, for you to approve."
	if r.checkLanguage(english) == nil || r.checkLanguage(english) != nil {
		t.Error("want English sent back once")
	}
	if err := (&askRun{}).checkLanguage(english); err != nil {
		t.Error(err)
	}
}

// Asked for everyone, a plan that drops someone or adds someone is sent
// back once.
func TestCheckAudience(t *testing.T) {
	alex, sam, kim := uuid.New(), uuid.New(), uuid.New()
	plan := func(ids ...uuid.UUID) map[uuid.UUID]bool {
		out := map[uuid.UUID]bool{}
		for _, id := range ids {
			out[id] = true
		}
		return out
	}
	for _, tt := range []struct {
		question            string
		withCases, matching []uuid.UUID
		plan                map[uuid.UUID]bool
		want                string
	}{
		{"Email everyone with an overdue case", []uuid.UUID{alex, sam, alex}, nil, plan(alex, sam), ""},
		{"Email everyone with an overdue case", []uuid.UUID{alex, sam}, nil, plan(alex), "also found person:2."},
		{"Email everyone with an overdue case", []uuid.UUID{alex}, []uuid.UUID{alex, kim}, plan(alex, kim), "did not find person:3"},
		{"Écris à toutes les personnes de Kanata", nil, []uuid.UUID{alex, sam}, plan(sam), "also found person:1."},
		{"Email Alex about the case", []uuid.UUID{alex, sam}, nil, plan(alex), ""},
		{"Email all of them", nil, nil, plan(alex), ""},
	} {
		r := newAskRun()
		r.record("person", alex, 0, "Alex Example")
		r.record("person", sam, 0, "Sam Sample")
		r.record("person", kim, 0, "Kim Placeholder")
		r.question, r.withCases, r.matching = tt.question, tt.withCases, tt.matching
		err := r.checkAudience(tt.plan)
		if (err == nil) != (tt.want == "") || err != nil && !strings.Contains(err.Error(), tt.want) {
			t.Errorf("%s: %v, want %q", tt.question, err, tt.want)
		}
		if err := r.checkAudience(tt.plan); err != nil {
			t.Errorf("%s: sent back twice", tt.question)
		}
	}
}

func TestLayOut(t *testing.T) {
	for in, want := range map[string]string{
		"Bonjour Marie, Avez-vous reçu votre passeport? Cordialement, Avery Demo":   "Bonjour Marie,\n\nAvez-vous reçu votre passeport?\n\nCordialement,\nAvery Demo",
		"Dear Alex, We are closed on Monday. Sincerely, Avery Demo, Example Office": "Dear Alex,\n\nWe are closed on Monday.\n\nSincerely,\nAvery Demo, Example Office",
		"Dear Alex,\nSincerely, Avery":                                              "Dear Alex,\nSincerely, Avery",
		"We are closed.":                                                            "We are closed.",
	} {
		if got := layOut(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

// Asked twice for French, Writ words an answer itself when there is a
// plan to go with it.
func TestAnswerInFrench(t *testing.T) {
	r := newAskRun()
	r.french, r.question, r.asked = true, "Prépare une tâche pour moi", "Prépare une tâche pour moi"
	r.plan = []PlanItem{{Kind: PlanTask, Status: PlanProposed, Text: "Appeler"}}
	r.may = map[string]bool{PlanTask: true}
	in := json.RawMessage(`{"text":"I have prepared a task for you to approve below."}`)
	if _, err := r.give(t.Context(), in); err == nil {
		t.Error("want English sent back")
	}
	if _, err := r.give(t.Context(), in); err != nil || !strings.HasPrefix(r.answer, "J’ai préparé") {
		t.Errorf("%q, %v", r.answer, err)
	}
}

func TestWithoutDraft(t *testing.T) {
	r := newAskRun()
	answer := "I prepared an email for Marie. Here is the draft:\n\nSubject: Passport\n\nDear Marie,\n\nHave you received it?"
	if got := r.withoutDraft(answer); got != answer {
		t.Errorf("without a plan: %q", got)
	}
	r.plan = []PlanItem{{Kind: PlanEmail}}
	for in, want := range map[string]string{
		answer: "I prepared an email for Marie.",
		"J'ai préparé un courriel.\n\nBonjour Marie,\n\nAvez-vous reçu votre passeport?": "J'ai préparé un courriel.",
		"I prepared an email about the subject: passports.":                              "I prepared an email about the subject: passports.",
		"Here it is:\nDear Marie,\nHello":                                                "Here it is:",
	} {
		if got := r.withoutDraft(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}
