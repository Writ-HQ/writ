package e2e

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Writ-HQ/writ/api/internal/apierror"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/oapi"
)

func skillsPath(tenantID uuid.UUID) string {
	return "/v1/tenants/" + tenantID.String() + "/volunteer-skills"
}

func shiftsPath(tenantID uuid.UUID) string {
	return "/v1/tenants/" + tenantID.String() + "/shifts"
}

func shiftPath(tenantID, id uuid.UUID) string {
	return shiftsPath(tenantID) + "/" + id.String()
}

func hoursPath(tenantID uuid.UUID) string {
	return "/v1/tenants/" + tenantID.String() + "/volunteer-hours"
}

func addSkill(t *testing.T, api http.Handler, as person, tenantID uuid.UUID, body map[string]any) oapi.VolunteerSkill {
	t.Helper()
	rec := call(t, api, as, http.MethodPost, skillsPath(tenantID), body)
	requireStatus(t, rec, http.StatusCreated)
	return decode[oapi.VolunteerSkill](t, rec)
}

// shiftBody is a shift from start, lasting hours, with spots places.
func shiftBody(title string, start time.Time, hours, spots int) map[string]any {
	return map[string]any{
		"title_en": title, "starts_at": start.Format(time.RFC3339), "ends_at": start.Add(time.Duration(hours) * time.Hour).Format(time.RFC3339),
		"spots": spots, "place": "Example Hall",
	}
}

func addShift(t *testing.T, api http.Handler, as person, tenantID uuid.UUID, body map[string]any) oapi.Shift {
	t.Helper()
	rec := call(t, api, as, http.MethodPost, shiftsPath(tenantID), body)
	requireStatus(t, rec, http.StatusCreated)
	return decode[oapi.Shift](t, rec)
}

func getShift(t *testing.T, api http.Handler, as person, tenantID, id uuid.UUID) oapi.Shift {
	t.Helper()
	rec := call(t, api, as, http.MethodGet, shiftPath(tenantID, id), nil)
	requireStatus(t, rec, http.StatusOK)
	return decode[oapi.Shift](t, rec)
}

func signUpPerson(t *testing.T, api http.Handler, as person, tenantID, shiftID, personID uuid.UUID) oapi.ShiftSignup {
	t.Helper()
	rec := call(t, api, as, http.MethodPost, shiftPath(tenantID, shiftID)+"/signups", map[string]any{"person_id": personID})
	requireStatus(t, rec, http.StatusCreated)
	return decode[oapi.ShiftSignup](t, rec)
}

func shiftSignups(t *testing.T, api http.Handler, as person, tenantID, shiftID uuid.UUID) []oapi.ShiftSignup {
	t.Helper()
	rec := call(t, api, as, http.MethodGet, shiftPath(tenantID, shiftID)+"/signups", nil)
	requireStatus(t, rec, http.StatusOK)
	return decode[oapi.ShiftSignupList](t, rec).Data
}

func volunteering(t *testing.T, api http.Handler, as person, tenantID, personID uuid.UUID) oapi.Volunteering {
	t.Helper()
	rec := call(t, api, as, http.MethodGet, personPath(tenantID, personID)+"/volunteering", nil)
	requireStatus(t, rec, http.StatusOK)
	return decode[oapi.Volunteering](t, rec)
}

func personHours(t *testing.T, api http.Handler, as person, tenantID, personID uuid.UUID, query string) oapi.VolunteerHoursPage {
	t.Helper()
	rec := call(t, api, as, http.MethodGet, personPath(tenantID, personID)+"/volunteer-hours"+query, nil)
	requireStatus(t, rec, http.StatusOK)
	return decode[oapi.VolunteerHoursPage](t, rec)
}

func TestShifts(t *testing.T) {
	api := newAPI(t, auth.Options{})
	now := time.Now().UTC().Truncate(time.Minute)

	// An office has no shifts: the operations are not there.
	office := newTeam(t, api)
	for _, path := range []string{skillsPath(office.tenant.Id), shiftsPath(office.tenant.Id)} {
		requireError(t, call(t, api, office.people["owner"], http.MethodGet, path, nil), http.StatusNotFound, apierror.NotFound)
	}

	tm := newTeamOfKind(t, api, "Example Food Bank", oapi.TenantKindCharity)
	owner, admin, staff, volunteer := tm.people["owner"], tm.people["admin"], tm.people["staff"], tm.people["volunteer"]
	tenant := tm.tenant.Id

	// Skills: owners and admins name them; everyone on the team but
	// volunteers reads them.
	requireError(t, call(t, api, volunteer, http.MethodGet, skillsPath(tenant), nil), http.StatusForbidden, apierror.PermissionDenied)
	requireError(t, call(t, api, staff, http.MethodPost, skillsPath(tenant), map[string]any{"name_en": "Driving"}), http.StatusForbidden, apierror.PermissionDenied)
	requireError(t, call(t, api, admin, http.MethodPost, skillsPath(tenant), map[string]any{"name_en": " "}), http.StatusUnprocessableEntity, apierror.ValidationFailed)
	aid := addSkill(t, api, admin, tenant, map[string]any{"name_en": " First aid ", "name_fr": "Premiers soins"})
	driving := addSkill(t, api, owner, tenant, map[string]any{"name_en": "Driving"})
	if aid.NameEn == nil || *aid.NameEn != "First aid" || aid.Archived {
		t.Errorf("aid = %+v", aid)
	}
	rec := call(t, api, owner, http.MethodPut, skillsPath(tenant)+"/"+driving.Id.String(), map[string]any{"name_en": "Driving", "archived": true})
	requireStatus(t, rec, http.StatusOK)
	if got := decode[oapi.VolunteerSkill](t, rec); !got.Archived {
		t.Errorf("archived = %+v", got)
	}
	rec = call(t, api, staff, http.MethodGet, skillsPath(tenant), nil)
	requireStatus(t, rec, http.StatusOK)
	if got := decode[oapi.VolunteerSkillList](t, rec).Data; len(got) != 2 {
		t.Errorf("skills = %+v", got)
	}

	// Shifts: staff add them; what is checked.
	requireError(t, call(t, api, volunteer, http.MethodPost, shiftsPath(tenant), shiftBody("x", now, 2, 1)), http.StatusForbidden, apierror.PermissionDenied)
	for field, body := range map[string]map[string]any{
		"title_en":  with(shiftBody("x", now, 2, 1), map[string]any{"title_en": " "}),
		"ends_at":   shiftBody("x", now, 25, 1),
		"spots":     shiftBody("x", now, 2, 0),
		"skill_ids": with(shiftBody("x", now, 2, 1), map[string]any{"skill_ids": []uuid.UUID{driving.Id}}),
	} {
		got := requireError(t, call(t, api, staff, http.MethodPost, shiftsPath(tenant), body), http.StatusUnprocessableEntity, apierror.ValidationFailed)
		if got.Details == nil || (*got.Details)[0].Field == nil || *(*got.Details)[0].Field != field {
			t.Errorf("%s: details = %+v", field, got.Details)
		}
	}
	// Started an hour ago, for three hours; and one tomorrow with one place.
	sorting := addShift(t, api, staff, tenant, with(shiftBody("Sorting donations", now.Add(-time.Hour), 3, 3), map[string]any{
		"title_fr": "Tri des dons", "skill_ids": []uuid.UUID{aid.Id},
	}))
	if sorting.Spots != 3 || sorting.Taken != 0 || !slices.Equal(sorting.SkillIds, []uuid.UUID{aid.Id}) || sorting.Public ||
		!regexp.MustCompile(`^[a-z0-9]{12}$`).MatchString(sorting.PublicKey) {
		t.Errorf("sorting = %+v", sorting)
	}
	driver := addShift(t, api, staff, tenant, shiftBody("Deliveries", now.Add(24*time.Hour), 2, 1))
	over := addShift(t, api, staff, tenant, shiftBody("Last week", now.Add(-7*24*time.Hour), 2, 5))

	rec = call(t, api, staff, http.MethodGet, shiftsPath(tenant)+"?limit=1", nil)
	requireStatus(t, rec, http.StatusOK)
	first := decode[oapi.ShiftPage](t, rec)
	if len(first.Data) != 1 || first.Data[0].Id != sorting.Id || first.Page.NextCursor == nil {
		t.Fatalf("first page = %+v", first)
	}
	rec = call(t, api, staff, http.MethodGet, shiftsPath(tenant)+"?limit=1&cursor="+url.QueryEscape(*first.Page.NextCursor), nil)
	requireStatus(t, rec, http.StatusOK)
	if second := decode[oapi.ShiftPage](t, rec); len(second.Data) != 1 || second.Data[0].Id != driver.Id || second.Page.NextCursor != nil {
		t.Errorf("second page = %+v", second)
	}
	rec = call(t, api, staff, http.MethodGet, shiftsPath(tenant)+"?when=past", nil)
	requireStatus(t, rec, http.StatusOK)
	if past := decode[oapi.ShiftPage](t, rec).Data; len(past) != 1 || past[0].Id != over.Id {
		t.Errorf("past = %+v", past)
	}
	requireError(t, call(t, api, staff, http.MethodGet, shiftsPath(tenant)+"?cursor=nonsense", nil), http.StatusBadRequest, apierror.InvalidCursor)

	// Signing people up: once each, while there is a place, and not for
	// a shift that is over.
	alex := addPerson(t, api, staff, tenant, map[string]any{"first_name": "Alex", "last_name": "Example"})
	bea := addPerson(t, api, staff, tenant, map[string]any{"first_name": "Bea"})
	stranger := addPerson(t, api, office.people["staff"], office.tenant.Id, map[string]any{"first_name": "Jo"})
	requireError(t, call(t, api, volunteer, http.MethodPost, shiftPath(tenant, sorting.Id)+"/signups", map[string]any{"person_id": alex.Id}),
		http.StatusForbidden, apierror.PermissionDenied)
	requireError(t, call(t, api, staff, http.MethodPost, shiftPath(tenant, sorting.Id)+"/signups", map[string]any{"person_id": stranger.Id}),
		http.StatusUnprocessableEntity, apierror.ValidationFailed)
	sa := signUpPerson(t, api, staff, tenant, sorting.Id, alex.Id)
	if sa.Status != oapi.ShiftSignupStatusConfirmed || sa.Source != oapi.Team || sa.Person.FirstName != "Alex" ||
		sa.SignedUpBy == nil || sa.HoursId != nil {
		t.Errorf("alex's place = %+v", sa)
	}
	requireError(t, call(t, api, staff, http.MethodPost, shiftPath(tenant, sorting.Id)+"/signups", map[string]any{"person_id": alex.Id}),
		http.StatusConflict, apierror.Conflict)
	signUpPerson(t, api, staff, tenant, driver.Id, alex.Id)
	requireError(t, call(t, api, staff, http.MethodPost, shiftPath(tenant, driver.Id)+"/signups", map[string]any{"person_id": bea.Id}),
		http.StatusConflict, apierror.ShiftFull)
	requireError(t, call(t, api, staff, http.MethodPost, shiftPath(tenant, over.Id)+"/signups", map[string]any{"person_id": bea.Id}),
		http.StatusConflict, apierror.Conflict)
	// Spots cannot fall below the places taken.
	requireError(t, call(t, api, staff, http.MethodPut, shiftPath(tenant, driver.Id), shiftBody("Deliveries", now.Add(24*time.Hour), 2, 0)),
		http.StatusUnprocessableEntity, apierror.ValidationFailed)
	sb := signUpPerson(t, api, staff, tenant, sorting.Id, bea.Id)

	// Attended logs the shift's hours; a shift not yet started cannot be
	// attended; the minutes can be changed; no-show takes them away.
	driverPlace := shiftSignups(t, api, staff, tenant, driver.Id)[0]
	requireError(t, call(t, api, staff, http.MethodPatch, shiftPath(tenant, driver.Id)+"/signups/"+driverPlace.Id.String(), map[string]any{"status": "attended"}),
		http.StatusConflict, apierror.Conflict)
	rec = call(t, api, staff, http.MethodPatch, shiftPath(tenant, sorting.Id)+"/signups/"+sa.Id.String(), map[string]any{"status": "attended"})
	requireStatus(t, rec, http.StatusOK)
	sa = decode[oapi.ShiftSignup](t, rec)
	if sa.Status != oapi.ShiftSignupStatusAttended || sa.HoursId == nil || sa.Minutes == nil || *sa.Minutes != 180 || sa.StatusChangedBy == nil {
		t.Fatalf("attended = %+v", sa)
	}
	rec = call(t, api, staff, http.MethodPatch, hoursPath(tenant)+"/"+sa.HoursId.String(),
		map[string]any{"worked_on": torontoDay(t, now.Add(-time.Hour)), "minutes": 150})
	requireStatus(t, rec, http.StatusOK)
	if h := decode[oapi.VolunteerHours](t, rec); h.Minutes != 150 || h.ShiftId == nil || *h.ShiftId != sorting.Id || h.ShiftTitleEn == nil {
		t.Errorf("changed hours = %+v", h)
	}
	requireStatus(t, call(t, api, staff, http.MethodPatch, shiftPath(tenant, sorting.Id)+"/signups/"+sb.Id.String(), map[string]any{"status": "no_show"}), http.StatusOK)
	requireStatus(t, call(t, api, staff, http.MethodPatch, shiftPath(tenant, sorting.Id)+"/signups/"+sb.Id.String(), map[string]any{"status": "attended"}), http.StatusOK)
	rec = call(t, api, staff, http.MethodPatch, shiftPath(tenant, sorting.Id)+"/signups/"+sb.Id.String(), map[string]any{"status": "no_show"})
	requireStatus(t, rec, http.StatusOK)
	if got := decode[oapi.ShiftSignup](t, rec); got.HoursId != nil {
		t.Errorf("no-show still has hours: %+v", got)
	}
	if got := personHours(t, api, staff, tenant, bea.Id, ""); len(got.Data) != 0 {
		t.Errorf("bea's hours after no-show = %+v", got.Data)
	}
	if got := getShift(t, api, staff, tenant, sorting.Id); got.Taken != 2 {
		t.Errorf("taken = %d, want 2 (attended and no-show)", got.Taken)
	}

	// A cancelled place taken up again, as attended or a no-show too,
	// needs a free place and the person not on the shift since.
	chris := addPerson(t, api, staff, tenant, map[string]any{"first_name": "Chris"})
	dee := addPerson(t, api, staff, tenant, map[string]any{"first_name": "Dee"})
	sc := signUpPerson(t, api, staff, tenant, sorting.Id, chris.Id)
	signPath := func(id uuid.UUID) string { return shiftPath(tenant, sorting.Id) + "/signups/" + id.String() }
	requireStatus(t, call(t, api, staff, http.MethodPatch, signPath(sc.Id), map[string]any{"status": "cancelled"}), http.StatusOK)
	sd := signUpPerson(t, api, staff, tenant, sorting.Id, dee.Id)
	for _, status := range []string{"attended", "no_show", "confirmed"} {
		requireError(t, call(t, api, staff, http.MethodPatch, signPath(sc.Id), map[string]any{"status": status}), http.StatusConflict, apierror.ShiftFull)
	}
	requireStatus(t, call(t, api, staff, http.MethodPatch, signPath(sd.Id), map[string]any{"status": "cancelled"}), http.StatusOK)
	again := signUpPerson(t, api, staff, tenant, sorting.Id, chris.Id)
	requireError(t, call(t, api, staff, http.MethodPatch, signPath(sc.Id), map[string]any{"status": "attended"}), http.StatusConflict, apierror.Conflict)
	requireStatus(t, call(t, api, staff, http.MethodPatch, signPath(again.Id), map[string]any{"status": "cancelled"}), http.StatusOK)
	if got := getShift(t, api, staff, tenant, sorting.Id); got.Taken != 2 {
		t.Errorf("taken = %d, want 2", got.Taken)
	}

	// Changing a shift's times: hours from attended places, as logged,
	// follow; hours the team changed stay; and a shift with people marked
	// cannot move to start later than now.
	evening := addShift(t, api, staff, tenant, shiftBody("Evening meal", now.Add(-time.Hour), 2, 5))
	se := signUpPerson(t, api, staff, tenant, evening.Id, chris.Id)
	rec = call(t, api, staff, http.MethodPatch, shiftPath(tenant, evening.Id)+"/signups/"+se.Id.String(), map[string]any{"status": "attended"})
	requireStatus(t, rec, http.StatusOK)
	if got := decode[oapi.ShiftSignup](t, rec); got.Minutes == nil || *got.Minutes != 120 {
		t.Fatalf("evening = %+v", got)
	}
	requireStatus(t, call(t, api, staff, http.MethodPut, shiftPath(tenant, evening.Id), shiftBody("Evening meal", now.Add(-time.Hour), 3, 5)), http.StatusOK)
	if got := shiftSignups(t, api, staff, tenant, evening.Id); got[0].Minutes == nil || *got[0].Minutes != 180 {
		t.Errorf("hours after the shift grew = %+v", got[0].Minutes)
	}
	requireStatus(t, call(t, api, staff, http.MethodPut, shiftPath(tenant, sorting.Id),
		with(shiftBody("Sorting donations", now.Add(-time.Hour), 4, 3), map[string]any{"title_fr": "Tri des dons", "skill_ids": []uuid.UUID{aid.Id}})), http.StatusOK)
	if got := shiftSignups(t, api, staff, tenant, sorting.Id); got[0].Id != sa.Id || got[0].Minutes == nil || *got[0].Minutes != 150 {
		t.Errorf("hours the team changed moved: %+v", got[0])
	}
	requireError(t, call(t, api, staff, http.MethodPut, shiftPath(tenant, evening.Id), shiftBody("Evening meal", now.Add(time.Hour), 2, 5)),
		http.StatusConflict, apierror.Conflict)

	// Hours logged by hand; not in the future.
	requireError(t, call(t, api, staff, http.MethodPost, hoursPath(tenant), map[string]any{
		"person_id": alex.Id, "worked_on": now.AddDate(0, 0, 2).Format(time.DateOnly), "minutes": 60,
	}), http.StatusUnprocessableEntity, apierror.ValidationFailed)
	rec = call(t, api, staff, http.MethodPost, hoursPath(tenant), map[string]any{
		"person_id": alex.Id, "worked_on": now.AddDate(0, 0, -3).Format(time.DateOnly), "minutes": 45, "note": "Phoned volunteers",
	})
	requireStatus(t, rec, http.StatusCreated)
	byHand := decode[oapi.VolunteerHours](t, rec)
	if byHand.ShiftId != nil || byHand.Note != "Phoned volunteers" || byHand.RecordedBy == nil {
		t.Errorf("by hand = %+v", byHand)
	}
	page := personHours(t, api, staff, tenant, alex.Id, "?limit=1")
	if len(page.Data) != 1 || page.Data[0].Id != *sa.HoursId || page.Page.NextCursor == nil {
		t.Fatalf("hours page = %+v", page)
	}
	if next := personHours(t, api, staff, tenant, alex.Id, "?limit=1&cursor="+url.QueryEscape(*page.Page.NextCursor)); len(next.Data) != 1 || next.Data[0].Id != byHand.Id {
		t.Errorf("next hours page = %+v", next)
	}

	// Volunteering: skills from the list (an archived one only if already
	// held), availability, hours in all, and the shifts coming up.
	requireError(t, call(t, api, staff, http.MethodPut, personPath(tenant, alex.Id)+"/volunteering",
		map[string]any{"skill_ids": []uuid.UUID{driving.Id}, "availability": []string{}}), http.StatusUnprocessableEntity, apierror.ValidationFailed)
	requireError(t, call(t, api, staff, http.MethodPut, personPath(tenant, alex.Id)+"/volunteering",
		map[string]any{"skill_ids": []uuid.UUID{}, "availability": []string{"mon_night"}}), http.StatusUnprocessableEntity, apierror.ValidationFailed)
	rec = call(t, api, staff, http.MethodPut, personPath(tenant, alex.Id)+"/volunteering",
		map[string]any{"skill_ids": []uuid.UUID{aid.Id}, "availability": []string{"sat_morning", "mon_evening"}})
	requireStatus(t, rec, http.StatusOK)
	v := volunteering(t, api, staff, tenant, alex.Id)
	if !slices.Equal(v.SkillIds, []uuid.UUID{aid.Id}) || len(v.Availability) != 2 || v.Availability[0] != "mon_evening" || v.Minutes != 195 ||
		len(v.Upcoming) != 1 || v.Upcoming[0].ShiftId != driver.Id {
		t.Errorf("volunteering = %+v", v)
	}
	requireError(t, call(t, api, volunteer, http.MethodGet, personPath(tenant, alex.Id)+"/volunteering", nil), http.StatusForbidden, apierror.PermissionDenied)

	// Cancelling frees the place, and the person may be signed up again.
	requireStatus(t, call(t, api, staff, http.MethodPatch, shiftPath(tenant, driver.Id)+"/signups/"+driverPlace.Id.String(), map[string]any{"status": "cancelled"}), http.StatusOK)
	signUpPerson(t, api, staff, tenant, driver.Id, bea.Id)
	requireError(t, call(t, api, staff, http.MethodPatch, shiftPath(tenant, driver.Id)+"/signups/"+driverPlace.Id.String(), map[string]any{"status": "confirmed"}),
		http.StatusConflict, apierror.ShiftFull)

	// Deleting hours and shifts: staff delete hours, only owners and
	// admins delete shifts.
	requireStatus(t, call(t, api, staff, http.MethodDelete, hoursPath(tenant)+"/"+byHand.Id.String(), nil), http.StatusNoContent)
	if got := volunteering(t, api, staff, tenant, alex.Id); got.Minutes != 150 {
		t.Errorf("minutes after deleting = %d, want 150", got.Minutes)
	}
	requireError(t, call(t, api, staff, http.MethodDelete, shiftPath(tenant, over.Id), nil), http.StatusForbidden, apierror.PermissionDenied)
	requireStatus(t, call(t, api, admin, http.MethodDelete, shiftPath(tenant, over.Id), nil), http.StatusNoContent)
	requireError(t, call(t, api, staff, http.MethodGet, shiftPath(tenant, over.Id), nil), http.StatusNotFound, apierror.NotFound)

	// Another workspace sees none of it.
	other := newTeamOfKind(t, api, "Example Shelter", oapi.TenantKindCharity)
	requireError(t, call(t, api, other.people["owner"], http.MethodGet, shiftPath(other.tenant.Id, sorting.Id), nil), http.StatusNotFound, apierror.NotFound)
	requireError(t, call(t, api, other.people["owner"], http.MethodGet, shiftPath(tenant, sorting.Id), nil), http.StatusNotFound, apierror.NotFound)

	actions := strings.Join(auditActions(t, tenant, owner), "\n")
	for _, want := range []string{"volunteer_skill.created", "volunteer_skill.updated", "shift.created", "shift.deleted", "shift_signup.created",
		"shift_signup.status_changed", "volunteer_hours.recorded", "volunteer_hours.updated", "volunteer_hours.deleted", "volunteer_profile.updated"} {
		if !strings.Contains(actions, want+" by ") {
			t.Errorf("no %s in the audit log", want)
		}
	}
}

var shiftConfirmLink = regexp.MustCompile(`https://app\.example\.test/(en|fr)/volunteer/confirm\?token=([A-Za-z0-9_-]+)`)

func publicShift(t *testing.T, api http.Handler, key string) *httptest.ResponseRecorder {
	t.Helper()
	return call(t, api, person{}, http.MethodGet, "/v1/volunteer-shift?"+url.Values{"key": {key}}.Encode(), nil)
}

func askForPlace(t *testing.T, api http.Handler, key string, body map[string]any) *httptest.ResponseRecorder {
	t.Helper()
	return call(t, api, person{}, http.MethodPost, "/v1/volunteer-shift/signup?"+url.Values{"key": {key}}.Encode(), body)
}

func confirmPlace(t *testing.T, api http.Handler, method, token string) *httptest.ResponseRecorder {
	t.Helper()
	return call(t, api, person{}, method, "/v1/volunteer-shift/confirm?"+url.Values{"token": {token}}.Encode(), nil)
}

func TestSigningUpForAShift(t *testing.T) {
	api := newAPI(t, auth.Options{})
	box := startMailWorker(t)
	tm := newTeamOfKind(t, api, "Example Food Bank", oapi.TenantKindCharity)
	admin, staff := tm.people["admin"], tm.people["staff"]
	tenant := tm.tenant.Id
	start := time.Now().UTC().Truncate(time.Minute).Add(48 * time.Hour)
	shift := addShift(t, api, staff, tenant, with(shiftBody("Sorting donations", start, 3, 2), map[string]any{
		"title_fr": "Tri des dons", "description_en": "Bring gloves.", "public": true,
	}))
	hidden := addShift(t, api, staff, tenant, shiftBody("Team only", start, 3, 2))

	// Without mail settings, there is no page: no one could confirm.
	requireStatus(t, publicShift(t, api, shift.PublicKey), http.StatusNotFound)
	putMailSettings(t, api, admin, tenant)

	rec := call(t, api, person{}, http.MethodGet, "/v1/volunteer-shift?"+url.Values{"key": {shift.PublicKey}}.Encode(), nil)
	requireStatus(t, rec, http.StatusOK)
	page := decode[oapi.PublicShift](t, rec)
	if page.TitleFr == nil || *page.TitleFr != "Tri des dons" || page.PlacesLeft != 2 || page.TimeZone != "America/Toronto" ||
		page.Organisation.Name != "Example Office" || page.DescriptionEn != "Bring gloves." {
		t.Errorf("page = %+v", page)
	}
	if strings.Contains(rec.Body.String(), shift.Id.String()) {
		t.Errorf("the page shows the shift's id: %s", rec.Body.String())
	}
	for _, key := range []string{hidden.PublicKey, "", "nonsense", "abcdefghjkmn"} {
		requireStatus(t, publicShift(t, api, key), http.StatusNotFound)
	}

	lea := map[string]any{"first_name": "Léa", "last_name": "Tremblay", "email": "lea.tremblay@example.test", "language": "fr"}
	for field, change := range map[string]map[string]any{
		"email":      {"email": "lea.tremblay"},
		"first_name": {"first_name": " "},
		"language":   {"language": "de"},
	} {
		rec := call(t, api, person{}, http.MethodPost, "/v1/volunteer-shift/signup?"+url.Values{"key": {shift.PublicKey}}.Encode(), with(lea, change))
		body := requireError(t, rec, http.StatusUnprocessableEntity, apierror.ValidationFailed)
		if body.Details == nil || (*body.Details)[0].Field == nil || *(*body.Details)[0].Field != field {
			t.Errorf("%s: details = %+v", field, body.Details)
		}
	}

	// Asking holds a place and sends a link; no one is added yet.
	requireStatus(t, askForPlace(t, api, shift.PublicKey, lea), http.StatusAccepted)
	mail := waitForMail(t, box, "lea.tremblay@example.test", 1)[0]
	m := shiftConfirmLink.FindStringSubmatch(mail.Text)
	if m == nil || m[1] != "fr" || mail.Subject != "Confirmez votre place : Tri des dons" || strings.Contains(mail.Text, "Léa") {
		t.Fatalf("message = %+v", mail)
	}
	token := m[2]
	if got := getShift(t, api, staff, tenant, shift.Id); got.Taken != 1 || len(shiftSignups(t, api, staff, tenant, shift.Id)) != 0 {
		t.Errorf("after asking: taken %d, sign-ups %d", got.Taken, len(shiftSignups(t, api, staff, tenant, shift.Id)))
	}
	if got := findPeople(t, api, staff, tenant, "Léa"); len(got) != 0 {
		t.Errorf("added before confirming: %+v", got)
	}
	// Asking again within a day, or as a program, sends nothing more.
	requireStatus(t, askForPlace(t, api, shift.PublicKey, with(lea, map[string]any{"email": "LEA.Tremblay@example.test"})), http.StatusAccepted)
	requireStatus(t, askForPlace(t, api, shift.PublicKey, with(lea, map[string]any{"email": "bot@example.test", "website": "https://spam.example.test"})), http.StatusAccepted)

	// A second person, who wants the workspace's email, takes the last
	// place; a third is told the shift is full.
	sam := map[string]any{"first_name": "Sam", "email": "sam@example.test", "language": "en", "keep_informed": true}
	requireStatus(t, askForPlace(t, api, shift.PublicKey, sam), http.StatusAccepted)
	rec = call(t, api, person{}, http.MethodPost, "/v1/volunteer-shift/signup?"+url.Values{"key": {shift.PublicKey}}.Encode(),
		map[string]any{"first_name": "Kim", "email": "kim@example.test", "language": "en"})
	requireError(t, rec, http.StatusConflict, apierror.ShiftFull)
	if got := getShift(t, api, staff, tenant, shift.Id); got.Taken != 2 {
		t.Errorf("taken = %d, want 2", got.Taken)
	}

	// Reading the link changes nothing; confirming adds Léa without
	// consent, as she did not tick the box.
	rec = call(t, api, person{}, http.MethodGet, "/v1/volunteer-shift/confirm?"+url.Values{"token": {token}}.Encode(), nil)
	requireStatus(t, rec, http.StatusOK)
	if c := decode[oapi.ShiftSignupConfirmation](t, rec); c.Confirmed || c.Title != "Tri des dons" || c.Language != "fr" || c.OrganisationName != "Example Office" {
		t.Errorf("confirmation = %+v", c)
	}
	if got := findPeople(t, api, staff, tenant, "Léa"); len(got) != 0 {
		t.Errorf("added by reading the link: %+v", got)
	}
	rec = call(t, api, person{}, http.MethodPost, "/v1/volunteer-shift/confirm?"+url.Values{"token": {token}}.Encode(), nil)
	requireStatus(t, rec, http.StatusOK)
	if c := decode[oapi.ShiftSignupConfirmation](t, rec); !c.Confirmed {
		t.Errorf("confirmation = %+v", c)
	}
	found := findPeople(t, api, staff, tenant, "Léa")
	if len(found) != 1 {
		t.Fatalf("%d people named Léa", len(found))
	}
	p := getPerson(t, api, staff, tenant, found[0].Id)
	if p.Language != "fr" || !slices.Equal(p.Emails, []string{"lea.tremblay@example.test"}) || p.Consent.Email == oapi.OptedIn {
		t.Errorf("léa = %+v", p)
	}
	if history := consentHistory(t, api, staff, tenant, p.Id, "50"); len(history) != 0 {
		t.Errorf("consent recorded without the box ticked: %+v", history)
	}
	signups := shiftSignups(t, api, staff, tenant, shift.Id)
	if len(signups) != 1 || signups[0].Person.Id != p.Id || signups[0].Source != oapi.Public || signups[0].Status != oapi.ShiftSignupStatusConfirmed {
		t.Errorf("sign-ups = %+v", signups)
	}
	requireStatus(t, confirmPlace(t, api, http.MethodPost, token), http.StatusOK)
	if got := shiftSignups(t, api, staff, tenant, shift.Id); len(got) != 1 {
		t.Errorf("%d sign-ups after following the link twice", len(got))
	}

	// Sam ticked the box: consent is recorded. An existing person with
	// the address is used, not a new one.
	existing := addPerson(t, api, staff, tenant, map[string]any{"first_name": "Samuel", "emails": []string{"sam@example.test"}})
	samMail := waitForMail(t, box, "sam@example.test", 1)[0]
	sm := shiftConfirmLink.FindStringSubmatch(samMail.Text)
	if sm == nil || sm[1] != "en" || samMail.Subject != "Confirm your place: Sorting donations" {
		t.Fatalf("sam's message = %+v", samMail)
	}
	requireStatus(t, confirmPlace(t, api, http.MethodPost, sm[2]), http.StatusOK)
	if got := findPeople(t, api, staff, tenant, "Sam"); len(got) != 0 {
		t.Errorf("a second Sam was added: %+v", got)
	}
	if history := consentHistory(t, api, staff, tenant, existing.Id, "50"); len(history) != 1 || history[0].Source != oapi.ConsentSourceVolunteerShift {
		t.Errorf("sam's consent = %+v", history)
	}
	if got := shiftSignups(t, api, staff, tenant, shift.Id); len(got) != 2 {
		t.Errorf("sign-ups = %+v", got)
	}

	// Links that are not Writ's, or whose hold ran out, find nothing.
	for _, bad := range []string{"", "nonsense", strings.Repeat("A", 43)} {
		requireStatus(t, confirmPlace(t, api, http.MethodGet, bad), http.StatusNotFound)
	}
	other := addShift(t, api, staff, tenant, with(shiftBody("Another day", start.Add(24*time.Hour), 2, 5), map[string]any{"public": true}))
	requireStatus(t, askForPlace(t, api, other.PublicKey, map[string]any{"first_name": "Ola", "email": "ola@example.test", "language": "en"}), http.StatusAccepted)
	om := shiftConfirmLink.FindStringSubmatch(waitForMail(t, box, "ola@example.test", 1)[0].Text)
	if _, err := db.Superuser.Exec(t.Context(), "UPDATE shift_signups SET held_until = now() - interval '1 minute' WHERE email = 'ola@example.test'"); err != nil {
		t.Fatal(err)
	}
	requireStatus(t, confirmPlace(t, api, http.MethodPost, om[2]), http.StatusNotFound)
	if got := getShift(t, api, staff, tenant, other.Id); got.Taken != 0 {
		t.Errorf("a hold that ran out still takes a place: %d", got.Taken)
	}
	// A link followed once its shift is over confirms nothing.
	late := addShift(t, api, staff, tenant, with(shiftBody("Soon", start, 2, 5), map[string]any{"public": true}))
	requireStatus(t, askForPlace(t, api, late.PublicKey, map[string]any{"first_name": "Pat", "email": "pat@example.test", "language": "en"}), http.StatusAccepted)
	pm := shiftConfirmLink.FindStringSubmatch(waitForMail(t, box, "pat@example.test", 1)[0].Text)
	if _, err := db.Superuser.Exec(t.Context(), "UPDATE shifts SET starts_at = now() - interval '3 hours', ends_at = now() - interval '1 hour' WHERE id = $1", late.Id); err != nil {
		t.Fatal(err)
	}
	requireStatus(t, confirmPlace(t, api, http.MethodGet, pm[2]), http.StatusNotFound)
	requireStatus(t, confirmPlace(t, api, http.MethodPost, pm[2]), http.StatusNotFound)
	if got := findPeople(t, api, staff, tenant, "Pat"); len(got) != 0 {
		t.Errorf("added by a link to a shift that is over: %+v", got)
	}

	// An office's shift could not be made: the page is the nonprofit
	// pack's.
	office := newTeam(t, api)
	requireError(t, call(t, api, office.people["staff"], http.MethodPost, shiftsPath(office.tenant.Id), shiftBody("x", start, 1, 1)),
		http.StatusNotFound, apierror.NotFound)

	actions := strings.Join(auditActions(t, tenant, tm.people["owner"]), "\n")
	if strings.Count(actions, "shift_signup.confirmed") != 2 || strings.Contains(actions, "lea.tremblay") {
		t.Errorf("audit log = %s", actions)
	}
}

func TestMergingMovesShifts(t *testing.T) {
	api := newAPI(t, auth.Options{})
	tm := newTeamOfKind(t, api, "Example Food Bank", oapi.TenantKindCharity)
	admin, staff := tm.people["admin"], tm.people["staff"]
	tenant := tm.tenant.Id
	now := time.Now().UTC().Truncate(time.Minute)
	aid := addSkill(t, api, admin, tenant, map[string]any{"name_en": "First aid"})
	cooking := addSkill(t, api, admin, tenant, map[string]any{"name_en": "Cooking"})
	both := addShift(t, api, staff, tenant, shiftBody("Both on it", now.Add(-time.Hour), 3, 5))
	only := addShift(t, api, staff, tenant, shiftBody("The duplicate's", now.Add(24*time.Hour), 3, 5))

	keep := addPerson(t, api, staff, tenant, map[string]any{"first_name": "Alex"})
	dup := addPerson(t, api, staff, tenant, map[string]any{"first_name": "Alex", "last_name": "Again"})
	signUpPerson(t, api, staff, tenant, both.Id, keep.Id)
	dupOnBoth := signUpPerson(t, api, staff, tenant, both.Id, dup.Id)
	signUpPerson(t, api, staff, tenant, only.Id, dup.Id)
	requireStatus(t, call(t, api, staff, http.MethodPatch, shiftPath(tenant, both.Id)+"/signups/"+dupOnBoth.Id.String(), map[string]any{"status": "attended"}), http.StatusOK)
	requireStatus(t, call(t, api, staff, http.MethodPost, hoursPath(tenant), map[string]any{
		"person_id": dup.Id, "worked_on": now.AddDate(0, 0, -1).Format(time.DateOnly), "minutes": 30,
	}), http.StatusCreated)
	requireStatus(t, call(t, api, staff, http.MethodPut, personPath(tenant, keep.Id)+"/volunteering",
		map[string]any{"skill_ids": []uuid.UUID{aid.Id}, "availability": []string{"sat_morning"}}), http.StatusOK)
	requireStatus(t, call(t, api, staff, http.MethodPut, personPath(tenant, dup.Id)+"/volunteering",
		map[string]any{"skill_ids": []uuid.UUID{cooking.Id}, "availability": []string{"sun_evening"}}), http.StatusOK)

	requireStatus(t, call(t, api, staff, http.MethodPost, personPath(tenant, keep.Id)+"/merge", map[string]any{"duplicate_id": dup.Id}), http.StatusOK)

	// One place on the shift both were on: the one further along, the
	// duplicate's attended place with its hours, and the kept person's is
	// cancelled. Their place on the other moves over, as do the hours
	// given by hand and the skills and availability.
	var live []oapi.ShiftSignup
	cancelled := 0
	for _, s := range shiftSignups(t, api, staff, tenant, both.Id) {
		if s.Person.Id != keep.Id {
			t.Errorf("a place on %s is still %s's", both.Id, s.Person.Id)
		}
		if s.Status == oapi.ShiftSignupStatusCancelled {
			cancelled++
		} else {
			live = append(live, s)
		}
	}
	if len(live) != 1 || cancelled != 1 || live[0].Id != dupOnBoth.Id || live[0].Status != oapi.ShiftSignupStatusAttended || live[0].Minutes == nil {
		t.Errorf("on the shift both were on: %+v live, %d cancelled", live, cancelled)
	}
	if got := shiftSignups(t, api, staff, tenant, only.Id); len(got) != 1 || got[0].Person.Id != keep.Id {
		t.Errorf("the duplicate's shift = %+v", got)
	}
	v := volunteering(t, api, staff, tenant, keep.Id)
	if v.Minutes != 180+30 || len(v.Upcoming) != 1 || v.Upcoming[0].ShiftId != only.Id || len(v.SkillIds) != 2 || len(v.Availability) != 2 {
		t.Errorf("after merging = %+v", v)
	}
}

// torontoDay is the day at a time on the clock of a tenant made without a
// time zone, which hours are checked against; the UTC day runs ahead of
// it for four or five hours each night.
func torontoDay(t *testing.T, at time.Time) string {
	t.Helper()
	loc, err := time.LoadLocation("America/Toronto")
	if err != nil {
		t.Fatal(err)
	}
	return at.In(loc).Format(time.DateOnly)
}
