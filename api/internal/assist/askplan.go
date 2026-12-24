package assist

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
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
	"github.com/Writ-HQ/writ/api/internal/tasks"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

// Ask Writ's plans (decision 0103): with an answer, the agent may prepare
// tasks, notes on cases and saved lists. It does none of it. The member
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
	PlanTask = "task"
	PlanNote = "case_note"
	PlanList = "list"
)

// The states of a plan's item.
const (
	PlanProposed = "proposed"
	PlanDone     = "done"
	PlanFailed   = "failed"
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
	// Text is a task's title, a note, or a list's name.
	Text       string
	PersonID   *uuid.UUID
	CaseID     *uuid.UUID
	CaseNumber int64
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
	AssigneeID *uuid.UUID
	DueOn      *time.Time
}

func planItem(r assistdb.AskPlanItem) (PlanItem, error) {
	out := PlanItem{ID: r.ID, Kind: r.Kind, Status: r.Status, Text: r.Text, PersonID: idOrNil(r.PersonID), CaseID: idOrNil(r.CaseID),
		CaseNumber: r.CaseNumber.Int64, About: r.About, AssigneeID: idOrNil(r.AssigneeID), DueOn: r.DueOn, Matches: r.Matches.Int64, MadeID: idOrNil(r.MadeID)}
	if r.Problem != nil {
		out.Problem = *r.Problem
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
		e.Text = strings.TrimSpace(e.Text)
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
		change := assistdb.ChangeAskPlanItemParams{ID: it.ID, Text: e.Text}
		if it.Kind == PlanTask {
			change.AssigneeID, change.DueOn = nullID(cmp.Or(e.AssigneeID, &user.ID)), e.DueOn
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
	return ""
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
	}
	if err := toolInput(input, &in); err != nil {
		return "", err
	}
	n := len(in.Tasks) + len(in.Notes) + len(in.Lists)
	if n == 0 {
		return "", &ToolError{Message: "The plan is empty: give tasks, notes or lists."}
	}
	if n > PlanItems {
		return "", &ToolError{Message: fmt.Sprintf("A plan holds at most %d items. Prepare the ones that matter most and say so.", PlanItems)}
	}
	plan := make([]PlanItem, 0, n)
	for i, t := range in.Tasks {
		it, err := r.planTask(t.Title, t.Person, t.Assignee, t.DueOn)
		if err != nil {
			return "", inItem("tasks", i, err)
		}
		plan = append(plan, it)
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
	r.plan = plan
	people := make([]int64, 0, len(in.Lists))
	for _, it := range plan {
		if it.Kind == PlanList {
			people = append(people, it.Matches)
		}
	}
	return r.result(map[string]any{
		"prepared": n, "tasks": len(in.Tasks), "notes": len(in.Notes), "lists": len(in.Lists), "people_in_each_list": people,
		"next": "Nothing is done yet. Call answer: say in a sentence what you prepared, and that they can check it and approve it below.",
	})
}

// inItem says which item a mistake is in.
func inItem(list string, i int, err error) error {
	var fix *ToolError
	if errors.As(err, &fix) {
		return &ToolError{Message: fmt.Sprintf("%s, item %d: %s", list, i+1, fix.Message)}
	}
	return err
}

func (r *askRun) planTask(title, person, assignee, dueOn string) (PlanItem, error) {
	it := PlanItem{Kind: PlanTask, AssigneeID: &r.user.ID}
	if strings.TrimSpace(person) != "" {
		p, err := r.resolve("person", person)
		if err != nil {
			return it, err
		}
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
		if it.DueOn.Before(r.today) || it.DueOn.After(r.today.AddDate(5, 0, 0)) {
			return it, &ToolError{Message: "due_on must be today or later. Today is " + r.today.Format(time.DateOnly) + "."}
		}
		r.sawNumbers(it.DueOn.Format(time.DateOnly))
	}
	it.Text, err = r.planText(strings.Join(strings.Fields(title), " "), "title", tasks.MaxTitleRunes)
	return it, err
}

func (r *askRun) planNote(ctx context.Context, ref, text string) (PlanItem, error) {
	it := PlanItem{Kind: PlanNote}
	c, err := r.caseOf(ctx, ref)
	if err != nil {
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
	for _, d := range aNumber.FindAllString(text, -1) {
		if !r.gave(d) {
			return "", &ToolError{Message: fmt.Sprintf("the number %s is in nothing you were given. Leave it out of %s.", d, field)}
		}
	}
	return text, nil
}

var (
	// claimed is an answer saying that work is done. Nothing is, until the
	// member approves it.
	claimed = regexp.MustCompile(`(?i)\b(?:I|we)(?: have|['’]ve)?(?: now| just)? (?:added|created|made|saved|assigned|recorded|set up)\b|\bj['’]ai (?:ajout|cré|enregistr|assign)\p{L}*`)
	// claimedOf says it of what a plan holds.
	claimedOf = regexp.MustCompile(`(?i)\b(?:has|have) been (?:successfully )?(?:added|created|made|saved|assigned|recorded|set up)\b|\b(?:a|ont) été (?:ajout|cré|enregistr|assign)\p{L}*`)
	// prepared is an answer offering a plan.
	prepared = regexp.MustCompile(`(?i)\bI(?: have|['’]ve) (?:prepared|drafted)\b|\bj['’]ai (?:préparé|rédigé)`)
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
		return &ToolError{Message: fmt.Sprintf("You wrote %q, but nothing was done. To prepare a task, a note or a list, call propose_plan first; for anything else, say that you cannot do that.", said)}
	}
	if said := prepared.FindString(text); said != "" && len(r.plan) == 0 {
		return &ToolError{Message: fmt.Sprintf("You wrote %q, but there is no plan. Call propose_plan first, then answer.", said)}
	}
	return nil
}

// planParams is an item to store.
func planParams(a AskArgs, position int, it PlanItem) (assistdb.AddAskPlanItemParams, error) {
	p := assistdb.AddAskPlanItemParams{
		ConversationID: a.ConversationID, MessageID: a.MessageID, Position: int32(position), Kind: it.Kind, Text: it.Text, //nolint:gosec // at most PlanItems
		About: it.About, DueOn: it.DueOn, PersonID: nullID(it.PersonID), AssigneeID: nullID(it.AssigneeID),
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
	lines := make([]string, len(rows))
	for i, it := range rows {
		line := strings.ReplaceAll(it.Kind, "_", " ") + ": " + clip(it.Text, askLabel)
		if it.About != "" {
			line += " (about " + it.About + ")"
		}
		for _, t := range r.team {
			if it.AssigneeID.Valid && t.UserID == it.AssigneeID.UUID {
				line += ", for " + t.DisplayName
			}
		}
		if it.DueOn != nil {
			line += ", due " + it.DueOn.Format(time.DateOnly)
		}
		if it.Status == PlanDone {
			line += " - approved and done"
		} else {
			line += " - not done"
		}
		lines[i] = line
	}
	return strings.Join(lines, "\n")
}
