package e2e

import (
	"net/http"
	"net/http/httptest"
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

func activitiesPath(tenantID, personID uuid.UUID) string {
	return personPath(tenantID, personID) + "/activities"
}

func activityPath(tenantID, activityID uuid.UUID) string {
	return "/v1/tenants/" + tenantID.String() + "/activities/" + activityID.String()
}

func logActivity(t *testing.T, api http.Handler, as person, tenantID, personID uuid.UUID, body map[string]any) oapi.Activity {
	t.Helper()
	rec := call(t, api, as, http.MethodPost, activitiesPath(tenantID, personID), body)
	requireStatus(t, rec, http.StatusCreated)
	return decode[oapi.Activity](t, rec)
}

// timelineOf follows every page of a person's timeline.
func timelineOf(t *testing.T, api http.Handler, as person, tenantID, personID uuid.UUID, query url.Values) []oapi.TimelineItem {
	t.Helper()
	var out []oapi.TimelineItem
	for range 100 {
		rec := call(t, api, as, http.MethodGet, personPath(tenantID, personID)+"/timeline?"+query.Encode(), nil)
		requireStatus(t, rec, http.StatusOK)
		page := decode[oapi.TimelinePage](t, rec)
		out = append(out, page.Data...)
		if page.Page.NextCursor == nil {
			return out
		}
		query.Set("cursor", *page.Page.NextCursor)
	}
	t.Fatal("the timeline does not end")
	return nil
}

func requireActivityField(t *testing.T, rec *httptest.ResponseRecorder, field string) {
	t.Helper()
	body := requireError(t, rec, http.StatusUnprocessableEntity, apierror.ValidationFailed)
	if body.Details == nil || len(*body.Details) != 1 || (*body.Details)[0].Field == nil || *(*body.Details)[0].Field != field {
		t.Errorf("details = %+v, want %s", body.Details, field)
	}
}

func TestActivities(t *testing.T) {
	api := newAPI(t, auth.Options{})
	tm := newTeam(t, api)
	owner, admin, staff, volunteer := tm.people["owner"], tm.people["admin"], tm.people["staff"], tm.people["volunteer"]
	tenant := tm.tenant.Id
	alex := addPerson(t, api, staff, tenant, map[string]any{"first_name": "Alex", "last_name": "Example"})
	path := activitiesPath(tenant, alex.Id)
	call1 := map[string]any{"kind": "call", "summary": "Asked about the community garden"}

	// Who may log one, and what is checked.
	requireError(t, call(t, api, volunteer, http.MethodPost, path, call1), http.StatusForbidden, apierror.PermissionDenied)
	requireError(t, call(t, api, staff, http.MethodPost, activitiesPath(tenant, uuid.New()), call1), http.StatusNotFound, apierror.NotFound)
	requireActivityField(t, call(t, api, staff, http.MethodPost, path, map[string]any{"kind": "call", "summary": "  "}), "summary")
	requireActivityField(t, call(t, api, staff, http.MethodPost, path, map[string]any{"kind": "call", "summary": "Two\nlines"}), "summary")
	requireActivityField(t, call(t, api, staff, http.MethodPost, path,
		map[string]any{"kind": "call", "summary": "Later", "occurred_at": time.Now().Add(time.Hour)}), "occurred_at")
	if rec := call(t, api, staff, http.MethodPost, path, map[string]any{"kind": "lunch", "summary": "x"}); rec.Code != http.StatusBadRequest && rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("an unknown kind = %d", rec.Code)
	}
	if rec := call(t, api, staff, http.MethodPost, path, map[string]any{"kind": "note", "summary": "x", "details": strings.Repeat("a", 10001)}); rec.Code != http.StatusBadRequest && rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("details too long = %d", rec.Code)
	}

	// Staff log a call two days ago; when is kept, now by default.
	twoDaysAgo := time.Now().Add(-48 * time.Hour).Truncate(time.Second).UTC()
	before := time.Now()
	mine := logActivity(t, api, staff, tenant, alex.Id, map[string]any{
		"kind": "call", "summary": "  Asked about the community garden ", "details": "Wants to volunteer\non Saturdays.", "occurred_at": twoDaysAgo,
	})
	if mine.Kind != oapi.ActivityKindCall || mine.Summary != "Asked about the community garden" || mine.Details != "Wants to volunteer\non Saturdays." ||
		!mine.OccurredAt.Equal(twoDaysAgo) || mine.PersonId != alex.Id || mine.RecordedBy == nil || mine.RecordedBy.Id != staff.id ||
		mine.RecordedBy.DisplayName != "Example staff" || !mine.Editable {
		t.Errorf("logged = %+v", mine)
	}
	theirs := logActivity(t, api, admin, tenant, alex.Id, map[string]any{"kind": "note", "summary": "Prefers French"})
	if theirs.OccurredAt.Before(before.Add(-time.Second)) || theirs.Details != "" {
		t.Errorf("a note without a time = %+v", theirs)
	}

	// Whoever logged one changes or deletes it; owners and admins any.
	rec := call(t, api, staff, http.MethodPatch, activityPath(tenant, mine.Id), map[string]any{"kind": "meeting"})
	requireStatus(t, rec, http.StatusOK)
	if got := decode[oapi.Activity](t, rec); got.Kind != oapi.ActivityKindMeeting || got.Summary != mine.Summary || !got.OccurredAt.Equal(twoDaysAgo) {
		t.Errorf("changed = %+v", got)
	}
	requireError(t, call(t, api, staff, http.MethodPatch, activityPath(tenant, theirs.Id), map[string]any{"summary": "Mine now"}),
		http.StatusForbidden, apierror.PermissionDenied)
	requireError(t, call(t, api, staff, http.MethodDelete, activityPath(tenant, theirs.Id), nil), http.StatusForbidden, apierror.PermissionDenied)
	requireError(t, call(t, api, volunteer, http.MethodPatch, activityPath(tenant, mine.Id), map[string]any{"summary": "x"}),
		http.StatusForbidden, apierror.PermissionDenied)
	requireActivityField(t, call(t, api, staff, http.MethodPatch, activityPath(tenant, mine.Id), map[string]any{"summary": ""}), "summary")
	rec = call(t, api, admin, http.MethodPatch, activityPath(tenant, mine.Id), map[string]any{"details": ""})
	requireStatus(t, rec, http.StatusOK)
	if got := decode[oapi.Activity](t, rec); got.Details != "" || got.RecordedBy == nil || got.RecordedBy.Id != staff.id || !got.Editable {
		t.Errorf("changed by an admin = %+v", got)
	}
	// What the caller may do is on each.
	items := timelineOf(t, api, staff, tenant, alex.Id, url.Values{"show": {"activities"}})
	if len(items) != 2 || items[0].Activity == nil || items[0].Activity.Id != theirs.Id || items[0].Activity.Editable ||
		items[1].Activity == nil || !items[1].Activity.Editable {
		t.Fatalf("staff's timeline = %+v", items)
	}

	requireStatus(t, call(t, api, owner, http.MethodDelete, activityPath(tenant, mine.Id), nil), http.StatusNoContent)
	requireError(t, call(t, api, owner, http.MethodDelete, activityPath(tenant, mine.Id), nil), http.StatusNotFound, apierror.NotFound)
	requireError(t, call(t, api, staff, http.MethodPatch, activityPath(tenant, mine.Id), map[string]any{"summary": "x"}), http.StatusNotFound, apierror.NotFound)
	if items := timelineOf(t, api, staff, tenant, alex.Id, url.Values{"show": {"activities"}}); len(items) != 1 || items[0].Id != theirs.Id {
		t.Errorf("after deleting, the timeline = %+v", items)
	}
	rec = call(t, api, owner, http.MethodGet, "/v1/tenants/"+tenant.String()+"/audit-events?limit=100", nil)
	requireStatus(t, rec, http.StatusOK)
	if !strings.Contains(rec.Body.String(), `"activity.deleted"`) || strings.Contains(rec.Body.String(), "community garden") {
		t.Error("the deletion is not in the audit log, or the log holds what the activity said")
	}

	// A deleted person's activities cannot be read or changed.
	requireStatus(t, call(t, api, staff, http.MethodDelete, personPath(tenant, alex.Id), nil), http.StatusNoContent)
	requireError(t, call(t, api, staff, http.MethodPost, path, call1), http.StatusNotFound, apierror.NotFound)
	requireError(t, call(t, api, admin, http.MethodPatch, activityPath(tenant, theirs.Id), map[string]any{"summary": "x"}), http.StatusNotFound, apierror.NotFound)
	requireError(t, call(t, api, staff, http.MethodGet, personPath(tenant, alex.Id)+"/timeline", nil), http.StatusNotFound, apierror.NotFound)
}

func TestPersonTimeline(t *testing.T) {
	api := newAPI(t, auth.Options{})
	box := startMailWorker(t)
	tm := newTeam(t, api)
	admin, staff, volunteer := tm.people["admin"], tm.people["staff"], tm.people["volunteer"]
	tenant := tm.tenant.Id
	alex := addPerson(t, api, staff, tenant, map[string]any{"first_name": "Alex", "last_name": "Example", "emails": []string{"alex@example.test"}})

	// Something of every kind.
	lastWeek := time.Now().Add(-7 * 24 * time.Hour).Truncate(time.Second).UTC()
	recordConsent(t, api, staff, tenant, alex.Id, map[string]any{"channel": "email", "status": "opted_in", "source": "in_person", "occurred_at": lastWeek})
	logActivity(t, api, staff, tenant, alex.Id, map[string]any{"kind": "visit", "summary": "Came to the office", "occurred_at": lastWeek.Add(time.Hour)})
	c := openCase(t, api, staff, tenant, map[string]any{"person_id": alex.Id, "summary": "Passport renewal"})
	changeCase(t, api, staff, tenant, c.Id, map[string]any{"status": "closed"})
	changeCase(t, api, staff, tenant, c.Id, map[string]any{"status": "open"})
	putMailSettings(t, api, admin, tenant)
	m := createMailing(t, api, staff, tenant, map[string]any{
		"name": "Spring newsletter", "require_opt_in": true, "en": map[string]any{"subject": "Spring", "body": "Hello."},
	})
	sendMailing(t, api, admin, tenant, m.Id)
	waitForMailing(t, api, staff, tenant, m.Id)
	box.only(t, "alex@example.test")
	page := connectSocial(t, api, admin, tenant, "code-"+uuid.NewString()).Connected[0]
	writer := participantID()
	requireStatus(t, postWebhook(t, api, "page", page.ExternalId, metaSecret,
		metaMessage{from: writer, to: page.ExternalId, mid: "m_" + uuid.NewString(), text: "Hello"}), http.StatusOK)
	waitFor(t, "the conversation", func() bool {
		th := listThreads(t, api, staff, tenant, "")
		return len(th) == 1 && th[0].ParticipantName != nil
	})
	thread := threadWith(t, api, staff, tenant, nameOf(writer))
	requireStatus(t, call(t, api, staff, http.MethodPatch, threadPath(tenant, thread.Id), map[string]any{"person_id": alex.Id}), http.StatusOK)
	note := logActivity(t, api, admin, tenant, alex.Id, map[string]any{"kind": "note", "summary": "Thanked them"})

	all := timelineOf(t, api, staff, tenant, alex.Id, url.Values{})
	kinds := make([]oapi.TimelineItemKind, len(all))
	for i, it := range all {
		kinds[i] = it.Kind
		if i > 0 && it.At.After(all[i-1].At) {
			t.Errorf("item %d (%s) is newer than the one before", i, it.Kind)
		}
	}
	for _, want := range []oapi.TimelineItemKind{"activity", "case_opened", "case_closed", "case_reopened", "mailing_sent", "consent_changed", "conversation"} {
		if !slices.Contains(kinds, want) {
			t.Errorf("no %s in %v", want, kinds)
		}
	}
	if len(all) != 8 || all[len(all)-1].Kind != oapi.TimelineItemKindConsentChanged {
		t.Fatalf("timeline = %v", kinds)
	}
	for _, it := range all {
		switch it.Kind {
		case oapi.TimelineItemKindConsentChanged:
			if it.Consent == nil || it.Consent.Status != oapi.OptedIn || it.By == nil || it.By.Id != staff.id || !it.At.Equal(lastWeek) {
				t.Errorf("consent = %+v", it)
			}
		case oapi.TimelineItemKindCaseOpened, oapi.TimelineItemKindCaseClosed, oapi.TimelineItemKindCaseReopened:
			if it.Case == nil || it.Case.Id != c.Id || it.Case.Number != c.Number || it.Case.Summary != "Passport renewal" || it.By == nil || it.By.Id != staff.id {
				t.Errorf("case = %+v", it)
			}
		case oapi.TimelineItemKindMailingSent:
			if it.Mailing == nil || it.Mailing.Id != m.Id || it.Mailing.Name != "Spring newsletter" || it.By != nil {
				t.Errorf("mailing = %+v", it)
			}
		case oapi.TimelineItemKindConversation:
			if it.Conversation == nil || it.Conversation.Id != thread.Id || it.Conversation.AccountName != page.Name ||
				it.Conversation.Platform != oapi.Facebook {
				t.Errorf("conversation = %+v", it)
			}
		case oapi.TimelineItemKindActivity:
			if it.Activity == nil || it.By == nil || it.Activity.Id != it.Id {
				t.Errorf("activity = %+v", it)
			}
		}
	}

	// Page by page, in the same order, whatever the page size.
	for _, limit := range []string{"1", "2", "3"} {
		paged := timelineOf(t, api, staff, tenant, alex.Id, url.Values{"limit": {limit}})
		if !slices.EqualFunc(paged, all, func(a, b oapi.TimelineItem) bool { return a.Id == b.Id && a.Kind == b.Kind }) {
			t.Errorf("limit %s gives %d items in another order", limit, len(paged))
		}
	}
	// Only some kinds.
	if got := timelineOf(t, api, staff, tenant, alex.Id, url.Values{"show": {"cases", "consent"}}); len(got) != 4 {
		t.Errorf("cases and consent = %d items", len(got))
	}

	// What is checked.
	tl := personPath(tenant, alex.Id) + "/timeline"
	requireError(t, call(t, api, volunteer, http.MethodGet, tl, nil), http.StatusForbidden, apierror.PermissionDenied)
	requireError(t, call(t, api, staff, http.MethodGet, personPath(tenant, uuid.New())+"/timeline", nil), http.StatusNotFound, apierror.NotFound)
	requireError(t, call(t, api, staff, http.MethodGet, tl+"?cursor=bm90IGEgY3Vyc29y", nil), http.StatusBadRequest, apierror.InvalidCursor)
	requireError(t, call(t, api, staff, http.MethodGet, tl+"?limit=0", nil), http.StatusBadRequest, apierror.BadRequest)
	if rec := call(t, api, staff, http.MethodGet, tl+"?show=everything", nil); rec.Code != http.StatusBadRequest {
		t.Errorf("an unknown kind = %d", rec.Code)
	}
	// A cursor from one person's timeline is no use on another's.
	rec := call(t, api, staff, http.MethodGet, tl+"?limit=1", nil)
	requireStatus(t, rec, http.StatusOK)
	cursor := *decode[oapi.TimelinePage](t, rec).Page.NextCursor
	sam := addPerson(t, api, staff, tenant, map[string]any{"first_name": "Sam"})
	requireError(t, call(t, api, staff, http.MethodGet, personPath(tenant, sam.Id)+"/timeline?cursor="+cursor, nil),
		http.StatusBadRequest, apierror.InvalidCursor)

	// Merging brings the duplicate's activities along.
	dup := addPerson(t, api, staff, tenant, map[string]any{"first_name": "Alex", "last_name": "Example"})
	moved := logActivity(t, api, staff, tenant, dup.Id, map[string]any{"kind": "letter", "summary": "Sent a letter"})
	requireStatus(t, call(t, api, staff, http.MethodPost, personPath(tenant, alex.Id)+"/merge", map[string]any{"duplicate_id": dup.Id}), http.StatusOK)
	after := timelineOf(t, api, staff, tenant, alex.Id, url.Values{"show": {"activities"}})
	if len(after) != 3 || !slices.ContainsFunc(after, func(it oapi.TimelineItem) bool { return it.Id == moved.Id }) ||
		after[0].Id != moved.Id || after[1].Id != note.Id {
		t.Errorf("after merging = %+v", after)
	}

	// Another tenant sees none of it.
	outsider := newPlatformAdmin(t, api)
	other := createTenant(t, api, outsider, "Example Campaign")
	requireError(t, call(t, api, outsider, http.MethodGet, tl, nil), http.StatusNotFound, apierror.NotFound)
	requireError(t, call(t, api, outsider, http.MethodGet, personPath(other.Id, alex.Id)+"/timeline", nil), http.StatusNotFound, apierror.NotFound)
	requireError(t, call(t, api, outsider, http.MethodPost, activitiesPath(other.Id, alex.Id), map[string]any{"kind": "call", "summary": "x"}),
		http.StatusNotFound, apierror.NotFound)
	for _, method := range []string{http.MethodPatch, http.MethodDelete} {
		requireError(t, call(t, api, outsider, method, activityPath(other.Id, note.Id), map[string]any{"summary": "x"}), http.StatusNotFound, apierror.NotFound)
		requireError(t, call(t, api, outsider, method, activityPath(tenant, note.Id), map[string]any{"summary": "x"}), http.StatusNotFound, apierror.NotFound)
	}
}
