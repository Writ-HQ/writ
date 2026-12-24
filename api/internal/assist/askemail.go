package assist

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/contacts"
	"github.com/Writ-HQ/writ/api/internal/mailboxes"
	"github.com/Writ-HQ/writ/api/internal/messaging"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

// Emails in Ask Writ's plans (decision 0104). The agent writes a message
// once in each language and says whom it is for; Writ makes one email a
// person out of it, in their language, with their name and case number.
// Whoever asked reads, changes and approves them, and each goes from
// their own mailbox.

// Why someone was left out, or an email failed.
const (
	PlanRefusesEmail = "refuses_email"
	PlanBounced      = "bounced"
	PlanNoAddress    = "no_address"
	PlanMailbox      = "mailbox"
)

var (
	errRefusesEmail = errors.New("assist: they opted out of email")
	errBounced      = errors.New("assist: mail to their address bounced")
)

// planMessage is a message as the agent writes it.
type planMessage struct {
	To        []string `json:"to"`
	SubjectEN string   `json:"subject_en"`
	TextEN    string   `json:"text_en"`
	SubjectFR string   `json:"subject_fr"`
	TextFR    string   `json:"text_fr"`
}

func emailsTool() map[string]any {
	return map[string]any{"type": "array", "items": object(map[string]any{
		"to": map[string]any{"type": "array", "items": map[string]any{"type": "string"},
			"description": "Everyone this message is for: the ref of each one's case, such as case:12, or person:3 when it is about no case."},
		"subject_en": str("The subject in English."), "text_en": str("The whole email in English, from the greeting to {my_name}."),
		"subject_fr": str("The subject in French."), "text_fr": str("The same email in French."),
	}, "to")}
}

// recipient is someone a message is for, with the cases it is about.
type recipient struct {
	person contacts.Person
	ref    string
	cases  []AskRecord
}

// planEmails makes one email a person out of a message. Someone who may
// not be emailed is left out, with why. already are those the plan's
// other messages are for.
func (r *askRun) planEmails(ctx context.Context, in planMessage, already map[uuid.UUID]bool) ([]PlanItem, error) {
	who, err := r.recipients(ctx, in.To)
	if err != nil {
		return nil, err
	}
	if len(who) == 1 {
		if err := r.ownCases(ctx, who[0], in); err != nil {
			return nil, err
		}
	}
	out := make([]PlanItem, 0, len(who))
	for _, to := range who {
		if already[to.person.ID] {
			return nil, &ToolError{Message: fmt.Sprintf("%s is in two messages. Write each person one email.", to.ref)}
		}
		already[to.person.ID] = true
		it := PlanItem{Kind: PlanEmail, Status: PlanProposed, PersonID: &to.person.ID, About: r.known[to.ref].Label}
		if len(to.cases) > 0 {
			it.CaseID, it.CaseNumber = &to.cases[0].ID, refNumber(to.cases[0].Ref)
		}
		if it.To, it.Problem, err = r.addressFor(ctx, to.person); err != nil {
			return nil, err
		}
		if it.Problem != "" {
			it.Status = PlanLeftOut
			out = append(out, it)
			continue
		}
		if it.Subject, it.Text, err = r.writeTo(to, in); err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	return out, nil
}

// recipients reads refs of cases and people, each person once.
func (r *askRun) recipients(ctx context.Context, refs []string) ([]*recipient, error) {
	if len(refs) == 0 {
		return nil, &ToolError{Message: "to is empty: give the ref of each case or person it is for."}
	}
	var out []*recipient
	for _, ref := range refs {
		person, err := r.resolve("person", ref)
		var about *AskRecord
		if err != nil {
			c, err := r.caseOf(ctx, ref)
			if err != nil {
				return nil, err
			}
			p, ok, err := r.personOf(ctx, c)
			if err != nil {
				return nil, err
			}
			if !ok {
				return nil, &ToolError{Message: c.Ref + " is for someone whose record is deleted. Leave it out, and say so."}
			}
			person, about = p, &c
		}
		i := slices.IndexFunc(out, func(to *recipient) bool { return to.person.ID == person.ID })
		if i < 0 {
			p, err := r.svc.People.GetPerson(ctx, r.user, r.m, person.ID)
			if errors.Is(err, contacts.ErrNotFound) {
				return nil, &ToolError{Message: person.Ref + " is no longer there. Leave them out, and say so."}
			}
			if err != nil {
				return nil, err
			}
			// The conversation goes when they are erased.
			r.person(p.ID, p.FirstName, p.LastName)
			i, out = len(out), append(out, &recipient{person: p, ref: person.Ref})
		}
		if about != nil && !slices.ContainsFunc(out[i].cases, func(c AskRecord) bool { return c.ID == about.ID }) {
			out[i].cases = append(out[i].cases, *about)
		}
	}
	return out, nil
}

// ownCases adds to what an email to one person is about the cases of
// theirs that it names.
func (r *askRun) ownCases(ctx context.Context, to *recipient, in planMessage) error {
	for _, m := range recordRef.FindAllStringSubmatch(in.SubjectEN+"\n"+in.TextEN+"\n"+in.SubjectFR+"\n"+in.TextFR, -1) {
		c, ok := r.known[m[1]]
		if !ok || c.Kind != "case" || slices.ContainsFunc(to.cases, func(has AskRecord) bool { return has.ID == c.ID }) {
			continue
		}
		p, ok, err := r.personOf(ctx, c)
		if err != nil {
			return err
		}
		if ok && p.ID == to.person.ID {
			to.cases = append(to.cases, c)
		}
	}
	return nil
}

var (
	greetingRun = regexp.MustCompile(`^((?:Dear|Hello|Hi|Bonjour) [^,\n.]{1,60},)[ \t]+`)
	signOffRun  = regexp.MustCompile(`([.!?])[ \t]+((?:Sincerely|Best regards|Kind regards|Regards|Best|Thank you|Cordialement|Sincères salutations|Bien à vous),)[ \t]+`)
)

// layOut puts an email written on one line into paragraphs.
func layOut(text string) string {
	if strings.Contains(text, "\n") {
		return text
	}
	return signOffRun.ReplaceAllString(greetingRun.ReplaceAllString(text, "$1\n\n"), "$1\n\n$2\n")
}

// addressFor is where to write to someone, or why not to: their first
// address that takes mail.
func (r *askRun) addressFor(ctx context.Context, p contacts.Person) (address, problem string, err error) {
	if len(p.Emails) == 0 {
		return "", PlanNoAddress, nil
	}
	if p.Consent[contacts.ChannelEmail] == contacts.OptedOut {
		return "", PlanRefusesEmail, nil
	}
	for _, a := range p.Emails {
		bounced, err := r.bounced(ctx, a)
		if err != nil {
			return "", "", err
		}
		if !bounced {
			return a, "", nil
		}
	}
	return "", PlanBounced, nil
}

// writeTo is a message as one person gets it.
func (r *askRun) writeTo(to *recipient, in planMessage) (subject, text string, err error) {
	hasEN := strings.TrimSpace(in.SubjectEN) != "" && strings.TrimSpace(in.TextEN) != ""
	hasFR := strings.TrimSpace(in.SubjectFR) != "" && strings.TrimSpace(in.TextFR) != ""
	french := to.person.Language == contacts.LanguageFrench
	if to.person.Language == contacts.LanguageUnknown {
		french = hasFR && (r.french || !hasEN)
	}
	switch {
	case french && !hasFR:
		return "", "", &ToolError{Message: to.ref + "'s language is French: give subject_fr and text_fr too, saying the same."}
	case !french && !hasEN:
		return "", "", &ToolError{Message: to.ref + "'s language is English: give subject_en and text_en too, saying the same."}
	}
	subject, text = in.SubjectEN, in.TextEN
	if french {
		subject, text = in.SubjectFR, in.TextFR
	}
	if subject, err = r.fill(to, strings.Join(strings.Fields(subject), " "), "subject", mailboxes.MaxSubject, french); err != nil {
		return "", "", err
	}
	if text, err = r.fill(to, text, "text", maxPlanNote, french); err != nil {
		return "", "", err
	}
	return subject, layOut(dearFR.ReplaceAllString(text, "Bonjour ")), r.checkGreeting(to, text)
}

// checkGreeting refuses an email that greets someone it does not go to:
// asked to write to an agency, a model writes to it at the constituent's
// address.
func (r *askRun) checkGreeting(to *recipient, text string) error {
	m := greeting.FindStringSubmatch(text)
	if m == nil {
		return nil
	}
	greeted := strings.ToLower(m[1])
	for _, name := range strings.Fields(to.person.FirstName + " " + to.person.LastName + " " + r.known[to.ref].Label) {
		if strings.Contains(greeted, strings.ToLower(name)) {
			return nil
		}
	}
	return &ToolError{Message: fmt.Sprintf("this email greets %q but goes to %s, %s. Greet them by {first_name}. You can write only to people in the records: if it is meant for an office or an agency, prepare nothing and say that you cannot.",
		m[1], to.ref, r.known[to.ref].Label)}
}

// namePlaceholders words the placeholders of a message that an answer
// quotes: the emails themselves are below it, filled in.
func (r *askRun) namePlaceholders(text string) string {
	words := map[string][2]string{"first_name": {"their name", "leur nom"}, "case_number": {"their case number", "leur numéro de dossier"}, "my_name": {r.me, r.me}}
	return placeholder.ReplaceAllStringFunc(text, func(s string) string {
		w, ok := words[strings.ToLower(placeholder.FindStringSubmatch(s)[1])]
		switch {
		case !ok:
			return s
		case r.french:
			return w[1]
		}
		return w[0]
	})
}

var (
	placeholder = regexp.MustCompile(`\{+\s*([\p{L}_ ]+?)\s*\}+`)
	// myName is the gap a model leaves for the sender's name.
	myName   = regexp.MustCompile(`(?i)[\[{]+\s*(?:my|your|votre|mon)[ _](?:full )?(?:name|nom)\s*[\]}]+`)
	greeting = regexp.MustCompile(`(?i)^\s*(?:dear|hello|hi|hey|good (?:morning|afternoon|evening)|bonjour|bonsoir|salut|ch(?:er|ère)s?(?:\(e\))?)[ ,]+([^,\n:!.]+)[,\n:!.]`)
	// dearFR has to know whether they are a man or a woman. Writ does not.
	dearFR = regexp.MustCompile(`(?i)^\s*ch(?:er|ère)(?:\(e\)|·e|/ère)?\s+(?:(?:monsieur|madame|m\.|mme)\s+)?`)
	// aCaseNumber is a case named by a number.
	aCaseNumber = regexp.MustCompile(`(?i)\b(?:cases?|dossiers?)\s*(?:number|numéro|n[o°]\.?|#)?\s*:?\s*(\d+)`)
)

// fill puts one person's details into a message, and refuses one that
// tells them of somebody else.
func (r *askRun) fill(to *recipient, text, field string, most int, french bool) (string, error) {
	text = myName.ReplaceAllLiteralString(text, r.me)
	var bad string
	text = placeholder.ReplaceAllStringFunc(text, func(s string) string {
		switch strings.ToLower(strings.ReplaceAll(placeholder.FindStringSubmatch(s)[1], " ", "_")) {
		case "first_name":
			if n := strings.TrimSpace(to.person.FirstName); n != "" {
				return n
			}
			return r.known[to.ref].Label
		case "case_number":
			if len(to.cases) == 0 {
				bad = to.ref + " is given without a case, so there is no {case_number}. Give the case's ref in to, or leave the number out."
				return s
			}
			numbers := make([]string, len(to.cases))
			for i, c := range to.cases {
				numbers[i] = strconv.FormatInt(refNumber(c.Ref), 10)
				r.sawNumbers(numbers[i])
			}
			if french {
				return strings.Join(numbers, " et ")
			}
			return strings.Join(numbers, " and ")
		}
		bad = fmt.Sprintf("Writ cannot fill in %s: only {first_name}, {case_number} and {my_name}. Write the rest in full.", s)
		return s
	})
	if bad != "" {
		return "", &ToolError{Message: bad}
	}
	text, err := r.plainText(r.comingYear(text), field, most, french)
	if err != nil {
		return "", err
	}
	for _, m := range aCaseNumber.FindAllStringSubmatch(text, -1) {
		if !slices.ContainsFunc(to.cases, func(c AskRecord) bool { return strconv.FormatInt(refNumber(c.Ref), 10) == m[1] }) {
			return "", &ToolError{Message: fmt.Sprintf("the email to %s names case %s, which is not one it is about. Write {case_number} for each one's own.", to.ref, m[1])}
		}
	}
	lower := strings.ToLower(text)
	for _, rec := range r.known {
		if rec.Kind != "person" || rec.ID == to.person.ID || !strings.Contains(rec.Label, " ") || rec.Label == r.me ||
			strings.Contains(strings.ToLower(r.question), strings.ToLower(rec.Label)) {
			continue
		}
		if strings.Contains(lower, strings.ToLower(rec.Label)) {
			return "", &ToolError{Message: fmt.Sprintf("the email to %s names someone else, %s. Write {first_name} for each one's own name, and tell nobody about another person.", to.ref, rec.Ref)}
		}
	}
	return text, nil
}

func refNumber(ref string) int64 {
	n, _ := strconv.ParseInt(ref[strings.Index(ref, ":")+1:], 10, 64)
	return n
}

// sendPlanEmail queues an email of an approved plan from the approver's
// mailbox. Whether the person may be emailed is asked again: days may
// have passed.
func (s *Service) sendPlanEmail(ctx context.Context, tx pgx.Tx, user auth.User, m tenants.Membership, it PlanItem) (uuid.UUID, error) {
	out, err := contacts.OptedOutOfEmail(ctx, tx, *it.PersonID)
	if err != nil {
		return uuid.Nil, err
	}
	if out {
		return uuid.Nil, errRefusesEmail
	}
	bounced, err := messaging.Suppressed(ctx, tx, m.Tenant.ID, it.To)
	if err != nil {
		return uuid.Nil, err
	}
	if bounced {
		return uuid.Nil, errBounced
	}
	w := mailboxes.Write{To: it.To, Subject: it.Subject, Text: it.Text}
	if it.CaseID != nil {
		w.CaseID = *it.CaseID
	}
	made, err := s.plans.Mail.SendEmailTx(ctx, tx, user, m, *it.PersonID, w)
	return made.ID, err
}

// emailProblem is planProblem for an email.
func emailProblem(err error) string {
	var invalid *mailboxes.InvalidError
	switch {
	case errors.Is(err, errRefusesEmail):
		return PlanRefusesEmail
	case errors.Is(err, errBounced):
		return PlanBounced
	case errors.Is(err, mailboxes.ErrNotFound):
		return PlanGone
	case errors.Is(err, mailboxes.ErrMailboxRequired), errors.Is(err, mailboxes.ErrNeedsReconnect):
		return PlanMailbox
	case errors.As(err, &invalid):
		switch invalid.Field {
		case "to":
			return PlanNoAddress
		case "case_id":
			return PlanGone
		}
		return PlanBadText
	}
	return ""
}

var (
	// mailVerb is "email her", said of the asker's own wish and not of
	// what someone else did.
	mailVerb   = regexp.MustCompile(`(?i)^\W*(?:(?:please|then|also|and|now|just|can you|could you|will you|would you|help me|i (?:want|need|have|would like|['’]d like) to|i['’]d like to|let['’]s)\W+)*(?:e-?mail|mail|notify|inform|let \S.* know|tell \S+|(?:write|reply|respond|reach out) (?:back )?to)\b`)
	mailVerbFR = regexp.MustCompile(`(?i)^\W*(?:(?:peux-tu|pouvez-vous|pourrais-tu|pourriez-vous|s['’]il (?:te|vous) pla[iî]t|je (?:veux|voudrais|dois)|j['’]aimerais|puis|ensuite|et|aussi|aide-moi à|aidez-moi à)\W+)*(?:écri(?:s|re|vez)[ -](?:\S+ )?(?:à|aux?|leur|lui)|(?:pré|a)(?:viens|venez|venir|vise[rz]?)|informe[rz]?|répond[sre]*(?:ez)? (?:à|aux?)|dis (?:à|aux?)|courriel(?:le)?[rz]?)(?:$|[^\p{L}])`)
	mailNoun   = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:send|write|draft|prepare|compose|make|create|envoi\p{L}*|envoy\p{L}*|écri(?:s|re|vez)|rédige\p{L}*|prépar\p{L}*|fai[st]|faites|faire)((?:\s+[^\s.;?!]+){0,6}?)\s+(?:e-?mails?|courriels?|messages?|reply|replies|réponses?)(?:$|[^\p{L}])`)
	notMail    = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:notes?|tasks?|tâches?|lists?|listes?|remind\p{L}*|rappel\p{L}*|to-?dos?|newsletters?|infolettres?|mailings?|text|sms|texto)(?:$|[^\p{L}])`)
	tellMe     = regexp.MustCompile(`(?i)\btell (?:me|us)\b`)
	sentences  = regexp.MustCompile(`[.;?!\n]|(?i:\s(?:and|et|then|puis)\s)`)
	mailParts  = regexp.MustCompile(`[.;,?!\n]|(?i:\s(?:and|et|then|puis)\s)`)
)

// asksForEmail is whether a question asks to have an email written. A
// task to email someone, or a list of who may be emailed, is not that.
func asksForEmail(question string) bool {
	if toAgency(question) {
		return false
	}
	for _, part := range mailParts.Split(question, -1) {
		if (mailVerb.MatchString(part) && !tellMe.MatchString(part)) || mailVerbFR.MatchString(part) {
			return true
		}
	}
	for _, part := range sentences.Split(question, -1) {
		if m := mailNoun.FindStringSubmatch(part); m != nil && !notMail.MatchString(m[1]+" ") {
			return true
		}
	}
	return false
}

var (
	agencyMail   = regexp.MustCompile(`(?i)\b(?:e-?mail|write|send|message|letter)\b[^.;?!]*?\bto (?:the|an?|their|his|her) ((?:[\p{L}'’-]+ ){0,3})(?:office|agency|department|ministry|embassy|consulate|minister|city|government)\b|\b(?:e-?mail|write to|send [^.;?!]* to) (?:the )?(?:IRCC|CRA|Service Canada)\b|\be-?mail the ((?:[\p{L}'’-]+ ){0,3})(?:office|agency|department|ministry|embassy|consulate)\b`)
	agencyMailFR = regexp.MustCompile(`(?i)(?:écri\p{L}*|envoi\p{L}*|envoy\p{L}*|courriel)[^.;?!]*? (?:au|aux|à la|à l['’]|à) ?(?:bureau|agence|ministère|ministre|services?|ambassade|consulat|ville|IRCC|ARC|Service Canada)(?:$|[^\p{L}])`)
	aboutPeople  = regexp.MustCompile(`(?i)\b(?:that|who|whose|about|people|person|everyone|with|in|of)\b`)
)

// toAgency is whether a question asks to write to an agency. That is the
// case agent's work, which checks consent to act (decision 0098).
func toAgency(question string) bool {
	m := agencyMail.FindStringSubmatch(question)
	return m != nil && !aboutPeople.MatchString(m[1]+m[2]) || agencyMailFR.MatchString(question)
}

var (
	toEveryone = regexp.MustCompile(`(?i)\b(?:every(?:one|body)?|all|each|anyone|people|those)\b|\btou(?:s|te|tes)\b|\bchaque\b|\bpersonnes\b|\bceux\b|\bcelles\b`)
	aboutCases = regexp.MustCompile(`(?i)\bcases?\b|\bdossiers?\b`)
)

// checkAudience compares who a plan writes to with who the last search
// found, when they asked for everyone it matches, and sends the plan back
// once when someone is missing or was added: a model that drops a name
// says "everyone" all the same.
func (r *askRun) checkAudience(written map[uuid.UUID]bool) error {
	if r.audienceDoubt || !toEveryone.MatchString(r.question) {
		return nil
	}
	found := r.matching
	if aboutCases.MatchString(r.question) && len(r.withCases) > 0 {
		found = r.withCases
	}
	if len(found) == 0 {
		return nil
	}
	var missing, added []string
	for _, id := range found {
		if ref := r.refOf[id]; !written[id] && !slices.Contains(missing, ref) {
			missing = append(missing, ref)
		}
	}
	for id := range written {
		if !slices.Contains(found, id) {
			added = append(added, r.refOf[id])
		}
	}
	if len(missing)+len(added) == 0 {
		return nil
	}
	slices.Sort(added)
	r.audienceDoubt = true
	message := "They asked for everyone who matches."
	if len(missing) > 0 {
		message += " Your last search also found " + strings.Join(missing, ", ") + "."
	}
	if len(added) > 0 {
		message += " It did not find " + strings.Join(added, ", ") + ", whom you wrote to."
	}
	return &ToolError{Message: message + " Call propose_plan again with exactly those who match, and say who is not included if anyone is not."}
}

var (
	draftStart = regexp.MustCompile(`(?m)^[ \t*_"«]*(?:(?:Subject|Objet|Sujet)\b[^\n:]{0,20}:|(?:Dear|Hello|Hi|Bonjour|Cher|Chère) [^\n]{1,60},[ \t]*$)`)
	hereItIs   = regexp.MustCompile(`(?:^|[.!?])[^.!?\n]*:\s*$`)
)

// withoutDraft cuts from an answer the emails it repeats, which the plan
// shows below it.
func (r *askRun) withoutDraft(text string) string {
	at := draftStart.FindStringIndex(text)
	if at == nil || at[0] == 0 || !slices.ContainsFunc(r.plan, func(it PlanItem) bool { return it.Kind == PlanEmail }) {
		return text
	}
	before := strings.TrimSpace(text[:at[0]])
	if intro := hereItIs.FindStringIndex(before); intro != nil && intro[0] > 0 {
		before = before[:intro[0]+1]
	}
	return before
}

var (
	emailWord   = regexp.MustCompile(`(?i)\be-?mails?\b|\bcourriels?\b`)
	noEmailWord = regexp.MustCompile(`(?i)\b(?:left out|opted|unsubscribed|bounced|refused|no e-?mail|not|cannot|can['’]t|without|except|tasks?)\b|sauf|\bpas\b|\bsans\b|exclu|désabonn|refus|tâches?`)
	aSentence   = regexp.MustCompile(`[.!?]\s+|\n+`)
)

// checkEmailed sends an answer back once when it says someone gets an
// email that the plan has none for.
func (r *askRun) checkEmailed(text string) error {
	if r.emailDoubt || !slices.ContainsFunc(r.plan, func(it PlanItem) bool { return it.Kind == PlanEmail }) {
		return nil
	}
	for _, part := range aSentence.Split(text, -1) {
		if !emailWord.MatchString(part) || noEmailWord.MatchString(part) {
			continue
		}
		for _, m := range recordRef.FindAllStringSubmatch(part, -1) {
			rec := r.known[m[1]]
			if rec.Kind != "person" {
				continue
			}
			if !slices.ContainsFunc(r.plan, func(it PlanItem) bool {
				return it.Kind == PlanEmail && it.Status != PlanLeftOut && *it.PersonID == rec.ID
			}) {
				r.emailDoubt = true
				return &ToolError{Message: fmt.Sprintf("There is no email to %s in your plan. If they should get one and were not left out, call propose_plan again with everything, each one's ref in \"to\". Otherwise say so.", rec.Ref)}
			}
		}
	}
	return nil
}

// tooManyToEmail is why more people than a plan holds are not emailed.
var tooManyToEmail = &ToolError{Message: "More than " + strconv.Itoa(PlanItems) + " people match, and a plan holds " + strconv.Itoa(PlanItems) +
	". That many is a mailing, which a person writes under Email. Prepare no emails: say so, and give the number of people."}

// plainText is planText with the language its refs are written in.
func (r *askRun) plainText(text, field string, most int, french bool) (string, error) {
	was := r.french
	r.french = french
	defer func() { r.french = was }()
	text, err := r.planText(text, field, most)
	if err == nil && utf8.RuneCountInString(text) < 2 {
		return "", &ToolError{Message: field + " is empty."}
	}
	return text, err
}
