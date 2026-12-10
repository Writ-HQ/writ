package e2e

import (
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Writ-HQ/writ/api/internal/apierror"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/oapi"
)

func casesPath(tenantID uuid.UUID) string {
	return "/v1/tenants/" + tenantID.String() + "/cases"
}

func casePath(tenantID, caseID uuid.UUID) string {
	return casesPath(tenantID) + "/" + caseID.String()
}

func topicsPath(tenantID uuid.UUID) string {
	return "/v1/tenants/" + tenantID.String() + "/case-topics"
}

func openCase(t *testing.T, api http.Handler, as person, tenantID uuid.UUID, body map[string]any) oapi.Case {
	t.Helper()
	rec := call(t, api, as, http.MethodPost, casesPath(tenantID), body)
	requireStatus(t, rec, http.StatusCreated)
	return decode[oapi.Case](t, rec)
}

func changeCase(t *testing.T, api http.Handler, as person, tenantID, caseID uuid.UUID, body map[string]any) oapi.Case {
	t.Helper()
	rec := call(t, api, as, http.MethodPatch, casePath(tenantID, caseID), body)
	requireStatus(t, rec, http.StatusOK)
	return decode[oapi.Case](t, rec)
}

func addTopic(t *testing.T, api http.Handler, as person, tenantID uuid.UUID, name string) oapi.CaseTopic {
	t.Helper()
	rec := call(t, api, as, http.MethodPost, topicsPath(tenantID), map[string]any{"name": name})
	requireStatus(t, rec, http.StatusCreated)
	return decode[oapi.CaseTopic](t, rec)
}

// caseNumbers follows every page of GET /cases with the query and returns
// the case numbers in the order given.
func caseNumbers(t *testing.T, api http.Handler, as person, tenantID uuid.UUID, query url.Values) []int64 {
	t.Helper()
	numbers := []int64{}
	for pages := 0; ; pages++ {
		if pages > 20 {
			t.Fatal("too many pages")
		}
		rec := call(t, api, as, http.MethodGet, casesPath(tenantID)+"?"+query.Encode(), nil)
		requireStatus(t, rec, http.StatusOK)
		page := decode[oapi.CaseList](t, rec)
		for _, c := range page.Data {
			numbers = append(numbers, c.Number)
		}
		if page.Page.NextCursor == nil {
			return numbers
		}
		query.Set("cursor", *page.Page.NextCursor)
	}
}

// officeDay is the date days from today on the test tenant's clock
// (America/Toronto, the default), which decides what is due and overdue.
// UTC's date runs a day ahead of Toronto's every evening.
func officeDay(t *testing.T, days int) string {
	t.Helper()
	toronto, err := time.LoadLocation("America/Toronto")
	if err != nil {
		t.Fatal(err)
	}
	return time.Now().In(toronto).AddDate(0, 0, days).Format(time.DateOnly)
}

func TestOpenAndWorkACase(t *testing.T) {
	api := newAPI(t, auth.Options{})
	tm := newTeam(t, api)
	staff := tm.people["staff"]
	tenant := tm.tenant.Id
	alex := addPerson(t, api, staff, tenant, map[string]any{"first_name": "Alex", "last_name": "Moreau"})
	passports := addTopic(t, api, staff, tenant, "Passports")

	c := openCase(t, api, staff, tenant, map[string]any{
		"person_id": alex.Id, "summary": "  Passport renewal stuck  ", "topic_id": passports.Id,
		"assignee_id": staff.id, "due_on": "2099-01-15", "agency": "Passport Program",
		"agency_reference": "EXAMPLE-0001", "consent_to_act": "written",
	})
	if c.Number != 1 || c.Summary != "Passport renewal stuck" || c.Status != oapi.CaseStatusOpen ||
		c.Person.Id != alex.Id || c.Person.FirstName != "Alex" || c.Person.Deleted ||
		c.Topic == nil || c.Topic.Name != "Passports" || c.Assignee == nil || c.Assignee.DisplayName != "Example staff" ||
		c.DueOn == nil || c.DueOn.Format(time.DateOnly) != "2099-01-15" || *c.Agency != "Passport Program" ||
		c.AgencyContact != nil || c.ConsentToAct != oapi.Written || c.ConsentToActOn == nil ||
		c.ConsentToActOn.Format(time.DateOnly) != officeDay(t, 0) || c.ClosedAt != nil || c.NeedsAttention ||
		c.CreatedBy == nil || c.CreatedBy.Id != staff.id {
		t.Errorf("case = %+v", c)
	}
	if second := openCase(t, api, staff, tenant, map[string]any{"person_id": alex.Id, "summary": "Benefits"}); second.Number != 2 {
		t.Errorf("second case number = %d, want 2", second.Number)
	}

	t.Run("changes, closing and reopening", func(t *testing.T) {
		got := changeCase(t, api, staff, tenant, c.Id, map[string]any{"status": "waiting", "clear": []string{"due_on"}})
		if got.Status != oapi.CaseStatusWaiting || got.DueOn != nil || !got.LastActivityAt.After(c.LastActivityAt) {
			t.Errorf("waiting = %+v", got)
		}
		closed := changeCase(t, api, staff, tenant, c.Id, map[string]any{"status": "closed"})
		if closed.ClosedAt == nil {
			t.Error("closing did not record when")
		}
		reopened := changeCase(t, api, staff, tenant, c.Id, map[string]any{"status": "open", "agency_contact": "Example officer"})
		if reopened.ClosedAt != nil || reopened.AgencyContact == nil || *reopened.AgencyContact != "Example officer" {
			t.Errorf("reopened = %+v", reopened)
		}
		// The same values again change nothing and add no history.
		same := changeCase(t, api, staff, tenant, c.Id, map[string]any{"status": "open"})
		if !same.UpdatedAt.Equal(reopened.UpdatedAt) {
			t.Error("a change to the same values wrote the case")
		}
	})

	t.Run("notes", func(t *testing.T) {
		for _, body := range []string{"Called the passport office.", "Line one\nLine two"} {
			rec := call(t, api, staff, http.MethodPost, casePath(tenant, c.Id)+"/notes", map[string]any{"body": body})
			requireStatus(t, rec, http.StatusCreated)
			n := decode[oapi.CaseNote](t, rec)
			if n.Body != body || n.Author == nil || n.Author.Id != staff.id {
				t.Errorf("note = %+v", n)
			}
		}
		rec := call(t, api, staff, http.MethodGet, casePath(tenant, c.Id)+"/notes?limit=1", nil)
		requireStatus(t, rec, http.StatusOK)
		first := decode[oapi.CaseNoteList](t, rec)
		if len(first.Data) != 1 || first.Data[0].Body != "Called the passport office." || first.Page.NextCursor == nil {
			t.Errorf("first page = %+v", first)
		}
		requireError(t, call(t, api, staff, http.MethodPost, casePath(tenant, c.Id)+"/notes", map[string]any{"body": "  "}),
			http.StatusUnprocessableEntity, apierror.ValidationFailed)
	})

	t.Run("history, newest first", func(t *testing.T) {
		rec := call(t, api, staff, http.MethodGet, casePath(tenant, c.Id)+"/history", nil)
		requireStatus(t, rec, http.StatusOK)
		events := decode[oapi.CaseEventList](t, rec).Data
		var actions []string
		for _, e := range events {
			actions = append(actions, string(e.Action))
		}
		want := []string{"note_added", "note_added", "changed", "changed", "changed", "created"}
		if !slices.Equal(actions, want) {
			t.Fatalf("history = %v, want %v", actions, want)
		}
		waiting := events[len(events)-2]
		if waiting.Changes["status"].From != "open" || waiting.Changes["status"].To != "waiting" ||
			waiting.Changes["due_on"].From != "2099-01-15" || waiting.Changes["due_on"].To != nil {
			t.Errorf("the first change = %+v", waiting.Changes)
		}
		if waiting.Actor == nil || waiting.Actor.Id != staff.id {
			t.Errorf("actor = %+v", waiting.Actor)
		}
	})

	t.Run("validation", func(t *testing.T) {
		volunteer := tm.people["volunteer"]
		stranger := newPerson(t, api)
		gone := addPerson(t, api, staff, tenant, map[string]any{"first_name": "Gone"})
		requireStatus(t, call(t, api, staff, http.MethodDelete, personPath(tenant, gone.Id), nil), http.StatusNoContent)
		tests := []struct {
			body  map[string]any
			field string
		}{
			{map[string]any{"summary": "x"}, "person_id"},
			{map[string]any{"person_id": uuid.New(), "summary": "x"}, "person_id"},
			{map[string]any{"person_id": gone.Id, "summary": "x"}, "person_id"},
			{map[string]any{"person_id": alex.Id}, "summary"},
			{map[string]any{"person_id": alex.Id, "summary": strings.Repeat("x", 201)}, "summary"},
			{map[string]any{"person_id": alex.Id, "summary": "x", "topic_id": uuid.New()}, "topic_id"},
			{map[string]any{"person_id": alex.Id, "summary": "x", "assignee_id": volunteer.id}, "assignee_id"},
			{map[string]any{"person_id": alex.Id, "summary": "x", "assignee_id": stranger.id}, "assignee_id"},
			{map[string]any{"person_id": alex.Id, "summary": "x", "consent_to_act": "verbal", "consent_to_act_on": "2099-01-01"}, "consent_to_act_on"},
			{map[string]any{"person_id": alex.Id, "summary": "x", "consent_to_act_on": "2026-01-01"}, "consent_to_act_on"},
		}
		for _, tt := range tests {
			body := requireError(t, call(t, api, staff, http.MethodPost, casesPath(tenant), tt.body),
				http.StatusUnprocessableEntity, apierror.ValidationFailed)
			if body.Details == nil || *(*body.Details)[0].Field != tt.field {
				t.Errorf("%v: details = %+v, want %s", tt.body, body.Details, tt.field)
			}
		}
		for _, change := range []map[string]any{
			{},
			{"status": "lost"},
			{"due_on": "2099-01-01", "clear": []string{"due_on"}},
			{"clear": []string{"summary"}},
			{"assignee_id": volunteer.id},
		} {
			requireError(t, call(t, api, staff, http.MethodPatch, casePath(tenant, c.Id), change),
				http.StatusUnprocessableEntity, apierror.ValidationFailed)
		}
		requireError(t, call(t, api, staff, http.MethodGet, casePath(tenant, uuid.New()), nil), http.StatusNotFound, apierror.NotFound)
	})

	t.Run("a person deleted later", func(t *testing.T) {
		sam := addPerson(t, api, staff, tenant, map[string]any{"first_name": "Sam"})
		sc := openCase(t, api, staff, tenant, map[string]any{"person_id": sam.Id, "summary": "Pension question"})
		requireStatus(t, call(t, api, staff, http.MethodDelete, personPath(tenant, sam.Id), nil), http.StatusNoContent)
		rec := call(t, api, staff, http.MethodGet, casePath(tenant, sc.Id), nil)
		requireStatus(t, rec, http.StatusOK)
		if p := decode[oapi.Case](t, rec).Person; !p.Deleted || p.FirstName != "" || p.Id != sam.Id {
			t.Errorf("person = %+v", p)
		}
	})
}

func TestListCasesAndAttention(t *testing.T) {
	api := newAPI(t, auth.Options{})
	tm := newTeam(t, api)
	staff, admin := tm.people["staff"], tm.people["admin"]
	tenant := tm.tenant.Id
	alex := addPerson(t, api, staff, tenant, map[string]any{"first_name": "Alex"})
	sam := addPerson(t, api, staff, tenant, map[string]any{"first_name": "Sam"})
	topic := addTopic(t, api, staff, tenant, "Immigration")
	yesterday := officeDay(t, -1)

	// 1 overdue, 2 quiet, 3 fine, 4 closed and overdue, 5 unassigned.
	c1 := openCase(t, api, staff, tenant, map[string]any{"person_id": alex.Id, "summary": "One", "assignee_id": staff.id, "due_on": yesterday})
	c2 := openCase(t, api, staff, tenant, map[string]any{"person_id": alex.Id, "summary": "Two", "assignee_id": staff.id, "topic_id": topic.Id})
	openCase(t, api, staff, tenant, map[string]any{"person_id": sam.Id, "summary": "Three", "assignee_id": admin.id})
	c4 := openCase(t, api, staff, tenant, map[string]any{"person_id": sam.Id, "summary": "Four", "assignee_id": staff.id, "due_on": yesterday})
	changeCase(t, api, staff, tenant, c4.Id, map[string]any{"status": "closed"})
	openCase(t, api, staff, tenant, map[string]any{"person_id": sam.Id, "summary": "Five"})
	inTenantAs(t, tenant, staff, "UPDATE cases SET last_activity_at = now() - interval '15 days' WHERE id = $1", c2.Id)

	if got := getCase(t, api, staff, tenant, c1.Id); !got.NeedsAttention {
		t.Error("the overdue case does not need attention")
	}
	if got := getCase(t, api, staff, tenant, c2.Id); !got.NeedsAttention {
		t.Error("the quiet case does not need attention")
	}

	tests := []struct {
		query url.Values
		want  []int64
	}{
		{url.Values{}, []int64{5, 4, 3, 2, 1}},
		{url.Values{"limit": {"2"}}, []int64{5, 4, 3, 2, 1}},
		{url.Values{"closed": {"false"}}, []int64{5, 3, 2, 1}},
		{url.Values{"closed": {"true"}}, []int64{4}},
		{url.Values{"status": {"closed"}}, []int64{4}},
		{url.Values{"assignee_id": {staff.id.String()}}, []int64{4, 2, 1}},
		{url.Values{"unassigned": {"true"}}, []int64{5}},
		{url.Values{"person_id": {alex.Id.String()}}, []int64{2, 1}},
		{url.Values{"topic_id": {topic.Id.String()}}, []int64{2}},
		{url.Values{"needs_attention": {"true"}}, []int64{2, 1}},
		{url.Values{"needs_attention": {"true"}, "assignee_id": {admin.id.String()}}, []int64{}},
	}
	for _, tt := range tests {
		if got := caseNumbers(t, api, staff, tenant, tt.query); !slices.Equal(got, tt.want) {
			t.Errorf("%v = %v, want %v", tt.query, got, tt.want)
		}
	}
	requireError(t, call(t, api, staff, http.MethodGet, casesPath(tenant)+"?status=lost", nil), http.StatusBadRequest, apierror.BadRequest)
	requireError(t, call(t, api, staff, http.MethodGet, casesPath(tenant)+"?cursor=xyz", nil), http.StatusBadRequest, apierror.InvalidCursor)

	// A note is activity: the quiet case is quiet no more.
	requireStatus(t, call(t, api, staff, http.MethodPost, casePath(tenant, c2.Id)+"/notes", map[string]any{"body": "Followed up."}), http.StatusCreated)
	if got := caseNumbers(t, api, staff, tenant, url.Values{"needs_attention": {"true"}}); !slices.Equal(got, []int64{1}) {
		t.Errorf("after the note = %v, want [1]", got)
	}
}

func getCase(t *testing.T, api http.Handler, as person, tenantID, caseID uuid.UUID) oapi.Case {
	t.Helper()
	rec := call(t, api, as, http.MethodGet, casePath(tenantID, caseID), nil)
	requireStatus(t, rec, http.StatusOK)
	return decode[oapi.Case](t, rec)
}

func TestDeleteAndRestoreACase(t *testing.T) {
	api := newAPI(t, auth.Options{})
	tm := newTeam(t, api)
	staff, admin := tm.people["staff"], tm.people["admin"]
	tenant := tm.tenant.Id
	alex := addPerson(t, api, staff, tenant, map[string]any{"first_name": "Alex"})
	c := openCase(t, api, staff, tenant, map[string]any{"person_id": alex.Id, "summary": "Passport renewal"})

	requireError(t, call(t, api, staff, http.MethodDelete, casePath(tenant, c.Id), nil), http.StatusForbidden, apierror.PermissionDenied)
	requireStatus(t, call(t, api, admin, http.MethodDelete, casePath(tenant, c.Id), nil), http.StatusNoContent)
	requireError(t, call(t, api, staff, http.MethodGet, casePath(tenant, c.Id), nil), http.StatusNotFound, apierror.NotFound)
	requireError(t, call(t, api, staff, http.MethodPost, casePath(tenant, c.Id)+"/notes", map[string]any{"body": "x"}),
		http.StatusNotFound, apierror.NotFound)
	if got := caseNumbers(t, api, staff, tenant, url.Values{}); len(got) != 0 {
		t.Errorf("list after delete = %v", got)
	}

	requireError(t, call(t, api, staff, http.MethodPost, casePath(tenant, c.Id)+"/restore", nil), http.StatusForbidden, apierror.PermissionDenied)
	rec := call(t, api, admin, http.MethodPost, casePath(tenant, c.Id)+"/restore", nil)
	requireStatus(t, rec, http.StatusOK)
	if got := decode[oapi.Case](t, rec); got.Id != c.Id || got.Number != 1 {
		t.Errorf("restored = %+v", got)
	}
	requireError(t, call(t, api, admin, http.MethodPost, casePath(tenant, c.Id)+"/restore", nil), http.StatusNotFound, apierror.NotFound)

	events := eventsAbout(t, tenant, admin, "case")
	if len(events) != 2 || events[0].action != "case.deleted" || events[1].action != "case.restored" ||
		events[0].entity != c.Id || events[0].actor != admin.id || len(events[0].metadata) != 0 {
		t.Errorf("audit events = %+v", events)
	}
}

func TestCaseTopics(t *testing.T) {
	api := newAPI(t, auth.Options{})
	tm := newTeam(t, api)
	staff, admin := tm.people["staff"], tm.people["admin"]
	tenant := tm.tenant.Id

	tax := addTopic(t, api, staff, tenant, "Tax")
	benefits := addTopic(t, api, staff, tenant, " Benefits ")
	if benefits.Name != "Benefits" {
		t.Errorf("name = %q", benefits.Name)
	}
	requireError(t, call(t, api, staff, http.MethodPost, topicsPath(tenant), map[string]any{"name": "TAX"}), http.StatusConflict, apierror.Conflict)
	rec := call(t, api, staff, http.MethodGet, topicsPath(tenant), nil)
	requireStatus(t, rec, http.StatusOK)
	if list := decode[oapi.CaseTopicList](t, rec).Data; len(list) != 2 || list[0].Name != "Benefits" || list[1].Name != "Tax" {
		t.Errorf("topics = %+v", list)
	}

	alex := addPerson(t, api, staff, tenant, map[string]any{"first_name": "Alex"})
	c := openCase(t, api, staff, tenant, map[string]any{"person_id": alex.Id, "summary": "Tax return", "topic_id": tax.Id})

	topicPath := topicsPath(tenant) + "/" + tax.Id.String()
	requireError(t, call(t, api, staff, http.MethodPatch, topicPath, map[string]any{"name": "Taxes"}), http.StatusForbidden, apierror.PermissionDenied)
	requireError(t, call(t, api, admin, http.MethodPatch, topicPath, map[string]any{"name": "benefits"}), http.StatusConflict, apierror.Conflict)
	requireStatus(t, call(t, api, admin, http.MethodPatch, topicPath, map[string]any{"name": "Taxes"}), http.StatusOK)
	if got := getCase(t, api, staff, tenant, c.Id); got.Topic == nil || got.Topic.Name != "Taxes" {
		t.Errorf("topic after rename = %+v", got.Topic)
	}

	requireError(t, call(t, api, staff, http.MethodDelete, topicPath, nil), http.StatusForbidden, apierror.PermissionDenied)
	requireStatus(t, call(t, api, admin, http.MethodDelete, topicPath, nil), http.StatusNoContent)
	// The case keeps its topic; new cases cannot use it.
	if got := getCase(t, api, staff, tenant, c.Id); got.Topic == nil || got.Topic.Name != "Taxes" {
		t.Errorf("topic after delete = %+v", got.Topic)
	}
	requireError(t, call(t, api, staff, http.MethodPost, casesPath(tenant), map[string]any{"person_id": alex.Id, "summary": "x", "topic_id": tax.Id}),
		http.StatusUnprocessableEntity, apierror.ValidationFailed)
	requireError(t, call(t, api, admin, http.MethodDelete, topicPath, nil), http.StatusNotFound, apierror.NotFound)

	events := eventsAbout(t, tenant, admin, "case_topic")
	if len(events) != 2 || events[0].action != "topic.renamed" || events[1].action != "topic.deleted" {
		t.Errorf("audit events = %+v", events)
	}
}

func TestWhoMayWorkCases(t *testing.T) {
	api := newAPI(t, auth.Options{})
	tm := newTeam(t, api)
	owner, staff, volunteer := tm.people["owner"], tm.people["staff"], tm.people["volunteer"]
	tenant := tm.tenant.Id
	alex := addPerson(t, api, staff, tenant, map[string]any{"first_name": "Alex"})
	c := openCase(t, api, staff, tenant, map[string]any{"person_id": alex.Id, "summary": "Passport renewal"})

	requests := []struct {
		method, path string
		body         any
	}{
		{http.MethodGet, casesPath(tenant), nil},
		{http.MethodPost, casesPath(tenant), map[string]any{"person_id": alex.Id, "summary": "x"}},
		{http.MethodGet, casePath(tenant, c.Id), nil},
		{http.MethodPatch, casePath(tenant, c.Id), map[string]any{"status": "waiting"}},
		{http.MethodDelete, casePath(tenant, c.Id), nil},
		{http.MethodPost, casePath(tenant, c.Id) + "/restore", nil},
		{http.MethodGet, casePath(tenant, c.Id) + "/notes", nil},
		{http.MethodPost, casePath(tenant, c.Id) + "/notes", map[string]any{"body": "x"}},
		{http.MethodGet, casePath(tenant, c.Id) + "/history", nil},
		{http.MethodGet, topicsPath(tenant), nil},
		{http.MethodPost, topicsPath(tenant), map[string]any{"name": "x"}},
	}
	for _, r := range requests {
		requireError(t, call(t, api, volunteer, r.method, r.path, r.body), http.StatusForbidden, apierror.PermissionDenied)
	}
	stranger := newPerson(t, api)
	for _, r := range requests {
		requireError(t, call(t, api, stranger, r.method, r.path, r.body), http.StatusNotFound, apierror.NotFound)
	}

	// Another tenant of the same owner sees none of it, and cannot open
	// a case for this tenant's person.
	campaign := createTenant(t, api, owner, "Example Campaign")
	requireError(t, call(t, api, owner, http.MethodGet, casePath(campaign.Id, c.Id), nil), http.StatusNotFound, apierror.NotFound)
	requireError(t, call(t, api, owner, http.MethodPatch, casePath(campaign.Id, c.Id), map[string]any{"status": "closed"}),
		http.StatusNotFound, apierror.NotFound)
	requireError(t, call(t, api, owner, http.MethodPost, casesPath(campaign.Id), map[string]any{"person_id": alex.Id, "summary": "x"}),
		http.StatusUnprocessableEntity, apierror.ValidationFailed)
	if got := caseNumbers(t, api, owner, campaign.Id, url.Values{}); len(got) != 0 {
		t.Errorf("the campaign lists %v", got)
	}
	// Its own numbering starts at 1.
	sam := addPerson(t, api, owner, campaign.Id, map[string]any{"first_name": "Sam"})
	if got := openCase(t, api, owner, campaign.Id, map[string]any{"person_id": sam.Id, "summary": "x"}); got.Number != 1 {
		t.Errorf("the campaign's first case is number %d", got.Number)
	}
}
