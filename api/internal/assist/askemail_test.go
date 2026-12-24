package assist

import (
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
