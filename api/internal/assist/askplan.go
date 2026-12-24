package assist

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/Writ-HQ/writ/api/internal/assist/assistdb"
	"github.com/Writ-HQ/writ/api/internal/audit"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/cases"
	"github.com/Writ-HQ/writ/api/internal/contacts"
	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/mailboxes"
	"github.com/Writ-HQ/writ/api/internal/tasks"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

// Ask Writ's plans (decision 0103): with an answer, the agent may prepare
// tasks, notes on cases, saved lists and emails (askemail.go, decision
// 0104). It does none of it. The member
// who asked chooses, changes and approves the items, and each is then
// done by its own module, as them.

const (
	// PlanItems is the most items in a plan.
	PlanItems = 25
	// PlanKept is how long a plan may be approved.
	PlanKept = 7 * 24 * time.Hour

	maxPlanNote = 5000
	maxPlanText = 10000
)

// The kinds of a plan's items.
const (
	PlanTask  = "task"
	PlanNote  = "case_note"
	PlanList  = "list"
	PlanEmail = "email"
)

// The states of a plan's item.
const (
	PlanProposed = "proposed"
	PlanDone     = "done"
	PlanFailed   = "failed"
	// PlanLeftOut is someone who may not be emailed.
	PlanLeftOut = "left_out"
)

// Why an item failed.
const (
	PlanGone      = "gone"
	PlanAssignee  = "assignee"
	PlanNameTaken = "name_taken"
	PlanBadText   = "bad_text"
)

var (
	// ErrPlanOver means the plan can no longer be approved.
	ErrPlanOver = errors.New("assist: the plan is over")
	// ErrBadPlan means the items sent repeat, are none or too many, or
	// one's text is empty or too long.
	ErrBadPlan = errors.New("assist: the items sent are not usable")
)

// PlanServices are the modules that do a plan's items.
type PlanServices struct {
	People *contacts.Service
	Cases  *cases.Service
	Tasks  *tasks.Service
	// Mail sends from the approver's own mailbox; nil without mailboxes.
	Mail *mailboxes.Service
}

// WithPlans gives the service what approving a plan needs.
func (s *Service) WithPlans(svc PlanServices) *Service {
	s.plans = svc
	return s
}

// PlanItem is one thing a plan would do. Personal data: never log it.
type PlanItem struct {
	ID     uuid.UUID
	Kind   string
	Status string
	// Text is a task's title, a note, a list's name or an email's text.
	Text string
	// Subject and To are an email's.
	Subject, To string
	PersonID    *uuid.UUID
	CaseID      *uuid.UUID
	CaseNumber  int64
	// About is the person's name or the case's summary.
	About      string
	AssigneeID *uuid.UUID
	DueOn      *time.Time
	Filter     *contacts.ListFilter
	Matches    int64
	Problem    string
	MadeID     *uuid.UUID
}

// Plan is the work prepared with an answer.
type Plan struct {
	Items     []PlanItem
	ExpiresAt time.Time
	Expired   bool
}

// PlanEdit is an item to do, as its approver wrote it. A nil AssigneeID
// is the approver.
type PlanEdit struct {
	ID         uuid.UUID
	Text       string
	Subject    string
	AssigneeID *uuid.UUID
	DueOn      *time.Time
}

func planItem(r assistdb.AskPlanItem) (PlanItem, error) {
	out := PlanItem{ID: r.ID, Kind: r.Kind, Status: r.Status, Text: r.Text, PersonID: idOrNil(r.PersonID), CaseID: idOrNil(r.CaseID),
		CaseNumber: r.CaseNumber.Int64, About: r.About, AssigneeID: idOrNil(r.AssigneeID), DueOn: r.DueOn, Matches: r.Matches.Int64, MadeID: idOrNil(r.MadeID)}
	for _, f := range []struct {
		from *string
		to   *string
	}{{r.Problem, &out.Problem}, {r.Subject, &out.Subject}, {r.ToAddress, &out.To}} {
		if f.from != nil {
			*f.to = *f.from
		}
	}
	if r.Filter != nil {
		if err := json.Unmarshal(r.Filter, &out.Filter); err != nil {
			return PlanItem{}, errors.New("assist: a stored list filter does not decode")
		}
	}
	return out, nil
}

func idOrNil(id uuid.NullUUID) *uuid.UUID {
	if !id.Valid {
		return nil
	}
	return &id.UUID
}

// addPlans puts each message's plan with it.
func addPlans(ctx context.Context, q *assistdb.Queries, conversationID uuid.UUID, messages []AskMessage, now time.Time) error {
	rows, err := q.ListAskPlanItems(ctx, conversationID)
	if err != nil {
		return err
	}
	for i := range messages {
		m := &messages[i]
		for _, r := range rows {
			if r.MessageID != m.ID || m.AnsweredAt == nil {
				continue
			}
			it, err := planItem(r)
			if err != nil {
				return err
			}
			if m.Plan == nil {
				over := m.AnsweredAt.Add(PlanKept)
				m.Plan = &Plan{ExpiresAt: over, Expired: !now.Before(over)}
			}
			m.Plan.Items = append(m.Plan.Items, it)
		}
	}
	return nil
}

// ApprovePlan does the items sent of one of the caller's plans, in the
// plan's order, and returns the conversation with what became of each.
//
// An item and its being done are written in one transaction, under a lock
// on it, so approving again, or twice at once, does nothing twice. One
// that its module refuses is marked with why, and the rest go on.
func (s *Service) ApprovePlan(ctx context.Context, user auth.User, m tenants.Membership, conversationID, messageID uuid.UUID, edits []PlanEdit) (AskConversation, error) {
	if err := allowed(m, tenants.CaseRead); err != nil {
		return AskConversation{}, err
	}
	if len(edits) < 1 || len(edits) > PlanItems {
		return AskConversation{}, ErrBadPlan
	}
	sent := make(map[uuid.UUID]PlanEdit, len(edits))
	for _, e := range edits {
		e.Text, e.Subject = strings.TrimSpace(e.Text), strings.TrimSpace(e.Subject)
		if n := utf8.RuneCountInString(e.Text); n < 1 || n > maxPlanText || !utf8.ValidString(e.Text) || strings.ContainsRune(e.Text, 0) {
			return AskConversation{}, ErrBadPlan
		}
		sent[e.ID] = e
	}
	if len(sent) != len(edits) {
		return AskConversation{}, ErrBadPlan
	}

	var todo []uuid.UUID
	if err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		var err error
		todo, err = s.takePlan(ctx, tx, user, m, conversationID, messageID, sent)
		return err
	}); err != nil {
		return AskConversation{}, err
	}
	for _, id := range todo {
		if err := s.doPlanItem(ctx, user, m, id); err != nil {
			return AskConversation{}, err
		}
	}
	return s.AskConversation(ctx, user, m, conversationID)
}

// takePlan keeps the approver's changes and records the approval, and
// returns the items to do, in order.
func (s *Service) takePlan(ctx context.Context, tx pgx.Tx, user auth.User, m tenants.Membership, conversationID, messageID uuid.UUID, sent map[uuid.UUID]PlanEdit) ([]uuid.UUID, error) {
	q := assistdb.New(tx)
	row, err := q.GetAskConversationForUpdate(ctx, conversationID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	c, err := s.askConversation(ctx, q, row)
	if err != nil {
		return nil, err
	}
	at := slices.IndexFunc(c.Messages, func(msg AskMessage) bool { return msg.ID == messageID })
	if at < 0 || c.Messages[at].Plan == nil {
		return nil, ErrNotFound
	}
	plan := c.Messages[at].Plan
	if plan.Expired {
		return nil, ErrPlanOver
	}
	var todo []uuid.UUID
	counts := map[string]any{}
	for _, it := range plan.Items {
		e, ok := sent[it.ID]
		if !ok {
			continue
		}
		delete(sent, it.ID)
		if it.Status == PlanDone {
			continue
		}
		if it.Status == PlanLeftOut {
			return nil, ErrBadPlan
		}
		change := assistdb.ChangeAskPlanItemParams{ID: it.ID, Text: e.Text}
		if it.Kind == PlanTask {
			change.AssigneeID, change.DueOn = nullID(cmp.Or(e.AssigneeID, &user.ID)), e.DueOn
		}
		if it.Kind == PlanEmail {
			if n := utf8.RuneCountInString(e.Subject); n < 1 || n > mailboxes.MaxSubject || !utf8.ValidString(e.Subject) || strings.ContainsFunc(e.Subject, unicode.IsControl) {
				return nil, ErrBadPlan
			}
			change.Subject = &e.Subject
		}
		if err := q.ChangeAskPlanItem(ctx, change); err != nil {
			return nil, err
		}
		todo = append(todo, it.ID)
		n, _ := counts[it.Kind].(int)
		counts[it.Kind] = n + 1
	}
	if len(sent) > 0 {
		return nil, ErrNotFound
	}
	if len(todo) == 0 {
		return nil, nil
	}
	if counts[PlanEmail] != nil {
		// Said before anything is done, not once for each email.
		if err := s.plans.Mail.ReadyTx(ctx, tx, user.ID); err != nil {
			return nil, mailFailure(err)
		}
	}
	return todo, audit.Record(ctx, tx, audit.Event{
		TenantID: m.Tenant.ID, ActorUserID: user.ID, Action: "assistant.plan_approved", EntityType: "ask_conversation", EntityID: conversationID,
		Metadata: counts,
	})
}

func (s *Service) doPlanItem(ctx context.Context, user auth.User, m tenants.Membership, id uuid.UUID) error {
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := assistdb.New(tx)
		row, err := q.GetAskPlanItemForUpdate(ctx, id)
		if err != nil {
			return err
		}
		if row.Status == PlanDone {
			return nil
		}
		it, err := planItem(row)
		if err != nil {
			return err
		}
		made, err := s.makePlanItem(ctx, tx, user, m, it)
		if err != nil {
			return err
		}
		return q.FinishAskPlanItem(ctx, assistdb.FinishAskPlanItemParams{ID: id, MadeID: nullID(&made)})
	})
	if err == nil {
		return nil
	}
	problem := planProblem(err)
	if problem == "" {
		return fmt.Errorf("assist: doing a plan's item: %w", err)
	}
	return database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		return assistdb.New(tx).FailAskPlanItem(ctx, assistdb.FailAskPlanItemParams{ID: id, Problem: &problem})
	})
}

func (s *Service) makePlanItem(ctx context.Context, tx pgx.Tx, user auth.User, m tenants.Membership, it PlanItem) (uuid.UUID, error) {
	switch it.Kind {
	case PlanTask:
		made, err := s.plans.Tasks.CreateTx(ctx, tx, user, m, tasks.New{Title: it.Text, PersonID: it.PersonID, AssigneeID: it.AssigneeID, DueOn: it.DueOn})
		return made.ID, err
	case PlanNote:
		made, err := s.plans.Cases.AddNoteTx(ctx, tx, user, m, *it.CaseID, it.Text)
		return made.ID, err
	case PlanList:
		made, err := s.plans.People.CreateListTx(ctx, tx, user, m, it.Text, *it.Filter)
		return made.ID, err
	case PlanEmail:
		return s.sendPlanEmail(ctx, tx, user, m, it)
	}
	return uuid.Nil, fmt.Errorf("assist: a plan's item of kind %q", it.Kind)
}

// planProblem is why a module refused an item, or "" for an error that is
// not about the item.
func planProblem(err error) string {
	var (
		task *tasks.InvalidError
		note *cases.InvalidError
		list *contacts.InvalidError
	)
	switch {
	case errors.Is(err, cases.ErrNotFound):
		return PlanGone
	case errors.Is(err, contacts.ErrListNameTaken):
		return PlanNameTaken
	case errors.As(err, &task):
		switch task.Field {
		case "person_id":
			return PlanGone
		case "assignee_id":
			return PlanAssignee
		}
		return PlanBadText
	case errors.As(err, &list):
		// A tag, field or riding in its filter that is no longer there.
		if list.Field != "name" {
			return PlanGone
		}
		return PlanBadText
	case errors.As(err, &note):
		return PlanBadText
	}
	return emailProblem(err)
}

// What a question asks to have prepared: something to make, and what. The
// agent is offered plans for nothing else, since a small model otherwise
// prepares notes and lists that nobody wanted. \b knows only ASCII, so
// words end where letters do.
var (
	toMake = anyWord(`make|create|add|save|give(?: \S+){0,3} an?|set up|prepare|draft|write|put|record|log|leave|build|keep|assign|remind|(?:need|want|like) an?` +
		`|fai[st]|faire|faites|cr[ée]{1,2}[rsz]?|créez|ajout\p{L}*|prépar\p{L}*|enregistr\p{L}*|sauvegard\p{L}*|donne[rz]?(?: \S+){0,3} une|mets|mettez|mettre|écri[st]|écrivez|écrire|note[rz]|assigne[rz]?|confie[rz]?|rappelle\p{L}*|(?:veux|voudrais|aimerais|besoin d['’]) ?une`)
	planWords = map[string]*regexp.Regexp{
		PlanTask: anyWord(`tasks?|to-?dos?|to do|remind(?:er|ers)?|follow-?ups?|tâches?|rappels?|rappelle-moi|suivis?`),
		PlanNote: anyWord(`notes?`),
		PlanList: anyWord(`lists?|listes?`),
	}
	aDay = anyWord(`today|tonight|tomorrow|day|days|weeks?|months?|due|deadline|end|by|before|morning|afternoon|mon|tue|wed|thu|fri|sat|sun` +
		`|aujourd['’]hui|demain|jours?|semaines?|mois|échéance|d['’]ici|avant|fin|matin|après-midi` +
		`|january|february|march|april|may|june|july|august|september|october|november|december` +
		`|janvier|février|mars|avril|mai|juin|juillet|août|septembre|octobre|novembre|décembre|jan|feb|mar|apr|aug|sept?|oct|nov|dec`)
	weekdays = map[time.Weekday]*regexp.Regexp{
		time.Monday: anyWord(`monday|lundi`), time.Tuesday: anyWord(`tuesday|mardi`), time.Wednesday: anyWord(`wednesday|mercredi`),
		time.Thursday: anyWord(`thursday|jeudi`), time.Friday: anyWord(`friday|vendredi`), time.Saturday: anyWord(`saturday|samedi`), time.Sunday: anyWord(`sunday|dimanche`),
	}
)

func anyWord(alternatives string) *regexp.Regexp {
	return regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:` + alternatives + `)(?:$|[^\p{L}])`)
}

// asksFor is the kinds of item a question asks to have prepared.
func asksFor(question string) map[string]bool {
	out := map[string]bool{}
	if asksForEmail(question) {
		out[PlanEmail] = true
	}
	if !toMake.MatchString(question) {
		return out
	}
	for kind, w := range planWords {
		if w.MatchString(question) {
			out[kind] = true
		}
	}
	// "a list of the people whose cases are overdue": lists hold people by
	// what is on their own record.
	if slices.ContainsFunc(clauses.Split(question, -1), ofCases.MatchString) {
		delete(out, PlanList)
	}
	return out
}

var (
	clauses = regexp.MustCompile(`[.;,?!]|(?i) (?:and|et|then|puis) `)
	ofCases = regexp.MustCompile(`(?i)\blist(?:es?|s)?\b.*\b(?:cases?|dossiers?)\b`)
	contact = regexp.MustCompile(`(?i)mail|courriel|courrier|phone|télé|text|sms|consent|agree|accept|opt|contact|call|appel|newsletter|infolettre|abonn|subscri|reach|joindre`)
)

// checkFilter sends a list back once when it filters by what nobody
// mentioned: a small model fills in every filter it is offered.
func (r *askRun) checkFilter(who askPeople) error {
	if r.listDoubts {
		return nil
	}
	var extra []string
	asked := strings.ToLower(r.asked)
	for _, tag := range who.Tags {
		if tag = strings.TrimSpace(tag); tag != "" && !strings.Contains(asked, strings.ToLower(tag)) {
			extra = append(extra, "the tag "+tag)
		}
	}
	if !contact.MatchString(r.asked) {
		if who.Consent != nil {
			extra = append(extra, "consent")
		}
		if who.HasEmail != nil {
			extra = append(extra, "has_email")
		}
		if who.HasPhone != nil {
			extra = append(extra, "has_phone")
		}
	}
	if len(extra) == 0 {
		return nil
	}
	r.listDoubts = true
	return &ToolError{Message: "the list also filters by " + strings.Join(extra, ", ") + ". Leave out every filter they did not ask for."}
}

var dueDay = anyWord(`today|tonight|tomorrow|due|deadline|aujourd['’]hui|demain|échéance|d['’]ici`)

// givesDay is whether a question says when its tasks are due.
func givesDay(question string) bool {
	if dueDay.MatchString(question) {
		return true
	}
	for _, w := range weekdays {
		if w.MatchString(question) {
			return true
		}
	}
	return false
}

// checkDay sends back a due date that the question did not give, and one
// that falls on another weekday than the one it named. The second only
// once: "the day before Friday" is right to differ.
func (r *askRun) checkDay(d time.Time) error {
	var named []string
	for day, w := range weekdays {
		if w.MatchString(r.asked) {
			named = append(named, day.String())
		}
	}
	if len(named) == 0 && !aDay.MatchString(r.asked) && !strings.ContainsAny(r.asked, "0123456789") {
		return &ToolError{Message: "they gave no due date. Leave due_on out."}
	}
	if len(named) > 0 && !r.dayDoubts && !slices.Contains(named, d.Weekday().String()) {
		r.dayDoubts = true
		return &ToolError{Message: fmt.Sprintf("%s is a %s, but they said %s. Look at the days ahead.", d.Format(time.DateOnly), d.Weekday(), strings.Join(named, " or "))}
	}
	return nil
}

// planTool offers the kinds of item the question asks for.
func (r *askRun) planTool(people map[string]any) Tool {
	who := maps.Clone(people)
	delete(who, "search")
	kinds := map[string]any{}
	if r.may[PlanTask] {
		kinds["tasks"] = map[string]any{"type": "array", "items": object(map[string]any{
			"title": str("What to do, in a few words."), "person": str("The ref of the person it is about, if any."),
			"assignee": str("A team member's name, if they named one. Leave out for the person asking."), "due_on": str("The day it is due, YYYY-MM-DD, only if they gave one."),
		}, "title")}
	}
	if r.may[PlanNote] {
		kinds["notes"] = map[string]any{"type": "array", "items": object(map[string]any{
			"case": str("A case's ref or number."), "text": str("The note."),
		}, "case", "text")}
	}
	if r.may[PlanList] {
		kinds["lists"] = map[string]any{"type": "array", "items": object(map[string]any{
			"name": str("A short name."), "people": object(who),
		}, "name", "people")}
	}
	if r.may[PlanEmail] {
		kinds["emails"] = emailsTool()
	}
	return Tool{
		Name: "propose_plan", Description: "Prepare what they asked for, for them to check and approve. It does nothing by itself. Call it once with everything, then call answer.",
		InputSchema: object(kinds), Call: r.propose,
	}
}

// propose is the agent's tool: it checks a plan and keeps it with the
// answer. A second call replaces the first.
func (r *askRun) propose(ctx context.Context, input json.RawMessage) (string, error) {
	var in struct {
		Tasks []struct {
			Title    string `json:"title"`
			Person   string `json:"person"`
			Assignee string `json:"assignee"`
			DueOn    string `json:"due_on"`
		} `json:"tasks"`
		Notes []struct {
			Case string `json:"case"`
			Text string `json:"text"`
		} `json:"notes"`
		Lists []struct {
			Name   string    `json:"name"`
			People askPeople `json:"people"`
		} `json:"lists"`
		Emails []planMessage `json:"emails"`
	}
	if err := toolInput(input, &in); err != nil {
		return "", err
	}
	n := len(in.Tasks) + len(in.Notes) + len(in.Lists) + len(in.Emails)
	if n == 0 {
		return "", &ToolError{Message: "The plan is empty: give tasks, notes, lists or emails. A list needs a name and filters in people, and may be empty today."}
	}
	if n > PlanItems {
		return "", &ToolError{Message: fmt.Sprintf("A plan holds at most %d items. Prepare the ones that matter most and say so.", PlanItems)}
	}
	if len(in.Tasks) > 0 && !r.may[PlanTask] || len(in.Notes) > 0 && !r.may[PlanNote] || len(in.Lists) > 0 && !r.may[PlanList] || len(in.Emails) > 0 && !r.may[PlanEmail] {
		return "", &ToolError{Message: "Prepare only what they asked for."}
	}
	plan := make([]PlanItem, 0, n)
	for i, t := range in.Tasks {
		it, err := r.planTask(ctx, t.Title, t.Person, t.Assignee, t.DueOn)
		if err != nil {
			return "", inItem("tasks", i, err)
		}
		plan = append(plan, it)
	}
	if len(in.Tasks) > 0 && !r.dayDoubts && givesDay(r.question) && !slices.ContainsFunc(plan, func(it PlanItem) bool { return it.DueOn != nil }) {
		r.dayDoubts = true
		return "", &ToolError{Message: "they gave a day, and no task has it. Put it in due_on, as in the days ahead, unless it is not when the tasks are due."}
	}
	for i, t := range in.Notes {
		it, err := r.planNote(ctx, t.Case, t.Text)
		if err != nil {
			return "", inItem("notes", i, err)
		}
		plan = append(plan, it)
	}
	for i, l := range in.Lists {
		it, err := r.planList(ctx, l.Name, l.People)
		if err != nil {
			return "", inItem("lists", i, err)
		}
		if slices.ContainsFunc(plan, func(p PlanItem) bool { return p.Kind == PlanList && strings.EqualFold(p.Text, it.Text) }) {
			return "", inItem("lists", i, &ToolError{Message: "two lists cannot have one name."})
		}
		plan = append(plan, it)
	}
	for _, it := range plan {
		if err := r.checkLanguage(it.Text); err != nil {
			return "", err
		}
	}
	r.languageDoubt = false
	written := map[uuid.UUID]bool{}
	var leftOut []map[string]string
	for i, e := range in.Emails {
		if r.crowd && len(e.To) >= PlanItems {
			return "", tooManyToEmail
		}
		items, err := r.planEmails(ctx, e, written)
		if err != nil {
			return "", inItem("emails", i, err)
		}
		for _, it := range items {
			if it.Status == PlanLeftOut {
				leftOut = append(leftOut, map[string]string{"person": r.refOf[*it.PersonID], "why": leftOutWhy[it.Problem]})
			}
		}
		plan = append(plan, items...)
	}
	if len(plan) > PlanItems {
		return "", tooManyToEmail
	}
	if len(in.Emails) > 0 {
		if err := r.checkAudience(written); err != nil {
			return "", err
		}
	}
	r.plan = plan
	people := make([]int64, 0, len(in.Lists))
	for _, it := range plan {
		if it.Kind == PlanList {
			people = append(people, it.Matches)
		}
	}
	out := map[string]any{
		"prepared": len(plan) - len(leftOut), "tasks": len(in.Tasks), "notes": len(in.Notes), "lists": len(in.Lists), "people_in_each_list": people,
		"state": "not done: waiting for their approval",
	}
	if len(in.Emails) > 0 {
		out["emails"], out["left_out"] = len(written)-len(leftOut), leftOut
	}
	return r.result(out)
}

// leftOutWhy tells the model why someone gets no email.
var leftOutWhy = map[string]string{
	PlanRefusesEmail: "they opted out of email", PlanBounced: "mail to their address bounced", PlanNoAddress: "they have no email address",
}

// inItem says which item a mistake is in.
func inItem(list string, i int, err error) error {
	var fix *ToolError
	if errors.As(err, &fix) {
		return &ToolError{Message: fmt.Sprintf("%s, item %d: %s", list, i+1, fix.Message)}
	}
	return err
}

func (r *askRun) planTask(ctx context.Context, title, person, assignee, dueOn string) (PlanItem, error) {
	it := PlanItem{Kind: PlanTask, AssigneeID: &r.user.ID}
	p, err := r.taskPerson(ctx, person, title)
	if err != nil {
		return it, err
	}
	if p != nil {
		it.PersonID, it.About = &p.ID, p.Label
	}
	id, nobody, err := r.assignee(assignee)
	if err != nil {
		return it, err
	}
	if nobody {
		return it, &ToolError{Message: "a task needs someone to do it. Leave assignee out for the person asking."}
	}
	if id != nil {
		for _, t := range r.team {
			if t.UserID == *id && !t.Role.Can(tenants.PersonWrite) {
				return it, &ToolError{Message: "that team member may not take tasks. Leave assignee out, or name another."}
			}
		}
		it.AssigneeID = id
	}
	if it.DueOn, err = askDay("due_on", dueOn); err != nil {
		return it, err
	}
	if it.DueOn != nil {
		due := r.coming(*it.DueOn)
		it.DueOn = &due
		if it.DueOn.Before(r.today) || it.DueOn.After(r.today.AddDate(5, 0, 0)) {
			return it, &ToolError{Message: "due_on must be today or later. Today is " + r.today.Format(time.DateOnly) + "."}
		}
		if err := r.checkDay(*it.DueOn); err != nil {
			return it, err
		}
		r.sawNumbers(it.DueOn.Format(time.DateOnly))
	}
	it.Text, err = r.planText(r.nameCase(strings.Join(strings.Fields(title), " ")), "title", tasks.MaxTitleRunes)
	return it, err
}

// nameCase says what the one case in a task's title is about: "Follow up
// on case 21" alone tells its reader little.
func (r *askRun) nameCase(title string) string {
	refs := recordRef.FindAllStringSubmatch(title, -1)
	if len(refs) != 1 || !strings.HasPrefix(refs[0][1], "case:") {
		return title
	}
	about := r.known[refs[0][1]].Label
	if about == "" || strings.Contains(strings.ToLower(title), strings.ToLower(about)) || utf8.RuneCountInString(title+about) > tasks.MaxTitleRunes-10 {
		return title
	}
	// Its numbers came from Writ.
	r.sawNumbers(about)
	return strings.TrimSuffix(title, ".") + " (" + about + ")"
}

// taskPerson is who a task is about: as given, or else the one person its
// title names, by ref, by name or by their case.
func (r *askRun) taskPerson(ctx context.Context, ref, title string) (*AskRecord, error) {
	if strings.TrimSpace(ref) != "" {
		p, err := r.resolve("person", ref)
		return &p, err
	}
	found := map[uuid.UUID]AskRecord{}
	for _, m := range recordRef.FindAllStringSubmatch(title, -1) {
		rec, ok := r.known[m[1]]
		if ok && rec.Kind == "case" {
			var err error
			if rec, ok, err = r.personOf(ctx, rec); err != nil {
				return nil, err
			}
		}
		if ok && rec.Kind == "person" {
			found[rec.ID] = rec
		}
	}
	if len(found) == 0 {
		for _, rec := range r.known {
			if rec.Kind == "person" && rec.Label != "" && strings.Contains(strings.ToLower(title), strings.ToLower(rec.Label)) {
				found[rec.ID] = rec
			}
		}
	}
	if len(found) != 1 {
		return nil, nil
	}
	for _, rec := range found {
		return &rec, nil
	}
	return nil, nil
}

// personOf is who a case is for, now one of the people the conversation
// is about: it goes when they are erased. Not ok if their record is
// deleted.
func (r *askRun) personOf(ctx context.Context, rec AskRecord) (AskRecord, bool, error) {
	c, err := r.svc.Cases.GetCase(ctx, r.user, r.m, rec.ID)
	if errors.Is(err, cases.ErrNotFound) {
		return AskRecord{}, false, &ToolError{Message: rec.Ref + " is no longer there."}
	}
	if err != nil {
		return AskRecord{}, false, err
	}
	if c.Person.Deleted {
		r.people = append(r.people, c.Person.ID)
		return AskRecord{}, false, nil
	}
	r.person(c.Person.ID, c.Person.FirstName, c.Person.LastName)
	return r.known[r.refOf[c.Person.ID]], true, nil
}

func (r *askRun) planNote(ctx context.Context, ref, text string) (PlanItem, error) {
	it := PlanItem{Kind: PlanNote}
	c, err := r.caseOf(ctx, ref)
	if err != nil {
		return it, err
	}
	if _, _, err := r.personOf(ctx, c); err != nil {
		return it, err
	}
	var number int64
	if _, err := fmt.Sscanf(c.Ref, "case:%d", &number); err != nil {
		return it, err
	}
	it.CaseID, it.CaseNumber, it.About = &c.ID, number, c.Label
	it.Text, err = r.planText(text, "text", maxPlanNote)
	return it, err
}

func (r *askRun) planList(ctx context.Context, name string, who askPeople) (PlanItem, error) {
	it := PlanItem{Kind: PlanList}
	if strings.TrimSpace(who.Search) != "" {
		return it, &ToolError{Message: "a list is kept by tags, language, city, postal code, riding, consent, a custom field, or having an email or phone, not by names or cases. If the filters cannot say it, tell them so."}
	}
	if who.empty() {
		return it, &ToolError{Message: "a list needs at least one filter in people. A list cannot be kept by cases: if that is what they want, tell them so."}
	}
	if err := r.checkFilter(who); err != nil {
		return it, err
	}
	f, err := r.listFilter(ctx, who)
	if err != nil {
		return it, err
	}
	found, err := r.findFilter(ctx, f, "", 0)
	if err != nil {
		return it, err
	}
	it.Filter, it.Matches = &f, int64(len(found.IDs))
	it.Text, err = r.planText(strings.Join(strings.Fields(name), " "), "name", contacts.MaxListName)
	return it, err
}

// planText cleans an item's text: refs become the names they stand for,
// since the text leaves the conversation. As in an answer, a number that
// neither Writ nor the member gave is refused.
func (r *askRun) planText(text, field string, most int) (string, error) {
	text = strings.TrimSpace(markdown.Replace(text))
	unknown := ""
	text = recordRef.ReplaceAllStringFunc(text, func(s string) string {
		ref := strings.Trim(s, "[]")
		rec, ok := r.known[ref]
		if !ok {
			unknown = ref
			return s
		}
		if number, isCase := strings.CutPrefix(ref, "case:"); isCase {
			if r.french {
				return "dossier " + number
			}
			return "case " + number
		}
		return rec.Label
	})
	// "case [case:8]" is now "case case 8".
	text = caseTwice.ReplaceAllString(text, "$1 $2")
	if unknown != "" {
		return "", &ToolError{Message: fmt.Sprintf("no tool gave you %s.", unknown)}
	}
	n := utf8.RuneCountInString(text)
	if n < 1 || n > most || !utf8.ValidString(text) || strings.ContainsFunc(text, func(c rune) bool { return c < ' ' && c != '\n' }) {
		return "", &ToolError{Message: fmt.Sprintf("%s must be 1 to %d characters of plain text.", field, most)}
	}
	if gap := firstBlank(text); gap != "" {
		return "", &ToolError{Message: fmt.Sprintf("%s has a gap left to fill, %s. Write it in full or leave it out.", field, gap)}
	}
	for _, d := range aNumber.FindAllString(r.withoutDates(text), -1) {
		if !r.gave(d) {
			return "", &ToolError{Message: fmt.Sprintf("the number %s is in nothing you were given. Leave it out of %s.", d, field)}
		}
	}
	return text, nil
}

var caseTwice = regexp.MustCompile(`(?i)\b(case|dossier) (?:case|dossier) (\d)`)

var (
	// claimed is an answer saying that work is done. Nothing is, until the
	// member approves it.
	claimed = regexp.MustCompile(`(?i)\b(?:I|we)(?: have|['’]ve)?(?: now| just| also| then| already)? (?:added|created|made|saved|assigned|recorded|set up|sent|e-?mailed|notified|informed)\b|\bj['’]ai (?:aussi |également )?(?:ajout|cré|enregistr|assign|envoy|avis|inform)\p{L}*`)
	// claimedOf says it of what a plan holds.
	claimedOf = regexp.MustCompile(`(?i)\b(?:has|have) been (?:successfully )?(?:added|created|made|saved|assigned|recorded|set up|sent|e-?mailed|notified)\b|(?:,|\band) (?:saved|created|added|made) (?:a|an|the|you|your)\b|\b(?:a|ont) été (?:ajout|cré|enregistr|assign|envoy)\p{L}*`)
	// prepared is an answer offering a plan.
	prepared = regexp.MustCompile(`(?i)\bI(?: have|['’]ve) (?:prepared|drafted|written)\b|\bj['’]ai (?:préparé|rédigé)|\b(?:for|awaits?|needs?|waiting for) your (?:approval|review)\b|\bapprove (?:it|them) below\b|votre approbation`)
)

// checkClaims refuses an answer that says more was done than was.
func (r *askRun) checkClaims(text string) error {
	said := claimed.FindString(text)
	if said == "" && len(r.plan) > 0 {
		said = claimedOf.FindString(text)
	}
	switch {
	case said != "" && len(r.plan) > 0:
		return &ToolError{Message: fmt.Sprintf("You wrote %q, but nothing is done until they approve it. Say that you prepared it, for them to approve below.", said)}
	case said != "":
		return &ToolError{Message: fmt.Sprintf("You wrote %q, but nothing was done. To prepare a task, a note, a list or an email, call propose_plan first; for anything else, say that you cannot do that.", said)}
	}
	left := func(it PlanItem) bool { return it.Status == PlanLeftOut }
	if said := prepared.FindString(text); said != "" && len(r.plan) > 0 && !slices.ContainsFunc(r.plan, func(it PlanItem) bool { return !left(it) }) {
		return &ToolError{Message: fmt.Sprintf("You wrote %q, but there is nothing to approve: everyone was left out. Say that you cannot email them, and why.", said)}
	} else if said != "" && len(r.plan) == 0 {
		return &ToolError{Message: fmt.Sprintf("You wrote %q, but there is no plan. Call propose_plan first, then answer.", said)}
	}
	return nil
}

var (
	// cannot is an answer saying that something is not possible.
	cannot = regexp.MustCompile(`(?i)\b(?:can(?:no|['’])?t|unable|not able|not possible|impossible|do(?:es)? not do that|incapable)\b|\bn(?:e |['’]y )(?:\S+ )?(?:peux|peut|puis|pouvons)\b|pas possible`)
	// toDo is a question that begins by asking for what no tool here does.
	toDo = regexp.MustCompile(`(?i)^\s*(?:please |can you |could you |s['’]il (?:te|vous) pla[iî]t,? |peux-tu |pouvez-vous )?(?:e-?mail|send|text|notify|close|reopen|delete|remove|update|envoie|envoyez|envoyer|ferme|fermez|fermer|rouvre|rouvrez|supprime[rz]?|modifie[rz]?)\b`)
)

// checkUndone sends an answer back once when it leaves out that what was
// asked for is not done, and why.
func (r *askRun) checkUndone(text string) error {
	if r.undoneDoubt || cannot.MatchString(text) {
		return nil
	}
	if len(r.plan) > 0 {
		// All it asked for, or some of it?
		asked := asksFor(r.question)
		for _, k := range []struct{ kind, name string }{{PlanTask, " task"}, {PlanNote, " note"}, {PlanList, " list"}, {PlanEmail, "n email"}} {
			if asked[k.kind] && !slices.ContainsFunc(r.plan, func(it PlanItem) bool { return it.Kind == k.kind }) {
				r.undoneDoubt = true
				return &ToolError{Message: fmt.Sprintf("They also asked for a%s, and your plan has none. Call propose_plan again with everything, or say in your answer that you cannot prepare it, and why.", k.name)}
			}
		}
		return nil
	}
	switch {
	case len(r.may) > 0:
		r.undoneDoubt = true
		return &ToolError{Message: "They asked you to prepare something and you have not. Call propose_plan, or begin your answer by saying that you cannot, and why."}
	case toAgency(r.question):
		r.undoneDoubt = true
		return &ToolError{Message: "They asked you to write to an agency or an office. Begin your answer by saying that you cannot do that: the case agent, on the case's page, can. Then give what you found."}
	case toDo.MatchString(r.question) || toMake.MatchString(r.question) && ofCases.MatchString(r.question):
		r.undoneDoubt = true
		return &ToolError{Message: "They asked you to do something that you cannot do. Begin your answer by saying that you cannot do that yet, then give what you found."}
	}
	return nil
}

// planParams is an item to store.
func planParams(a AskArgs, position int, it PlanItem) (assistdb.AddAskPlanItemParams, error) {
	p := assistdb.AddAskPlanItemParams{
		ConversationID: a.ConversationID, MessageID: a.MessageID, Position: int32(position), Kind: it.Kind, Text: it.Text, //nolint:gosec // at most PlanItems
		About: it.About, DueOn: it.DueOn, PersonID: nullID(it.PersonID), AssigneeID: nullID(it.AssigneeID), Status: cmp.Or(it.Status, PlanProposed),
	}
	if it.Problem != "" {
		p.Problem = &it.Problem
	}
	if it.To != "" {
		p.Subject, p.ToAddress = &it.Subject, &it.To
	}
	if it.CaseID != nil {
		p.CaseID, p.CaseNumber = nullID(it.CaseID), pgtype.Int8{Int64: it.CaseNumber, Valid: true}
	}
	if it.Filter != nil {
		filter, err := json.Marshal(it.Filter)
		if err != nil {
			return p, err
		}
		p.Filter, p.Matches = filter, pgtype.Int8{Int64: it.Matches, Valid: true}
	}
	return p, nil
}

// planSoFar tells the model what it prepared with an earlier answer.
func (r *askRun) planSoFar(rows []assistdb.AskPlanItem) string {
	lines, words := make([]string, len(rows)), 0
	for i, it := range rows {
		line := fmt.Sprintf("%s %q", strings.ReplaceAll(it.Kind, "_", " "), clip(it.Text, askLabel))
		if it.PersonID.Valid {
			line += ", person " + r.record("person", it.PersonID.UUID, 0, it.About)
		}
		if it.CaseID.Valid {
			line += ", case " + r.record("case", it.CaseID.UUID, it.CaseNumber.Int64, it.About)
		}
		for _, t := range r.team {
			if it.AssigneeID.Valid && t.UserID == it.AssigneeID.UUID {
				line += ", assignee " + t.DisplayName
			}
		}
		if it.DueOn != nil {
			line += ", due_on " + it.DueOn.Format(time.DateOnly)
		}
		if it.Subject != nil {
			// The words, to change them; one like it is enough.
			if words++; words <= 2 {
				line = fmt.Sprintf("email, subject %q, text %q%s", *it.Subject, clip(it.Text, askEmailShown), strings.TrimPrefix(line, fmt.Sprintf("email %q", clip(it.Text, askLabel))))
			}
		}
		if it.Status == PlanLeftOut {
			line += " - left out: " + leftOutWhy[*it.Problem]
		} else if it.Status == PlanDone {
			line += " - approved and done"
		} else {
			line += " - not done"
		}
		lines[i] = line
	}
	return strings.Join(lines, "\n")
}
