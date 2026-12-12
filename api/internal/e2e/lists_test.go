package e2e

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/apierror"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/oapi"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

func listsPath(tenantID uuid.UUID) string {
	return "/v1/tenants/" + tenantID.String() + "/lists"
}

func listPath(tenantID, listID uuid.UUID) string {
	return listsPath(tenantID) + "/" + listID.String()
}

func makeList(t *testing.T, api http.Handler, as person, tenantID uuid.UUID, name string, filter map[string]any) oapi.List {
	t.Helper()
	rec := call(t, api, as, http.MethodPost, listsPath(tenantID), map[string]any{"name": name, "filter": filter})
	requireStatus(t, rec, http.StatusCreated)
	return decode[oapi.List](t, rec)
}

// listedNames follows every page of a list's people and returns their
// first names, sorted.
func listedNames(t *testing.T, api http.Handler, as person, tenantID, listID uuid.UUID) []string {
	t.Helper()
	names := []string{}
	path := listPath(tenantID, listID) + "/people?limit=2"
	for pages := 0; ; pages++ {
		if pages > 20 {
			t.Fatal("too many pages")
		}
		rec := call(t, api, as, http.MethodGet, path, nil)
		requireStatus(t, rec, http.StatusOK)
		page := decode[oapi.PersonList](t, rec)
		for _, p := range page.Data {
			names = append(names, p.FirstName)
		}
		if page.Page.NextCursor == nil {
			sort.Strings(names)
			return names
		}
		path = listPath(tenantID, listID) + "/people?limit=2&cursor=" + *page.Page.NextCursor
	}
}

func TestListsThatUpdateThemselves(t *testing.T) {
	api := newAPI(t, auth.Options{})
	tm := newTeam(t, api)
	staff, admin := tm.people["staff"], tm.people["admin"]
	tenant := tm.tenant.Id

	housing := addTag(t, api, staff, tenant, "Housing")
	transit := addTag(t, api, staff, tenant, "Transit")
	ward := addField(t, api, admin, tenant, map[string]any{"label": "Ward", "kind": "choice", "options": []string{"Ward 7", "Ward 8"}})
	lakeview := map[string]any{"line1": "1 Example St", "city": "Lakeview", "region": "ON", "postal_code": "K1A 0A1"}
	elsewhere := map[string]any{"line1": "2 Example St", "city": "Riverside", "region": "ON", "postal_code": "K2B 1B1"}

	alex := addPerson(t, api, staff, tenant, map[string]any{"first_name": "Alex", "language": "fr", "address": lakeview,
		"emails": []string{"alex@example.test"}, "tag_ids": []uuid.UUID{housing.Id}, "fields": map[string]any{ward.Id.String(): "Ward 7"}})
	addPerson(t, api, staff, tenant, map[string]any{"first_name": "Sam", "language": "en", "address": lakeview,
		"phones": []map[string]any{{"number": "613-555-0101"}}, "tag_ids": []uuid.UUID{transit.Id}})
	addPerson(t, api, staff, tenant, map[string]any{"first_name": "Lee", "language": "fr", "address": elsewhere,
		"emails": []string{"lee@example.test"}, "fields": map[string]any{ward.Id.String(): "Ward 8"}})
	addPerson(t, api, staff, tenant, map[string]any{"first_name": "Jo"})
	recordConsent(t, api, staff, tenant, alex.Id, map[string]any{"channel": "email", "status": "opted_in", "source": "signup_form"})

	tests := []struct {
		name   string
		filter map[string]any
		want   []string
	}{
		{"everyone", map[string]any{}, []string{"Alex", "Jo", "Lee", "Sam"}},
		{"French speakers", map[string]any{"language": "fr"}, []string{"Alex", "Lee"}},
		{"language not known", map[string]any{"language": "unknown"}, []string{"Jo"}},
		{"either tag", map[string]any{"tag_ids": []uuid.UUID{housing.Id, transit.Id}}, []string{"Alex", "Sam"}},
		{"Lakeview", map[string]any{"city": "LAKEVIEW"}, []string{"Alex", "Sam"}},
		{"postal area", map[string]any{"postal_prefix": "k2b"}, []string{"Lee"}},
		{"opted in to email", map[string]any{"consent": map[string]any{"channel": "email", "status": "opted_in"}}, []string{"Alex"}},
		{"not asked about email", map[string]any{"consent": map[string]any{"channel": "email", "status": "not_asked"}}, []string{"Jo", "Lee", "Sam"}},
		{"in Ward 8", map[string]any{"fields": []map[string]any{{"field_id": ward.Id, "value": "ward 8"}}}, []string{"Lee"}},
		{"with a phone", map[string]any{"has_phone": true}, []string{"Sam"}},
		{"without an email", map[string]any{"has_email": false}, []string{"Jo", "Sam"}},
		{"French speakers in Lakeview with email", map[string]any{"language": "fr", "city": "Lakeview", "has_email": true}, []string{"Alex"}},
	}
	for _, tt := range tests {
		l := makeList(t, api, staff, tenant, tt.name, tt.filter)
		if got := listedNames(t, api, staff, tenant, l.Id); !slices.Equal(got, tt.want) {
			t.Errorf("%s: %v, want %v", tt.name, got, tt.want)
		}
	}

	t.Run("a list updates itself", func(t *testing.T) {
		l := makeList(t, api, staff, tenant, "Housing", map[string]any{"tag_ids": []uuid.UUID{housing.Id}})
		addPerson(t, api, staff, tenant, map[string]any{"first_name": "Robin", "tag_ids": []uuid.UUID{housing.Id}})
		if got := listedNames(t, api, staff, tenant, l.Id); !slices.Equal(got, []string{"Alex", "Robin"}) {
			t.Errorf("after adding Robin = %v", got)
		}
		requireStatus(t, call(t, api, staff, http.MethodDelete, personPath(tenant, alex.Id), nil), http.StatusNoContent)
		if got := listedNames(t, api, staff, tenant, l.Id); !slices.Equal(got, []string{"Robin"}) {
			t.Errorf("after deleting Alex = %v", got)
		}
		requireStatus(t, call(t, api, staff, http.MethodPost, personPath(tenant, alex.Id)+"/restore", nil), http.StatusOK)
	})

	t.Run("changing and deleting", func(t *testing.T) {
		l := makeList(t, api, staff, tenant, "To change", map[string]any{"language": "en"})
		if l.Filter.Language == nil || *l.Filter.Language != oapi.PersonLanguageEn {
			t.Errorf("filter = %+v", l.Filter)
		}
		rec := call(t, api, staff, http.MethodPatch, listPath(tenant, l.Id), map[string]any{"name": "Changed", "filter": map[string]any{"city": "Riverside"}})
		requireStatus(t, rec, http.StatusOK)
		changed := decode[oapi.List](t, rec)
		if changed.Name != "Changed" || changed.Filter.Language != nil || changed.Filter.City == nil || *changed.Filter.City != "Riverside" {
			t.Errorf("changed = %+v", changed)
		}
		if got := listedNames(t, api, staff, tenant, l.Id); !slices.Equal(got, []string{"Lee"}) {
			t.Errorf("after the change = %v", got)
		}
		requireError(t, call(t, api, staff, http.MethodPatch, listPath(tenant, l.Id), map[string]any{"name": "everyone"}),
			http.StatusConflict, apierror.Conflict)
		requireError(t, call(t, api, staff, http.MethodPatch, listPath(tenant, l.Id), map[string]any{}),
			http.StatusUnprocessableEntity, apierror.ValidationFailed)
		requireStatus(t, call(t, api, staff, http.MethodDelete, listPath(tenant, l.Id), nil), http.StatusNoContent)
		requireError(t, call(t, api, staff, http.MethodGet, listPath(tenant, l.Id)+"/people", nil), http.StatusNotFound, apierror.NotFound)
	})

	t.Run("validation", func(t *testing.T) {
		for _, body := range []map[string]any{
			{"name": ""},
			{"name": strings.Repeat("x", 81)},
			{"name": "x", "filter": map[string]any{"language": "de"}},
			{"name": "x", "filter": map[string]any{"tag_ids": []uuid.UUID{uuid.New()}}},
			{"name": "x", "filter": map[string]any{"fields": []map[string]any{{"field_id": uuid.New(), "value": "x"}}}},
			{"name": "x", "filter": map[string]any{"fields": []map[string]any{{"field_id": ward.Id, "value": "Ward 9"}}}},
			{"name": "x", "filter": map[string]any{"fields": []map[string]any{{"field_id": ward.Id, "value": nil}}}},
			{"name": "x", "filter": map[string]any{"postal_prefix": "K1%"}},
			{"name": "x", "filter": map[string]any{"district_id": uuid.New()}},
			{"name": "x", "filter": map[string]any{"consent": map[string]any{"channel": "fax", "status": "opted_in"}}},
		} {
			requireError(t, call(t, api, staff, http.MethodPost, listsPath(tenant), body), http.StatusUnprocessableEntity, apierror.ValidationFailed)
		}
		requireError(t, call(t, api, staff, http.MethodPost, listsPath(tenant), map[string]any{"name": "EVERYONE"}), http.StatusConflict, apierror.Conflict)
	})
}

func TestVolunteersSeeOnlyTheirLists(t *testing.T) {
	api := newAPI(t, auth.Options{})
	tm := newTeam(t, api)
	staff, volunteer := tm.people["staff"], tm.people["volunteer"]
	tenant := tm.tenant.Id
	addPerson(t, api, staff, tenant, map[string]any{"first_name": "Alex", "language": "fr"})
	addPerson(t, api, staff, tenant, map[string]any{"first_name": "Sam", "language": "en"})
	french := makeList(t, api, staff, tenant, "French speakers", map[string]any{"language": "fr"})
	english := makeList(t, api, staff, tenant, "English speakers", map[string]any{"language": "en"})

	volunteerLists := func() []string {
		rec := call(t, api, volunteer, http.MethodGet, listsPath(tenant), nil)
		requireStatus(t, rec, http.StatusOK)
		var names []string
		for _, l := range decode[oapi.ListPage](t, rec).Data {
			names = append(names, l.Name)
		}
		return names
	}

	// Nothing assigned: no lists, and every list is 404.
	if got := volunteerLists(); len(got) != 0 {
		t.Errorf("unassigned volunteer sees %v", got)
	}
	requireError(t, call(t, api, volunteer, http.MethodGet, listPath(tenant, french.Id), nil), http.StatusNotFound, apierror.NotFound)
	requireError(t, call(t, api, volunteer, http.MethodGet, listPath(tenant, french.Id)+"/people", nil), http.StatusNotFound, apierror.NotFound)

	// Assigned one list: they see it and its people, and nothing else.
	if french.AssigneesVersion != 1 {
		t.Errorf("a new list's assignees_version = %d, want 1", french.AssigneesVersion)
	}
	rec := call(t, api, staff, http.MethodPut, listPath(tenant, french.Id)+"/assignees", map[string]any{"user_ids": []uuid.UUID{volunteer.id}, "version": 1})
	requireStatus(t, rec, http.StatusOK)
	assigned := decode[oapi.List](t, rec)
	if got := assigned.Assignees; len(got) != 1 || got[0].Id != volunteer.id || got[0].DisplayName != "Example volunteer" {
		t.Errorf("assignees = %+v", got)
	}
	if assigned.AssigneesVersion != 2 {
		t.Errorf("assignees_version after a change = %d, want 2", assigned.AssigneesVersion)
	}
	// A change made from the old version is refused, and changes nothing.
	requireError(t, call(t, api, staff, http.MethodPut, listPath(tenant, french.Id)+"/assignees", map[string]any{"user_ids": []uuid.UUID{}, "version": 1}),
		http.StatusConflict, apierror.Conflict)
	if got := volunteerLists(); !slices.Equal(got, []string{"French speakers"}) {
		t.Errorf("volunteer sees %v", got)
	}
	if got := listedNames(t, api, volunteer, tenant, french.Id); !slices.Equal(got, []string{"Alex"}) {
		t.Errorf("volunteer's list = %v", got)
	}
	requireError(t, call(t, api, volunteer, http.MethodGet, listPath(tenant, english.Id)+"/people", nil), http.StatusNotFound, apierror.NotFound)
	// Still no people, tags or anyone outside the list.
	requireError(t, call(t, api, volunteer, http.MethodGet, peoplePath(tenant), nil), http.StatusForbidden, apierror.PermissionDenied)
	// And no managing lists.
	requireError(t, call(t, api, volunteer, http.MethodPost, listsPath(tenant), map[string]any{"name": "Mine"}), http.StatusForbidden, apierror.PermissionDenied)
	requireError(t, call(t, api, volunteer, http.MethodPut, listPath(tenant, french.Id)+"/assignees", map[string]any{"user_ids": []uuid.UUID{}, "version": 2}),
		http.StatusForbidden, apierror.PermissionDenied)
	requireError(t, call(t, api, volunteer, http.MethodDelete, listPath(tenant, french.Id), nil), http.StatusForbidden, apierror.PermissionDenied)

	// Taken off it: 404 again.
	requireStatus(t, call(t, api, staff, http.MethodPut, listPath(tenant, french.Id)+"/assignees", map[string]any{"user_ids": []uuid.UUID{}, "version": 2}), http.StatusOK)
	requireError(t, call(t, api, volunteer, http.MethodGet, listPath(tenant, french.Id)+"/people", nil), http.StatusNotFound, apierror.NotFound)

	// Only active members may be assigned.
	stranger := newPerson(t, api)
	requireError(t, call(t, api, staff, http.MethodPut, listPath(tenant, french.Id)+"/assignees", map[string]any{"user_ids": []uuid.UUID{stranger.id}, "version": 3}),
		http.StatusUnprocessableEntity, apierror.ValidationFailed)
	requireError(t, call(t, api, staff, http.MethodPut, listPath(tenant, french.Id)+"/assignees", map[string]any{"user_ids": []uuid.UUID{volunteer.id, volunteer.id}, "version": 3}),
		http.StatusUnprocessableEntity, apierror.ValidationFailed)

	// Each change of assignees is in the audit log, with ids only.
	events := eventsAbout(t, tenant, staff, "list")
	if len(events) != 2 || events[0].action != "list.assignees_changed" || events[1].action != "list.assignees_changed" {
		t.Fatalf("audit events = %+v", events)
	}
	added, _ := events[0].metadata["added"].([]any)
	removed, _ := events[1].metadata["removed"].([]any)
	if len(added) != 1 || added[0] != volunteer.id.String() || len(removed) != 1 || removed[0] != volunteer.id.String() {
		t.Errorf("audit metadata = %+v, %+v", events[0].metadata, events[1].metadata)
	}

	// Another tenant cannot reach the list.
	owner := tm.people["owner"]
	campaign := createTenant(t, api, owner, "Example Campaign")
	requireError(t, call(t, api, owner, http.MethodGet, listPath(campaign.Id, french.Id)+"/people", nil), http.StatusNotFound, apierror.NotFound)
}

// A member who leaves or is removed is taken off every list, so being
// invited again does not bring the lists back.
func TestRemovedMembersLoseTheirLists(t *testing.T) {
	api := newAPI(t, auth.Options{})
	tm := newTeam(t, api)
	owner, staff, volunteer := tm.people["owner"], tm.people["staff"], tm.people["volunteer"]
	tenant := tm.tenant.Id
	list := makeList(t, api, staff, tenant, "Doors to knock", map[string]any{"language": "fr"})
	other := makeList(t, api, staff, tenant, "Calls to make", map[string]any{"language": "en"})
	requireStatus(t, call(t, api, staff, http.MethodPut, listPath(tenant, list.Id)+"/assignees",
		map[string]any{"user_ids": []uuid.UUID{volunteer.id, staff.id}, "version": 1}), http.StatusOK)
	if got := listedNames(t, api, volunteer, tenant, list.Id); len(got) != 0 {
		t.Fatalf("the volunteer's list = %v, want it readable and empty", got)
	}

	requireStatus(t, call(t, api, owner, http.MethodDelete, memberPath(tenant, tm.ids["volunteer"]), nil), http.StatusNoContent)

	got := getList(t, api, staff, tenant, list.Id)
	if len(got.Assignees) != 1 || got.Assignees[0].Id != staff.id {
		t.Errorf("assignees after removing the volunteer = %+v, want only staff", got.Assignees)
	}
	// The removal moved the version on, so a change chosen from the set
	// that still had the volunteer is refused and read again.
	if got.AssigneesVersion != 3 {
		t.Errorf("assignees_version after the removal = %d, want 3", got.AssigneesVersion)
	}
	requireError(t, call(t, api, staff, http.MethodPut, listPath(tenant, list.Id)+"/assignees",
		map[string]any{"user_ids": []uuid.UUID{staff.id}, "version": 2}), http.StatusConflict, apierror.Conflict)
	// A list they were not on keeps its version.
	if v := getList(t, api, staff, tenant, other.Id).AssigneesVersion; v != 1 {
		t.Errorf("another list's assignees_version = %d, want 1", v)
	}

	// Invited again and back on the team, the volunteer has no lists.
	again := invite(t, api, owner, tenant, "volunteer@example.test", "volunteer")
	requireStatus(t, accept(t, api, volunteer, again.Token), http.StatusOK)
	rec := call(t, api, volunteer, http.MethodGet, listsPath(tenant), nil)
	requireStatus(t, rec, http.StatusOK)
	if lists := decode[oapi.ListPage](t, rec).Data; len(lists) != 0 {
		t.Errorf("the volunteer, back, sees lists %+v, want none", lists)
	}
	requireError(t, call(t, api, volunteer, http.MethodGet, listPath(tenant, list.Id), nil), http.StatusNotFound, apierror.NotFound)
	requireError(t, call(t, api, volunteer, http.MethodGet, listPath(tenant, list.Id)+"/people", nil), http.StatusNotFound, apierror.NotFound)

	// Leaving does the same.
	requireStatus(t, call(t, api, staff, http.MethodDelete, memberPath(tenant, tm.ids["staff"]), nil), http.StatusNoContent)
	got = getList(t, api, owner, tenant, list.Id)
	if len(got.Assignees) != 0 || got.AssigneesVersion != 4 {
		t.Errorf("after staff left: assignees %+v, version %d; want none, 4", got.Assignees, got.AssigneesVersion)
	}
}

func getList(t *testing.T, api http.Handler, as person, tenantID, listID uuid.UUID) oapi.List {
	t.Helper()
	rec := call(t, api, as, http.MethodGet, listPath(tenantID, listID), nil)
	requireStatus(t, rec, http.StatusOK)
	return decode[oapi.List](t, rec)
}

// Leaving one tenant, or being removed from it, takes a member off that
// tenant's lists only.
func TestRemovalLeavesOtherTenantsListsAlone(t *testing.T) {
	api := newAPI(t, auth.Options{})
	tm := newTeam(t, api)
	owner, volunteer := tm.people["owner"], tm.people["volunteer"]
	office := tm.tenant.Id
	campaign := createTenant(t, api, owner, "Example Campaign").Id
	addMember(t, campaign, owner, volunteer, "volunteer", "active")

	assign := func(tenantID uuid.UUID, name string) oapi.List {
		l := makeList(t, api, owner, tenantID, name, map[string]any{"language": "fr"})
		rec := call(t, api, owner, http.MethodPut, listPath(tenantID, l.Id)+"/assignees",
			map[string]any{"user_ids": []uuid.UUID{volunteer.id}, "version": 1})
		requireStatus(t, rec, http.StatusOK)
		return decode[oapi.List](t, rec)
	}
	officeList := assign(office, "Office doors")
	campaignList := assign(campaign, "Campaign doors")

	// The volunteer leaves the office.
	requireStatus(t, call(t, api, volunteer, http.MethodDelete, memberPath(office, tm.ids["volunteer"]), nil), http.StatusNoContent)

	if got := getList(t, api, owner, office, officeList.Id); len(got.Assignees) != 0 {
		t.Errorf("office list assignees = %+v, want none", got.Assignees)
	}
	got := getList(t, api, owner, campaign, campaignList.Id)
	if len(got.Assignees) != 1 || got.Assignees[0].Id != volunteer.id || got.AssigneesVersion != campaignList.AssigneesVersion {
		t.Errorf("campaign list = %+v, version %d; want the volunteer still on it, version %d",
			got.Assignees, got.AssigneesVersion, campaignList.AssigneesVersion)
	}
	if names := listedNames(t, api, volunteer, campaign, campaignList.Id); len(names) != 0 {
		t.Errorf("the volunteer's campaign list = %v, want it readable and empty", names)
	}
}

// PUT /assignees needs the version the set was chosen from; a missing one
// would decode as 0 and look like a stale version (409), so it is refused
// as invalid instead.
func TestAssigneesNeedAVersion(t *testing.T) {
	api := newAPI(t, auth.Options{})
	tm := newTeam(t, api)
	staff, volunteer := tm.people["staff"], tm.people["volunteer"]
	tenant := tm.tenant.Id
	list := makeList(t, api, staff, tenant, "Doors to knock", nil)
	path := listPath(tenant, list.Id) + "/assignees"

	for _, body := range []map[string]any{
		{"user_ids": []uuid.UUID{volunteer.id}},
		{"user_ids": []uuid.UUID{volunteer.id}, "version": 0},
		{"user_ids": []uuid.UUID{volunteer.id}, "version": -1},
	} {
		e := requireError(t, call(t, api, staff, http.MethodPut, path, body), http.StatusUnprocessableEntity, apierror.ValidationFailed)
		if e.Details == nil || len(*e.Details) != 1 || (*e.Details)[0].Field == nil || *(*e.Details)[0].Field != "version" {
			t.Errorf("%v: error details = %+v, want one about version", body, e.Details)
		}
	}
	if got := getList(t, api, staff, tenant, list.Id); len(got.Assignees) != 0 || got.AssigneesVersion != 1 {
		t.Errorf("after refused changes: %+v, version %d", got.Assignees, got.AssigneesVersion)
	}
}

// waitForLockWaits waits until n sessions of the test database are
// waiting for a lock, so a test can order concurrent transactions.
func waitForLockWaits(t *testing.T, n int) {
	t.Helper()
	waitForLockWaitsOr(t, n, nil)
}

// waitForLockWaitsOr is waitForLockWaits, except that a request that
// finishes first, instead of waiting, stops the wait: it returns that
// request's recorder, and nil when n sessions are waiting.
func waitForLockWaitsOr(t *testing.T, n int, done <-chan *httptest.ResponseRecorder) *httptest.ResponseRecorder {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		var waiting int
		err := db.Superuser.QueryRow(t.Context(),
			"SELECT count(*) FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'").Scan(&waiting)
		if err != nil {
			t.Fatal(err)
		}
		if waiting >= n {
			return nil
		}
		if time.Now().After(deadline) {
			t.Fatalf("%d sessions waiting for a lock, want %d", waiting, n)
		}
		select {
		case rec := <-done:
			return rec
		case <-time.After(10 * time.Millisecond):
		}
	}
}

// requestAsync makes a request on another goroutine; the recorder arrives
// on the channel when it is done.
func requestAsync(t *testing.T, api http.Handler, as person, method, path string, body any) <-chan *httptest.ResponseRecorder {
	done := make(chan *httptest.ResponseRecorder, 1)
	go func() { done <- call(t, api, as, method, path, body) }()
	return done
}

// A member removed while their list is being assigned to them does not
// keep it. Each ordering of the two transactions is forced in turn.
func TestAssigningRacesRemoval(t *testing.T) {
	t.Run("the removal goes first", func(t *testing.T) {
		// The removal stops, uncommitted, after taking the volunteer off
		// every list, until the assignment has started and is waiting.
		paused, release := make(chan struct{}), make(chan struct{})
		var volunteerID uuid.UUID
		api := newAPIWith(t, auth.Options{}, tenants.Options{}, func(ctx context.Context, _ pgx.Tx, userID uuid.UUID) error {
			if userID != volunteerID {
				return nil
			}
			close(paused)
			select {
			case <-release:
				return nil
			case <-ctx.Done(): // the test failed and ended
				return ctx.Err()
			}
		})
		tm := newTeam(t, api)
		owner, staff, volunteer := tm.people["owner"], tm.people["staff"], tm.people["volunteer"]
		volunteerID = volunteer.id
		tenant := tm.tenant.Id
		list := makeList(t, api, staff, tenant, "Doors to knock", nil)

		removed := requestAsync(t, api, owner, http.MethodDelete, memberPath(tenant, tm.ids["volunteer"]), nil)
		<-paused
		// The volunteer is still an active member to anyone who looks
		// without waiting: the removal has not committed.
		assigned := requestAsync(t, api, staff, http.MethodPut, listPath(tenant, list.Id)+"/assignees",
			map[string]any{"user_ids": []uuid.UUID{volunteer.id}, "version": 1})
		// It must wait for the removal. (Without the hold on the team it
		// does not: it saves the assignment, which the removal, already
		// past taking the volunteer off their lists, leaves behind.)
		early := waitForLockWaitsOr(t, 1, assigned)
		close(release)
		requireStatus(t, <-removed, http.StatusNoContent)
		if early == nil {
			early = <-assigned
		}

		if got := getList(t, api, staff, tenant, list.Id); len(got.Assignees) != 0 || got.AssigneesVersion != 1 {
			t.Errorf("list = %+v, version %d; want no assignees, version 1", got.Assignees, got.AssigneesVersion)
		}
		requireError(t, early, http.StatusUnprocessableEntity, apierror.ValidationFailed)
	})

	t.Run("the assignment goes first", func(t *testing.T) {
		api := newAPI(t, auth.Options{})
		tm := newTeam(t, api)
		owner, staff, volunteer := tm.people["owner"], tm.people["staff"], tm.people["volunteer"]
		tenant := tm.tenant.Id
		list := makeList(t, api, staff, tenant, "Doors to knock", nil)

		// Hold the list's row, so the assignment stops, once it has
		// checked the team, at locking the list.
		locked, unlock, held := make(chan struct{}), make(chan struct{}), make(chan error, 1)
		go func() {
			held <- database.WithTenant(t.Context(), db.App, tenant, staff.id, func(tx pgx.Tx) error {
				if _, err := tx.Exec(t.Context(), "SELECT 1 FROM lists WHERE id = $1 FOR UPDATE", list.Id); err != nil {
					return err
				}
				close(locked)
				select {
				case <-unlock:
					return nil
				case <-t.Context().Done(): // the test failed and ended
					return t.Context().Err()
				}
			})
		}()
		<-locked

		assigned := requestAsync(t, api, staff, http.MethodPut, listPath(tenant, list.Id)+"/assignees",
			map[string]any{"user_ids": []uuid.UUID{volunteer.id}, "version": 1})
		waitForLockWaits(t, 1)
		// The removal waits for the assignment, which holds the team.
		removed := requestAsync(t, api, owner, http.MethodDelete, memberPath(tenant, tm.ids["volunteer"]), nil)
		waitForLockWaits(t, 2)
		close(unlock)
		if err := <-held; err != nil {
			t.Fatal(err)
		}

		rec := <-assigned
		requireStatus(t, rec, http.StatusOK)
		if got := decode[oapi.List](t, rec); len(got.Assignees) != 1 || got.AssigneesVersion != 2 {
			t.Errorf("assigned: %+v, version %d", got.Assignees, got.AssigneesVersion)
		}
		requireStatus(t, <-removed, http.StatusNoContent)
		if got := getList(t, api, staff, tenant, list.Id); len(got.Assignees) != 0 || got.AssigneesVersion != 3 {
			t.Errorf("list = %+v, version %d; want no assignees, version 3", got.Assignees, got.AssigneesVersion)
		}
	})
}
