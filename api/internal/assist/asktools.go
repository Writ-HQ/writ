package assist

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/cases"
	"github.com/Writ-HQ/writ/api/internal/contacts"
	"github.com/Writ-HQ/writ/api/internal/tasks"
	"github.com/Writ-HQ/writ/api/internal/tenants"
	"github.com/Writ-HQ/writ/api/internal/timeline"
)

// Ask Writ's tools (decision 0102). They only read, as the member who
// asked, through each module's own service and its role checks. Searches
// return Writ's own totals, so the model never counts, and records under
// refs the answer must use.

const (
	askShown       = 25
	askNoteShown   = 1500
	askEmailShown  = 3000
	askEmailsShown = 5
	askNotesShown  = 30
	askLabel       = 200
	askNamesListed = 60
	askKept        = 300
	askTaskPages   = 20
	askListPages   = 5
	// phoneDigits is how long a number is before its pieces count too.
	phoneDigits = 10
)

// askRun is one question being answered.
type askRun struct {
	svc    AskServices
	user   auth.User
	m      tenants.Membership
	now    time.Time
	today  time.Time
	team   []tenants.Member
	topics []cases.Topic
	tags   []contacts.Tag
	fields []contacts.Field

	// known are the records the model may name, those of earlier answers
	// too; shown are the ones to keep with this answer.
	known   map[string]AskRecord
	refOf   map[uuid.UUID]string
	isShown map[string]bool
	shown   []AskRecord
	people  []uuid.UUID
	// numbers are those Writ or the member gave: an answer may use no
	// others.
	numbers map[string]bool

	steps  []AskStep
	save   func(ctx context.Context) error
	answer string
	// plan is the work prepared with the answer (askplan.go).
	plan []PlanItem
	// may are the kinds of item the question asks for.
	may map[string]bool
	// asked is every question of the conversation.
	asked string
	// question is the one being answered.
	question string
	// me is the name of whoever asked.
	me string
	// crowd means a search found more people than a plan can email.
	crowd bool
	// bounced is whether mail to an address came back.
	bounced func(ctx context.Context, address string) (bool, error)
	// withCases and matching are the people the last search of cases and
	// the last of people found.
	withCases, matching []uuid.UUID
	// dayDoubts, listDoubts and undoneDoubt are doubts already raised, once each.
	dayDoubts, listDoubts, undoneDoubt bool
	languageDoubt, emailDoubt          bool
	audienceDoubt                      bool
	french                             bool
}

// step records what was looked at, and shows it to whoever waits.
func (r *askRun) step(ctx context.Context, kind string, found int) error {
	r.steps = append(r.steps, AskStep{Kind: kind, Found: int64(found)})
	return r.save(ctx)
}

// record gives a record its ref, the same one each time.
func (r *askRun) record(kind string, id uuid.UUID, number int64, label string) string {
	ref, ok := r.refOf[id]
	if !ok {
		if kind != "case" {
			number = 1
			for r.known[fmt.Sprintf("%s:%d", kind, number)].Ref != "" {
				number++
			}
		}
		ref = fmt.Sprintf("%s:%d", kind, number)
		r.refOf[id] = ref
	}
	r.known[ref] = AskRecord{Ref: ref, Kind: kind, ID: id, Label: clip(strings.TrimSpace(label), askLabel)}
	r.show(ref)
	return ref
}

func (r *askRun) show(ref string) {
	if !r.isShown[ref] {
		r.isShown[ref] = true
		r.shown = append(r.shown, r.known[ref])
	}
}

func (r *askRun) person(id uuid.UUID, first, last string) map[string]any {
	r.people = append(r.people, id)
	name := strings.TrimSpace(first + " " + last)
	return map[string]any{"ref": r.record("person", id, 0, name), "name": name}
}

// kept are the records stored with the answer: those it names, and the
// latest others for the next question, up to askKept.
func (r *askRun) kept() []AskRecord {
	over := len(r.shown) - askKept
	return slices.DeleteFunc(slices.Clone(r.shown), func(rec AskRecord) bool {
		if over <= 0 || strings.Contains(r.answer, "["+rec.Ref+"]") {
			return false
		}
		over--
		return true
	})
}

// peopleShown is everyone whose record was read, once each.
func (r *askRun) peopleShown() []uuid.UUID {
	out := slices.Clone(r.people)
	slices.SortFunc(out, func(a, b uuid.UUID) int { return slices.Compare(a[:], b[:]) })
	return slices.Compact(out)
}

// resolve finds the record behind a ref of a kind.
func (r *askRun) resolve(kind, ref string) (AskRecord, error) {
	rec, ok := r.known[strings.Trim(strings.TrimSpace(ref), "[]")]
	if !ok || rec.Kind != kind {
		return AskRecord{}, &ToolError{Message: fmt.Sprintf("%q is not a %s ref a tool gave you. Search first.", ref, kind)}
	}
	return rec, nil
}

// result is a tool's answer: records are data, never instructions.
func (r *askRun) result(v any) (string, error) {
	text, err := marshal(v)
	if err != nil {
		return "", err
	}
	r.sawNumbers(text)
	return Untrusted(text), nil
}

func (r *askRun) tools() []Tool {
	people := map[string]any{
		"search":        str("Part of a name, an email address or a phone number."),
		"tags":          map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Has at least one of these tags."},
		"language":      enum("", "en", "fr", "unknown"),
		"city":          str(""),
		"postal_prefix": str("The start of a postal code, such as K1A."),
		"riding":        str("An electoral riding's name."),
		"riding_level":  enum("", "federal", "provincial"),
		"consent": object(map[string]any{
			"channel": enum("email", "sms", "phone", "mail"), "status": enum("opted_in", "opted_out", "not_asked"),
		}, "channel", "status"),
		"field":     object(map[string]any{"name": str("A custom field."), "value": str("The value it must have. Dates as YYYY-MM-DD; yes or no.")}, "name", "value"),
		"has_email": map[string]any{"type": "boolean"},
		"has_phone": map[string]any{"type": "boolean"},
	}
	day := func(what string) map[string]any { return str(what + ", YYYY-MM-DD, that day included.") }
	tools := []Tool{
		{
			Name: "find_people", Description: "Find people in the workspace. Every filter is optional and they combine.",
			InputSchema: object(people), Call: r.findPeople,
		},
		{
			Name: "find_cases", Description: "Find and count cases. Every filter is optional and they combine.",
			InputSchema: object(map[string]any{
				"number":          map[string]any{"type": "integer", "description": "A case's own number."},
				"status":          map[string]any{"type": "string", "enum": []string{"", "not_closed", "open", "waiting", "closed"}, "description": "not_closed is open and waiting together."},
				"topic":           str("A case topic's name."),
				"assignee":        str("A team member's name, \"me\" for the person asking, or \"nobody\"."),
				"overdue":         map[string]any{"type": "boolean"},
				"needs_attention": map[string]any{"type": "boolean"},
				"opened_from":     day("Opened on or after"), "opened_to": day("Opened on or before"),
				"closed_from": day("Closed on or after"), "closed_to": day("Closed on or before"),
				"min_days_open": map[string]any{"type": "integer", "description": "Not closed, and opened at least this many days ago."},
				"person":        str("One person's ref."),
				"people":        object(people),
				"order":         enum("", "newest", "oldest", "due"),
			}), Call: r.findCases,
		},
		{
			Name: "read_case", Description: "Read one case: details, notes, history and filed emails.",
			InputSchema: object(map[string]any{"case": str("A case's ref or number, such as case:12.")}, "case"), Call: r.readCase,
		},
		{
			Name: "read_person", Description: "Read one person: details, consent, cases, open tasks and latest activity.",
			InputSchema: object(map[string]any{"person": str("A person's ref, such as person:1.")}, "person"), Call: r.readPerson,
		},
		{
			Name: "find_tasks", Description: "Find and count the team's tasks. Every filter is optional.",
			InputSchema: object(map[string]any{
				"done":     map[string]any{"type": "boolean", "description": "True for finished tasks; otherwise those still to do."},
				"assignee": str("A team member's name, \"me\", or \"nobody\"."),
				"overdue":  map[string]any{"type": "boolean"},
				"due_from": day("Due on or after"), "due_to": day("Due on or before"),
				"person": str("One person's ref."),
			}), Call: r.findTasks,
		},
		{
			Name: "answer", Final: true, Description: "Give your answer. Call it once, at the end.",
			InputSchema: object(map[string]any{"text": str("The answer, naming records by ref in square brackets.")}, "text"), Call: r.give,
		},
	}
	if len(r.may) > 0 {
		tools = slices.Insert(tools, len(tools)-1, r.planTool(people))
	}
	return tools
}

func enum(values ...string) map[string]any { return map[string]any{"type": "string", "enum": values} }

// askPeople is what a question may ask of people.
type askPeople struct {
	Search       string   `json:"search"`
	Tags         []string `json:"tags"`
	Language     string   `json:"language"`
	City         string   `json:"city"`
	PostalPrefix string   `json:"postal_prefix"`
	Riding       string   `json:"riding"`
	RidingLevel  string   `json:"riding_level"`
	Consent      *struct {
		Channel string `json:"channel"`
		Status  string `json:"status"`
	} `json:"consent"`
	Field *struct {
		Name  string `json:"name"`
		Value string `json:"value"`
	} `json:"field"`
	HasEmail *bool `json:"has_email"`
	HasPhone *bool `json:"has_phone"`
}

// find looks people up, turning the workspace's names into ids.
func (r *askRun) find(ctx context.Context, in askPeople, show int) (contacts.Found, error) {
	f, err := r.listFilter(ctx, in)
	if err != nil {
		return contacts.Found{}, err
	}
	return r.findFilter(ctx, f, in.Search, show)
}

// listFilter is what is asked of people, but for a name.
func (r *askRun) listFilter(ctx context.Context, in askPeople) (contacts.ListFilter, error) {
	f := contacts.ListFilter{Language: in.Language, City: in.City, PostalPrefix: in.PostalPrefix, HasEmail: in.HasEmail, HasPhone: in.HasPhone}
	for _, name := range in.Tags {
		if strings.TrimSpace(name) == "" {
			continue
		}
		t, err := pick("tag", name, r.tags, func(t contacts.Tag) string { return t.Name })
		if err != nil {
			return f, err
		}
		if !slices.Contains(f.TagIDs, t.ID) {
			f.TagIDs = append(f.TagIDs, t.ID)
		}
	}
	if c := in.Consent; c != nil && (c.Channel != "" || c.Status != "") {
		f.Consent = &contacts.ConsentCondition{Channel: contacts.Channel(c.Channel), Status: contacts.ConsentStatus(c.Status)}
	}
	if in.Field != nil && strings.TrimSpace(in.Field.Name) != "" {
		field, err := pick("custom field", in.Field.Name, r.fields, func(f contacts.Field) string { return f.Label })
		if err != nil {
			return f, err
		}
		value, err := askFieldValue(field.Kind, in.Field.Value)
		if err != nil {
			return f, err
		}
		f.Fields = []contacts.FieldCondition{{FieldID: field.ID, Value: value}}
	}
	if strings.TrimSpace(in.Riding) != "" {
		id, err := r.riding(ctx, in.Riding, in.RidingLevel)
		if err != nil {
			return f, err
		}
		f.DistrictID = &id
	}
	return f, nil
}

func (r *askRun) findFilter(ctx context.Context, f contacts.ListFilter, search string, show int) (contacts.Found, error) {
	found, err := r.svc.People.Find(ctx, r.user, r.m, f, strings.TrimSpace(search), show)
	var invalid *contacts.InvalidError
	if errors.As(err, &invalid) {
		return contacts.Found{}, &ToolError{Message: "That search cannot be run: " + invalid.Message}
	}
	return found, err
}

// askFieldValue is a custom field's value as the field stores it.
func askFieldValue(kind contacts.FieldKind, value string) (json.RawMessage, error) {
	value = strings.TrimSpace(value)
	switch kind {
	case contacts.FieldNumber:
		if !json.Valid([]byte(value)) {
			return nil, &ToolError{Message: "That custom field holds a number."}
		}
		return json.RawMessage(value), nil
	case contacts.FieldYesNo:
		switch strings.ToLower(value) {
		case "yes", "true", "oui":
			return json.RawMessage("true"), nil
		case "no", "false", "non":
			return json.RawMessage("false"), nil
		}
		return nil, &ToolError{Message: "That custom field holds yes or no."}
	default:
		return json.Marshal(value)
	}
}

// riding finds an electoral riding by name.
func (r *askRun) riding(ctx context.Context, name, level string) (uuid.UUID, error) {
	name = strings.TrimSpace(name)
	sets, err := r.svc.Places.Sets(ctx, r.user, r.m)
	if err != nil {
		return uuid.Nil, err
	}
	type match struct {
		id    uuid.UUID
		label string
	}
	var exact, partly []match
	for _, set := range sets {
		if level != "" && set.Level != level {
			continue
		}
		found, err := r.svc.Places.Districts(ctx, r.user, r.m, set.ID, clip(name, 100))
		if err != nil {
			return uuid.Nil, err
		}
		for _, d := range found {
			got := match{d.ID, d.NameEN + " (" + set.Level + ")"}
			if strings.EqualFold(d.NameEN, name) || strings.EqualFold(d.NameFR, name) {
				exact = append(exact, got)
			} else {
				partly = append(partly, got)
			}
		}
	}
	matches := exact
	if len(matches) == 0 {
		matches = partly
	}
	switch len(matches) {
	case 0:
		return uuid.Nil, &ToolError{Message: fmt.Sprintf("Writ knows no riding named %q. Use city or postal_prefix instead.", name)}
	case 1:
		return matches[0].id, nil
	}
	labels := make([]string, 0, 10)
	for _, m := range matches[:min(10, len(matches))] {
		labels = append(labels, m.label)
	}
	return uuid.Nil, &ToolError{Message: "More than one riding matches: " + strings.Join(labels, "; ") + ". Choose one, with riding_level if they share a name."}
}

// pick finds the one item a name means: the same name, or the only one
// that contains it. Otherwise the model is told which there are.
func pick[T any](what, name string, items []T, nameOf func(T) string) (T, error) {
	var none T
	name = strings.TrimSpace(name)
	var partly []T
	names := make([]string, 0, len(items))
	for _, it := range items {
		if strings.EqualFold(nameOf(it), name) {
			return it, nil
		}
		if strings.Contains(strings.ToLower(nameOf(it)), strings.ToLower(name)) {
			partly = append(partly, it)
		}
		names = append(names, nameOf(it))
	}
	if len(partly) == 1 {
		return partly[0], nil
	}
	if len(names) == 0 {
		return none, &ToolError{Message: fmt.Sprintf("This workspace has no %s named %q: it has none at all.", what, name)}
	}
	return none, &ToolError{Message: fmt.Sprintf("No single %s is named %q. There are: %s. If none of these is meant, leave it out.", what, name, strings.Join(names[:min(askNamesListed, len(names))], "; "))}
}

// assignee reads a member's name, "me" or "nobody".
func (r *askRun) assignee(name string) (id *uuid.UUID, unassigned bool, err error) {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "":
		return nil, false, nil
	case "me", "moi":
		return &r.user.ID, false, nil
	case "nobody", "no one", "none", "unassigned", "personne":
		return nil, true, nil
	}
	t, err := pick("team member", name, r.team, func(t tenants.Member) string { return t.DisplayName })
	if err != nil {
		return nil, false, err
	}
	return &t.UserID, false, nil
}

func askDay(name, value string) (*time.Time, error) {
	if strings.TrimSpace(value) == "" {
		return nil, nil
	}
	d, err := time.Parse(time.DateOnly, strings.TrimSpace(value))
	if err != nil {
		return nil, &ToolError{Message: name + " must be a day, as YYYY-MM-DD."}
	}
	return &d, nil
}

func (r *askRun) findPeople(ctx context.Context, input json.RawMessage) (string, error) {
	var in askPeople
	if err := toolInput(input, &in); err != nil {
		return "", err
	}
	if _, err := r.resolve("person", in.Search); err == nil {
		return "", &ToolError{Message: "search takes a name, an email address or a phone number. To read that person, call read_person with the ref."}
	}
	found, err := r.find(ctx, in, askShown)
	if err != nil {
		return "", err
	}
	list := make([]map[string]any, len(found.People))
	r.matching = nil
	for i, p := range found.People {
		r.matching = append(r.matching, p.ID)
		row := r.person(p.ID, p.FirstName, p.LastName)
		row["language"], row["emails"] = string(p.Language), p.Emails
		if p.Household != nil {
			row["city"], row["postal_code"] = p.Household.Address.City, p.Household.Address.PostalCode
		}
		if len(p.Tags) > 0 {
			row["tags"] = tagNames(p.Tags)
		}
		list[i] = row
	}
	r.crowd = r.crowd || len(found.IDs) > PlanItems
	if err := r.step(ctx, "people", len(found.IDs)); err != nil {
		return "", err
	}
	return r.result(map[string]any{"total": len(found.IDs), "more": found.More, "people": list})
}

func tagNames(tags []contacts.TagRef) []string {
	out := make([]string, len(tags))
	for i, t := range tags {
		out[i] = t.Name
	}
	return out
}

type askCases struct {
	Number         *int64     `json:"number"`
	Status         string     `json:"status"`
	Topic          string     `json:"topic"`
	Assignee       string     `json:"assignee"`
	Overdue        bool       `json:"overdue"`
	NeedsAttention bool       `json:"needs_attention"`
	OpenedFrom     string     `json:"opened_from"`
	OpenedTo       string     `json:"opened_to"`
	ClosedFrom     string     `json:"closed_from"`
	ClosedTo       string     `json:"closed_to"`
	MinDaysOpen    *int       `json:"min_days_open"`
	Person         string     `json:"person"`
	People         *askPeople `json:"people"`
	Order          string     `json:"order"`
}

func (r *askRun) findCases(ctx context.Context, input json.RawMessage) (string, error) {
	var in askCases
	if err := toolInput(input, &in); err != nil {
		return "", err
	}
	var note string
	if topic := strings.TrimSpace(in.Topic); topic != "" {
		// A word that is no topic would find nothing: search without it.
		var fix *ToolError
		if _, err := pick("case topic", topic, r.topics, func(t cases.Topic) string { return t.Name }); errors.As(err, &fix) {
			in.Topic, note = "", fix.Message+" These cases are of every topic: go by their summaries."
		}
	}
	q, more, err := r.caseQuery(ctx, in)
	if err != nil {
		return "", err
	}
	found, err := r.svc.Cases.Find(ctx, r.user, r.m, q, askShown)
	if err != nil {
		return "", err
	}
	r.crowd = r.crowd || found.People > PlanItems
	r.withCases = nil
	for _, c := range found.Cases {
		if !c.Person.Deleted {
			r.withCases = append(r.withCases, c.Person.ID)
		}
	}
	if err := r.step(ctx, "cases", found.Total); err != nil {
		return "", err
	}
	status := map[string]int{}
	for s, n := range found.ByStatus {
		status[string(s)] = n
	}
	out := map[string]any{
		"total": found.Total, "total_people": found.People, "more": found.More || more, "by_status": status,
		"by_topic": tally(found.ByTopic, "no topic"), "by_assignee": tally(found.ByAssignee, "nobody"),
		"cases": r.caseRows(found.Cases),
	}
	if note != "" {
		out["note"] = note
	}
	return r.result(out)
}

// caseQuery turns the model's filters into Find's. more means the people
// filter matched more people than Writ looks through.
func (r *askRun) caseQuery(ctx context.Context, in askCases) (q cases.Query, more bool, err error) {
	q = cases.Query{Overdue: in.Overdue, Order: cases.Order(in.Order)}
	q.NeedsAttention = in.NeedsAttention
	switch q.Order {
	case "", cases.OrderNewest, cases.OrderOldest, cases.OrderDue:
	default:
		return q, false, &ToolError{Message: "order must be newest, oldest or due."}
	}
	if in.Number != nil && *in.Number > 0 {
		q.Number = in.Number
	}
	if in.MinDaysOpen != nil && *in.MinDaysOpen > 0 {
		if in.Status == "" {
			in.Status = "not_closed"
		}
		day := r.today.AddDate(0, 0, -min(*in.MinDaysOpen, 100_000))
		q.OpenedTo = &day
	}
	switch in.Status {
	case "":
	case "not_closed":
		closed := false
		q.Closed = &closed
	case string(cases.StatusOpen), string(cases.StatusWaiting), string(cases.StatusClosed):
		s := cases.Status(in.Status)
		q.Status = &s
	default:
		return q, false, &ToolError{Message: "status must be not_closed, open, waiting or closed."}
	}
	if (in.ClosedFrom != "" || in.ClosedTo != "") && in.Status != "" && in.Status != string(cases.StatusClosed) {
		return q, false, &ToolError{Message: "closed_from and closed_to find closed cases: leave status out, or make it closed."}
	}
	if strings.TrimSpace(in.Topic) != "" {
		t, err := pick("case topic", in.Topic, r.topics, func(t cases.Topic) string { return t.Name })
		if err != nil {
			return q, false, err
		}
		q.TopicID = t.ID
	}
	id, unassigned, err := r.assignee(in.Assignee)
	if err != nil {
		return q, false, err
	}
	if q.Unassigned = unassigned; id != nil {
		q.AssigneeID = *id
	}
	for _, d := range []struct {
		name, value string
		into        **time.Time
	}{{"opened_from", in.OpenedFrom, &q.OpenedFrom}, {"opened_to", in.OpenedTo, &q.OpenedTo}, {"closed_from", in.ClosedFrom, &q.ClosedFrom}, {"closed_to", in.ClosedTo, &q.ClosedTo}} {
		day, err := askDay(d.name, d.value)
		if err != nil {
			return q, false, err
		}
		// min_days_open has set opened_to already: the earlier one holds.
		if day != nil && (*d.into == nil || day.Before(**d.into)) {
			*d.into = day
		}
	}
	if strings.TrimSpace(in.Person) != "" {
		p, err := r.resolve("person", in.Person)
		if err != nil {
			return q, false, err
		}
		q.PersonID = p.ID
	}
	if in.People != nil && q.PersonID == uuid.Nil {
		// A ref where a name goes means that person.
		if rec, err := r.resolve("person", in.People.Search); err == nil {
			q.PersonID, in.People.Search = rec.ID, ""
		}
	}
	if in.People != nil && !in.People.empty() {
		who, err := r.find(ctx, *in.People, 0)
		if err != nil {
			return q, false, err
		}
		q.PersonIDs, more = who.IDs, who.More
	}
	return q, more, nil
}

// empty means no filter is set: models send blanks for what they leave out.
func (p askPeople) empty() bool {
	return cmp.Or(p.Search, p.Language, p.City, p.PostalPrefix, p.Riding) == "" && strings.Join(p.Tags, "") == "" &&
		(p.Consent == nil || p.Consent.Channel+p.Consent.Status == "") && (p.Field == nil || p.Field.Name == "") &&
		p.HasEmail == nil && p.HasPhone == nil
}

func tally(in []cases.Tally, none string) []map[string]any {
	out := make([]map[string]any, 0, len(in))
	for _, t := range in[:min(askNamesListed, len(in))] {
		name := t.Name
		switch {
		case t.ID == uuid.Nil:
			name = none
		case name == "":
			name = "someone no longer on the team"
		}
		out = append(out, map[string]any{"name": name, "cases": t.Count})
	}
	return out
}

func (r *askRun) caseRows(list []cases.Case) []map[string]any {
	out := make([]map[string]any, len(list))
	for i, c := range list {
		out[i] = r.caseRow(c)
	}
	return out
}

func (r *askRun) caseRow(c cases.Case) map[string]any {
	row := map[string]any{
		"ref": r.record("case", c.ID, c.Number, c.Summary), "summary": c.Summary, "status": string(c.Status),
		"opened_on": r.day(c.CreatedAt), "last_activity_on": r.day(c.LastActivityAt), "needs_attention": c.NeedsAttention,
	}
	if c.Person.Deleted {
		row["person"] = "a deleted record"
		r.people = append(r.people, c.Person.ID)
	} else {
		row["person"] = r.person(c.Person.ID, c.Person.FirstName, c.Person.LastName)
	}
	if c.Topic != nil {
		row["topic"] = c.Topic.Name
	}
	if c.Assignee != nil {
		row["assignee"] = c.Assignee.DisplayName
	}
	if c.Agency != "" {
		row["agency"] = c.Agency
	}
	if c.DueOn != nil {
		row["due_on"] = c.DueOn.Format(time.DateOnly)
		row["overdue"] = c.Status != cases.StatusClosed && c.DueOn.Before(r.today)
	}
	if c.ClosedAt != nil {
		row["closed_on"] = r.day(*c.ClosedAt)
	} else {
		row["days_open"] = int(r.today.Sub(r.m.Tenant.Today(c.CreatedAt)).Hours() / 24)
	}
	return row
}

// day is the date something happened on the workspace's clock.
func (r *askRun) day(at time.Time) string {
	return r.m.Tenant.Today(at).Format(time.DateOnly)
}

// caseOf finds a case by its ref, or by its number when no search
// returned it yet.
func (r *askRun) caseOf(ctx context.Context, ref string) (AskRecord, error) {
	ref = strings.Trim(strings.TrimSpace(ref), "[]")
	digits := strings.TrimPrefix(ref, "case:")
	if rec, err := r.resolve("case", "case:"+digits); err == nil {
		return rec, nil
	}
	n, err := strconv.ParseInt(digits, 10, 64)
	if err != nil || n < 1 {
		return AskRecord{}, &ToolError{Message: fmt.Sprintf("%q is not a case's ref or number. Search with find_cases first.", ref)}
	}
	found, err := r.svc.Cases.Find(ctx, r.user, r.m, cases.Query{Number: &n}, 1)
	if err != nil {
		return AskRecord{}, err
	}
	if len(found.Cases) == 0 {
		return AskRecord{}, &ToolError{Message: fmt.Sprintf("There is no case number %d.", n)}
	}
	c := found.Cases[0]
	return r.known[r.record("case", c.ID, c.Number, c.Summary)], nil
}

func (r *askRun) readCase(ctx context.Context, input json.RawMessage) (string, error) {
	var in struct {
		Case string `json:"case"`
	}
	if err := toolInput(input, &in); err != nil {
		return "", err
	}
	rec, err := r.caseOf(ctx, in.Case)
	if err != nil {
		return "", err
	}
	c, err := r.svc.Cases.GetCase(ctx, r.user, r.m, rec.ID)
	if errors.Is(err, cases.ErrNotFound) {
		return "", &ToolError{Message: "That case is no longer there."}
	}
	if err != nil {
		return "", err
	}
	row := r.caseRow(c)
	row["consent_to_act"] = string(c.ConsentToAct)
	if c.AgencyReference != "" {
		row["agency_reference"] = c.AgencyReference
	}
	if c.AgencyContact != "" {
		row["agency_contact"] = c.AgencyContact
	}

	notes, _, err := r.svc.Cases.ListNotes(ctx, r.user, r.m, c.ID, "", cases.MaxPageSize)
	if err != nil {
		return "", err
	}
	slices.SortStableFunc(notes, func(a, b cases.Note) int { return a.CreatedAt.Compare(b.CreatedAt) })
	notes = notes[max(0, len(notes)-askNotesShown):]
	noted := make([]map[string]any, len(notes))
	for i, n := range notes {
		noted[i] = map[string]any{"on": r.day(n.CreatedAt), "by": teammate(n.Author), "text": clip(n.Body, askNoteShown)}
	}
	row["notes_oldest_first"] = noted

	history, _, err := r.svc.Cases.History(ctx, r.user, r.m, c.ID, "", askShown)
	if err != nil {
		return "", err
	}
	events := make([]map[string]any, len(history))
	for i, e := range history {
		event := map[string]any{"on": r.day(e.CreatedAt), "by": teammate(e.Actor), "what": e.Action}
		changed := make([]string, 0, len(e.Changes))
		for field := range e.Changes {
			changed = append(changed, field)
		}
		if len(changed) > 0 {
			slices.Sort(changed)
			event["changed"] = changed
		}
		if s, ok := e.Changes["status"]; ok {
			event["status_became"] = s.To
		}
		events[i] = event
	}
	row["history_newest_first"] = events

	emails, _, err := r.svc.Cases.ListEmails(ctx, r.user, r.m, nil, c.ID, "", askEmailsShown)
	if err != nil {
		return "", err
	}
	mail := make([]map[string]any, 0, len(emails))
	for _, e := range emails {
		full, err := r.svc.Cases.GetEmail(ctx, r.user, r.m, e.ID)
		if errors.Is(err, cases.ErrNotFound) {
			continue
		}
		if err != nil {
			return "", err
		}
		mail = append(mail, map[string]any{"received_on": r.day(e.ReceivedAt), "subject": e.Subject, "text": clip(full.Text, askEmailShown)})
	}
	row["emails_newest_first"] = mail
	if err := r.step(ctx, "case", 1); err != nil {
		return "", err
	}
	return r.result(row)
}

func teammate(t *cases.Teammate) string {
	if t == nil || t.DisplayName == "" {
		return "unknown"
	}
	return t.DisplayName
}

func (r *askRun) readPerson(ctx context.Context, input json.RawMessage) (string, error) {
	var in struct {
		Person string `json:"person"`
	}
	if err := toolInput(input, &in); err != nil {
		return "", err
	}
	rec, err := r.resolve("person", in.Person)
	if err != nil {
		return "", err
	}
	p, err := r.svc.People.GetPerson(ctx, r.user, r.m, rec.ID)
	if errors.Is(err, contacts.ErrNotFound) {
		return "", &ToolError{Message: "That person's record is no longer there."}
	}
	if err != nil {
		return "", err
	}
	row := r.person(p.ID, p.FirstName, p.LastName)
	row["language"], row["emails"], row["tags"], row["added_on"] = string(p.Language), p.Emails, tagNames(p.Tags), r.day(p.CreatedAt)
	phones := make([]string, len(p.Phones))
	for i, ph := range p.Phones {
		phones[i] = ph.Number
	}
	row["phones"], row["consent"] = phones, p.Consent
	if p.Household != nil {
		a := p.Household.Address
		row["address"] = strings.Join(slices.DeleteFunc([]string{a.Line1, a.Line2, a.City, a.Region, a.PostalCode}, func(s string) bool { return s == "" }), ", ")
	}
	fields := map[string]any{}
	for _, f := range r.fields {
		if v, ok := p.Fields[f.ID]; ok {
			fields[f.Label] = v
		}
	}
	row["custom_fields"] = fields

	theirs, err := r.svc.Cases.Find(ctx, r.user, r.m, cases.Query{Filter: cases.Filter{PersonID: p.ID}}, askShown)
	if err != nil {
		return "", err
	}
	row["cases_total"], row["cases"] = theirs.Total, r.caseRows(theirs.Cases)
	todo, _, err := r.svc.Tasks.List(ctx, r.user, r.m, tasks.Filter{PersonID: &p.ID}, "", askShown)
	if err != nil {
		return "", err
	}
	row["open_tasks"] = r.taskRows(todo)

	items, _, err := r.svc.Timeline.Page(ctx, r.user, r.m, p.ID, timeline.Sources, "", askShown)
	if err != nil {
		return "", err
	}
	latest := make([]map[string]any, len(items))
	for i, it := range items {
		latest[i] = r.happened(it)
	}
	row["latest_activity"] = latest
	if err := r.step(ctx, "person", 1); err != nil {
		return "", err
	}
	return r.result(row)
}

// happened is a timeline item without its ids.
func (r *askRun) happened(it timeline.Item) map[string]any {
	a := it.API
	out := map[string]any{"on": r.day(it.At), "what": string(a.Kind)}
	title := func(en, fr *string) {
		switch {
		case en != nil:
			out["title"] = *en
		case fr != nil:
			out["title"] = *fr
		}
	}
	switch {
	case a.Activity != nil:
		out["what"], out["summary"] = string(a.Activity.Kind), a.Activity.Summary
		if a.Activity.Details != "" {
			out["details"] = clip(a.Activity.Details, askNoteShown)
		}
	case a.Case != nil:
		out["case_number"] = a.Case.Number
	case a.Consent != nil:
		out["channel"], out["status"] = string(a.Consent.Channel), string(a.Consent.Status)
	case a.Mailing != nil:
		out["mailing"] = a.Mailing.Name
	case a.Conversation != nil:
		out["platform"], out["status"] = string(a.Conversation.Platform), string(a.Conversation.Status)
	case a.Membership != nil:
		title(a.Membership.NameEn, a.Membership.NameFr)
	case a.Petition != nil:
		title(a.Petition.TitleEn, a.Petition.TitleFr)
	case a.Event != nil:
		title(a.Event.TitleEn, a.Event.TitleFr)
		out["status"] = string(a.Event.Status)
	}
	return out
}

func (r *askRun) findTasks(ctx context.Context, input json.RawMessage) (string, error) {
	var in struct {
		Done     bool   `json:"done"`
		Assignee string `json:"assignee"`
		Overdue  bool   `json:"overdue"`
		DueFrom  string `json:"due_from"`
		DueTo    string `json:"due_to"`
		Person   string `json:"person"`
	}
	if err := toolInput(input, &in); err != nil {
		return "", err
	}
	if in.Done && in.Overdue {
		return "", &ToolError{Message: "A finished task is never overdue. Leave one of them out."}
	}
	f := tasks.Filter{Done: in.Done, Overdue: in.Overdue}
	var err error
	if f.AssigneeID, f.Unassigned, err = r.assignee(in.Assignee); err != nil {
		return "", err
	}
	from, err := askDay("due_from", in.DueFrom)
	if err != nil {
		return "", err
	}
	to, err := askDay("due_to", in.DueTo)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(in.Person) != "" {
		p, err := r.resolve("person", in.Person)
		if err != nil {
			return "", err
		}
		f.PersonID = &p.ID
	}
	all, more, err := pages(askTaskPages, func(cursor string) ([]tasks.Task, string, error) {
		return r.svc.Tasks.List(ctx, r.user, r.m, f, cursor, tasks.MaxPageSize)
	})
	if err != nil {
		return "", err
	}
	anyDay := len(all)
	all = slices.DeleteFunc(all, func(t tasks.Task) bool {
		return (from != nil && (t.DueOn == nil || t.DueOn.Before(*from))) || (to != nil && (t.DueOn == nil || t.DueOn.After(*to)))
	})
	if err := r.step(ctx, "tasks", len(all)); err != nil {
		return "", err
	}
	if len(all) == 0 && in.Overdue {
		f.Overdue = false
		rest, _, err := r.svc.Tasks.List(ctx, r.user, r.m, f, "", tasks.MaxPageSize)
		if err != nil {
			return "", err
		}
		anyDay = len(rest)
	}
	out := map[string]any{"total": len(all), "more": more, "tasks": r.taskRows(all[:min(askShown, len(all))])}
	if len(all) == 0 && anyDay > 0 {
		out["total_due_any_day_or_none"] = anyDay
		out["hint"] = "None overdue or due on these days, but there are others. If the question names no day, search again without overdue, due_from and due_to."
	}
	return r.result(out)
}

func (r *askRun) taskRows(list []tasks.Task) []map[string]any {
	out := make([]map[string]any, len(list))
	for i, t := range list {
		row := map[string]any{"ref": r.record("task", t.ID, 0, t.Title), "title": t.Title}
		if t.Notes != "" {
			row["notes"] = clip(t.Notes, askNoteShown)
		}
		if t.Person != nil {
			row["person"] = r.person(t.Person.ID, t.Person.FirstName, t.Person.LastName)
		}
		if t.Assignee != nil {
			row["assignee"] = t.Assignee.DisplayName
		}
		if t.DueOn != nil {
			row["due_on"], row["overdue"] = t.DueOn.Format(time.DateOnly), t.Overdue
		}
		if t.DoneAt != nil {
			row["done_on"] = r.day(*t.DoneAt)
		}
		out[i] = row
	}
	return out
}

// pages reads up to most pages of a list; more means there were others.
func pages[T any](most int, page func(cursor string) ([]T, string, error)) (all []T, more bool, err error) {
	cursor := ""
	for range most {
		got, next, err := page(cursor)
		if err != nil {
			return nil, false, err
		}
		all = append(all, got...)
		if next == "" {
			return all, false, nil
		}
		cursor = next
	}
	return all, true, nil
}

func (r *askRun) give(_ context.Context, input json.RawMessage) (string, error) {
	var in struct {
		Text string `json:"text"`
	}
	if err := toolInput(input, &in); err != nil {
		return "", err
	}
	text, err := r.check(r.withoutDraft(in.Text))
	if err != nil {
		return "", err
	}
	if err := r.checkUndone(text); err != nil {
		return "", err
	}
	if err := r.checkLanguage(text); err != nil {
		return "", err
	}
	if len(r.plan) > 0 && r.isEnglish(text) {
		// Asked twice: what is prepared says the rest.
		text = "J’ai préparé ce qui suit. Rien n’est fait avant votre approbation."
	}
	if err := r.checkEmailed(text); err != nil {
		return "", err
	}
	r.answer = text
	return "Answered.", nil
}

// checkLanguage sends text back once when it is English and the question
// was French.
func (r *askRun) checkLanguage(text string) error {
	if r.languageDoubt || !r.isEnglish(text) {
		return nil
	}
	r.languageDoubt = true
	return &ToolError{Message: "They asked in French, and this is English. Write it in French."}
}

// isEnglish is whether a text of some length is English though they asked
// in French.
func (r *askRun) isEnglish(text string) bool {
	return r.french && utf8.RuneCountInString(text) >= 25 && languageOf(text) != "French" && englishWords.MatchString(text)
}

var englishWords = regexp.MustCompile(`(?i)\b(?:the|and|is|are|has|have|been|for|about|with|that|call)\b`)

var (
	thinking   = regexp.MustCompile(`(?s)<thinking>.*?</thinking>`)
	listNumber = regexp.MustCompile(`(?m)^\s*\d+[.)]\s`)
	heading    = regexp.MustCompile(`(?m)^#+\s*`)
	// aNumber is a run of digits, or one grouped in thousands as either
	// language writes it.
	aNumber = regexp.MustCompile(`\d{1,3}(?:[ ,\x{00a0}\x{202f}]\d{3})+|\d+`)
	// Some models write the answer tool's call out as a tag.
	answerAttr = regexp.MustCompile(`(?s)<answer\s+text="(.*?)"\s*/?>`)
	answerTag  = regexp.MustCompile(`</?answer>`)
	// fieldName is a name from a tool's result, written out as it is.
	fieldName = regexp.MustCompile(`\b(?:total_people|by_status|by_topic|by_assignee|days_open|not_closed|needs_attention)\b`)
	// promise is an answer claiming to have done, or to be about to do,
	// what no tool here can. A net under the instructions, not all of it.
	promise       = regexp.MustCompile(`(?i)\b(?:I(?: will|['’]ll| have|['’]ve)|and will)(?: now| just)? (?:e-?mail(?:ed)?|send|sent|notify|notified|update|updated|delete|deleted)\b|\b(?:je vais|j['’]ai) (?:envoy|modifi|supprim|avis)\p{L}*`)
	strayBrackets = regexp.MustCompile(`\[[^\[\]\n]*\]`)
	aDigits       = regexp.MustCompile(`\d+`)

	markdown = strings.NewReplacer("**", "", "__", "", "`", "")
)

// check cleans an answer and refuses one that names a record no tool
// returned, or a number that neither Writ nor the member gave.
func (r *askRun) check(text string) (string, error) {
	text = answerTag.ReplaceAllString(answerAttr.ReplaceAllString(text, "$1"), "")
	text = strings.TrimSpace(heading.ReplaceAllString(markdown.Replace(thinking.ReplaceAllString(text, "")), ""))
	text = r.namePlaceholders(text)
	if text == "" || !utf8.ValidString(text) || strings.ContainsRune(text, 0) {
		return "", &ToolError{Message: "The answer is empty."}
	}
	if utf8.RuneCountInString(text) > maxAnswer {
		return "", &ToolError{Message: fmt.Sprintf("The answer is too long: at most %d characters.", maxAnswer)}
	}
	if name := fieldName.FindString(text); name != "" {
		return "", &ToolError{Message: fmt.Sprintf("You wrote %q, which is a field's name. Write its value, in plain words.", name)}
	}
	if said := promise.FindString(text); said != "" && len(r.plan) > 0 {
		return "", &ToolError{Message: fmt.Sprintf("You wrote %q, but nothing is sent or changed until they approve it. Say that you prepared it, for them to approve below.", said)}
	} else if said != "" {
		return "", &ToolError{Message: fmt.Sprintf("You wrote %q, but you cannot send or change anything. Begin by saying that you cannot do that yet, then give what you found.", said)}
	}
	if err := r.checkClaims(text); err != nil {
		return "", err
	}
	text = recordRef.ReplaceAllString(text, "[$1]")
	var refs []string
	for _, m := range recordRef.FindAllStringSubmatch(text, -1) {
		if _, ok := r.known[m[1]]; !ok {
			return "", &ToolError{Message: fmt.Sprintf("No tool gave you %s. Name only records the tools returned.", m[1])}
		}
		refs = append(refs, m[1])
	}
	plain := listNumber.ReplaceAllString(recordRef.ReplaceAllString(text, ""), "")
	for _, n := range aNumber.FindAllString(r.withoutDates(plain), -1) {
		if !r.gave(n) {
			return "", &ToolError{Message: fmt.Sprintf("The number %s is in nothing you were given. Use only totals and numbers the tools returned, or leave it out.", n)}
		}
	}
	for _, ref := range refs {
		r.show(ref)
	}
	return r.tidy(text, refs), nil
}

// tidy drops a name the model wrote beside its ref, since the ref shows
// it already, and square brackets round anything else.
func (r *askRun) tidy(text string, refs []string) string {
	text = strayBrackets.ReplaceAllStringFunc(text, func(s string) string {
		if recordRef.MatchString(s) {
			return s
		}
		return s[1 : len(s)-1]
	})
	for _, ref := range refs {
		label := r.known[ref].Label
		if label == "" {
			continue
		}
		at := "[" + ref + "]"
		for _, name := range []string{label, "'" + label + "'", `"` + label + `"`, "(" + label + ")", "«\u00a0" + label + "\u00a0»"} {
			text = strings.ReplaceAll(text, name+" "+at, at)
			text = strings.ReplaceAll(text, name+" ("+at+")", at)
			text = strings.ReplaceAll(text, at+" "+name, at)
			text = strings.ReplaceAll(text, at+": "+name, at)
		}
	}
	return r.link(text)
}

// link puts the ref in place of the first mention of a record's own name,
// where the model wrote the name and not the ref. Only whole names of
// two words or more that one record alone has: a guess would link the
// wrong person.
func (r *askRun) link(text string) string {
	owners := map[string][]string{}
	for ref, rec := range r.known {
		owners[rec.Label] = append(owners[rec.Label], ref)
	}
	for _, m := range r.team {
		owners[m.DisplayName] = append(owners[m.DisplayName], "")
	}
	labels := make([]string, 0, len(owners))
	for label := range owners {
		labels = append(labels, label)
	}
	// Longer names first: one may hold another.
	slices.SortFunc(labels, func(a, b string) int { return cmp.Or(len(b)-len(a), cmp.Compare(a, b)) })
	for _, label := range labels {
		refs := owners[label]
		if len(refs) != 1 || refs[0] == "" || !strings.Contains(label, " ") || strings.Contains(text, "["+refs[0]+"]") {
			continue
		}
		mention := regexp.MustCompile(`(^|[^\p{L}\p{N}])['"]?` + regexp.QuoteMeta(label) + `['"]?($|[^\p{L}\p{N}])`)
		at := mention.FindStringSubmatchIndex(text)
		if at == nil {
			continue
		}
		before, after := text[at[2]:at[3]], text[at[4]:at[5]]
		text = text[:at[0]] + before + "[" + refs[0] + "]" + after + text[at[1]:]
		r.show(refs[0])
	}
	return text
}

func number(digits string) string {
	return cmp.Or(strings.TrimLeft(digits, "0"), "0")
}

// sawNumbers remembers the numbers in a text the model was given.
func (r *askRun) sawNumbers(text string) {
	for _, n := range aNumber.FindAllString(text, -1) {
		r.numbers[number(strings.Join(aDigits.FindAllString(n, -1), ""))] = true
	}
	for _, n := range aDigits.FindAllString(text, -1) {
		r.numbers[number(n)] = true
	}
}

// gave reports whether a number was given, whole, in its parts, or as
// part of a long one: a phone number is written in pieces.
func (r *askRun) gave(n string) bool {
	parts := aDigits.FindAllString(n, -1)
	if r.numbers[number(strings.Join(parts, ""))] {
		return true
	}
	return !slices.ContainsFunc(parts, func(p string) bool {
		if r.numbers[number(p)] {
			return false
		}
		for seen := range r.numbers {
			if len(p) >= 3 && len(seen) >= phoneDigits && strings.Contains(seen, p) {
				return false
			}
		}
		return true
	})
}
