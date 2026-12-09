package e2e

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/riverqueue/river"

	"github.com/Writ-HQ/writ/api/internal/apierror"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/messaging"
	"github.com/Writ-HQ/writ/api/internal/oapi"
)

func scheduleMailing(t *testing.T, api http.Handler, as person, tenantID, mailingID uuid.UUID, at time.Time) oapi.Mailing {
	t.Helper()
	rec := call(t, api, as, http.MethodPost, mailingPath(tenantID, mailingID)+"/schedule", map[string]any{"send_at": at.Format(time.RFC3339Nano)})
	requireStatus(t, rec, http.StatusOK)
	return decode[oapi.Mailing](t, rec)
}

// runScheduled works a scheduled mailing's job now, as the worker would
// at its time, enqueueing the sending job as the API does.
func runScheduled(t *testing.T, tenantID uuid.UUID, m oapi.Mailing) {
	t.Helper()
	if m.ScheduledAt == nil || m.ScheduledBy == nil {
		t.Fatalf("not scheduled: %+v", m)
	}
	w := &messaging.ScheduledSendWorker{DB: db.App, Inserter: inserter(t)}
	args := messaging.ScheduledSendArgs{TenantID: tenantID, MailingID: m.Id, UserID: *m.ScheduledBy, At: *m.ScheduledAt}
	if err := w.Work(t.Context(), &river.Job[messaging.ScheduledSendArgs]{Args: args}); err != nil {
		t.Fatal(err)
	}
}

// scheduledJobs lists the times the mailing's scheduled jobs wait for.
func scheduledJobs(t *testing.T, mailingID uuid.UUID) []time.Time {
	t.Helper()
	rows, err := db.Superuser.Query(t.Context(),
		"SELECT scheduled_at FROM river.river_job WHERE kind = 'mailing.scheduled_send' AND args->>'mailing_id' = $1 ORDER BY id", mailingID.String())
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []time.Time
	for rows.Next() {
		var at time.Time
		if err := rows.Scan(&at); err != nil {
			t.Fatal(err)
		}
		out = append(out, at)
	}
	return out
}

// requireBadField checks a 422 that names one field.
func requireBadField(t *testing.T, rec *httptest.ResponseRecorder, field string) {
	t.Helper()
	body := requireError(t, rec, http.StatusUnprocessableEntity, apierror.ValidationFailed)
	if body.Details == nil || len(*body.Details) != 1 || (*body.Details)[0].Field == nil || *(*body.Details)[0].Field != field {
		t.Errorf("details = %+v, want %s", body.Details, field)
	}
}

func requireAudit(t *testing.T, tenantID uuid.UUID, as person, prefix, contains string) {
	t.Helper()
	for _, a := range auditActions(t, tenantID, as) {
		if strings.HasPrefix(a, prefix) && strings.Contains(a, contains) {
			return
		}
	}
	t.Errorf("no audit event %q with %q in %v", prefix, contains, auditActions(t, tenantID, as))
}

func TestScheduledMailings(t *testing.T) {
	api := newAPI(t, auth.Options{})
	tm := newTeam(t, api)
	owner, admin, staff := tm.people["owner"], tm.people["admin"], tm.people["staff"]
	tenant := tm.tenant.Id
	box := startMailWorker(t)
	addPerson(t, api, staff, tenant, map[string]any{"first_name": "Sam", "emails": []string{"sam@example.test"}})
	m := createMailing(t, api, staff, tenant, map[string]any{
		"name": "Notice", "require_opt_in": false, "en": map[string]any{"subject": "Notice", "body": "Body"},
	})
	path := mailingPath(tenant, m.Id)
	soon := time.Now().Add(time.Hour)
	at := map[string]any{"send_at": soon.Format(time.RFC3339)}

	// Owners and admins schedule, once the mail settings are set, a
	// mailing with text, for a time not too soon nor too far.
	requireError(t, call(t, api, staff, http.MethodPost, path+"/schedule", at), http.StatusForbidden, apierror.PermissionDenied)
	requireError(t, call(t, api, admin, http.MethodPost, path+"/schedule", at), http.StatusConflict, apierror.MailSettingsRequired)
	putMailSettings(t, api, admin, tenant)
	empty := createMailing(t, api, staff, tenant, map[string]any{"name": "Empty"})
	requireBadField(t, call(t, api, admin, http.MethodPost, mailingPath(tenant, empty.Id)+"/schedule", at), "en")
	for _, when := range []time.Time{time.Now().Add(-time.Hour), time.Now().Add(10 * time.Second), time.Now().Add(400 * 24 * time.Hour)} {
		requireBadField(t, call(t, api, admin, http.MethodPost, path+"/schedule", map[string]any{"send_at": when.Format(time.RFC3339)}), "send_at")
	}

	got := scheduleMailing(t, api, admin, tenant, m.Id, soon)
	if got.Status != oapi.MailingStatusScheduled || got.ScheduledAt == nil || !got.ScheduledAt.Equal(soon.Truncate(time.Microsecond)) ||
		got.ScheduledBy == nil || *got.ScheduledBy != admin.id || got.Stats != nil || got.SentBy != nil {
		t.Errorf("scheduled = %+v", got)
	}
	if jobs := scheduledJobs(t, m.Id); len(jobs) != 1 || !jobs[0].Equal(*got.ScheduledAt) {
		t.Errorf("jobs = %v, want one at %v", jobs, got.ScheduledAt)
	}
	requireAudit(t, tenant, owner, "mailing.scheduled by "+admin.id.String(), "scheduled_at")
	// Who it would go to can still be counted.
	requireStatus(t, call(t, api, staff, http.MethodGet, path+"/audience", nil), http.StatusOK)

	// Moving it: the first job finds the time is no longer its own.
	first := got
	later := soon.Add(time.Hour)
	got = scheduleMailing(t, api, owner, tenant, m.Id, later)
	if *got.ScheduledBy != owner.id || !got.ScheduledAt.Equal(later.Truncate(time.Microsecond)) {
		t.Errorf("moved = %+v", got)
	}
	runScheduled(t, tenant, first)
	if now := getMailing(t, api, staff, tenant, m.Id); now.Status != oapi.MailingStatusScheduled {
		t.Errorf("an old job changed the mailing: %+v", now)
	}

	// Unscheduling is owners and admins; it is then a draft.
	requireError(t, call(t, api, staff, http.MethodPost, path+"/unschedule", nil), http.StatusForbidden, apierror.PermissionDenied)
	rec := call(t, api, admin, http.MethodPost, path+"/unschedule", nil)
	requireStatus(t, rec, http.StatusOK)
	if d := decode[oapi.Mailing](t, rec); d.Status != oapi.MailingStatusDraft || d.ScheduledAt != nil || d.ScheduledBy != nil {
		t.Errorf("unscheduled = %+v", d)
	}
	requireError(t, call(t, api, admin, http.MethodPost, path+"/unschedule", nil), http.StatusConflict, apierror.Conflict)
	requireAudit(t, tenant, owner, "mailing.unscheduled by "+admin.id.String(), `"reason": "unscheduled"`)
	runScheduled(t, tenant, got)
	if box.count() != 0 || getMailing(t, api, staff, tenant, m.Id).Status != oapi.MailingStatusDraft {
		t.Error("an unscheduled mailing was sent")
	}

	// Changing a scheduled mailing, even by staff, returns it to draft.
	got = scheduleMailing(t, api, admin, tenant, m.Id, soon)
	rec = call(t, api, staff, http.MethodPatch, path, map[string]any{"name": "Notice (changed)"})
	requireStatus(t, rec, http.StatusOK)
	if d := decode[oapi.Mailing](t, rec); d.Status != oapi.MailingStatusDraft || d.ScheduledAt != nil {
		t.Errorf("changed = %+v", d)
	}
	requireAudit(t, tenant, owner, "mailing.unscheduled by "+staff.id.String(), `"reason": "changed"`)
	runScheduled(t, tenant, got)
	if box.count() != 0 {
		t.Error("a changed mailing was sent on its old schedule")
	}

	// At its time, it goes out as the person who scheduled it.
	got = scheduleMailing(t, api, admin, tenant, m.Id, soon)
	runScheduled(t, tenant, got)
	sent := waitForMailing(t, api, staff, tenant, m.Id)
	if sent.Status != oapi.MailingStatusSent || sent.SentBy == nil || *sent.SentBy != admin.id || sent.RecipientCount == nil || *sent.RecipientCount != 1 ||
		sent.ScheduledAt == nil || sent.ScheduleFailure != nil {
		t.Errorf("sent = %+v", sent)
	}
	box.only(t, "sam@example.test")
	requireAudit(t, tenant, owner, "mailing.sent by "+admin.id.String(), `"scheduled": true`)
	// Once sent, it cannot be scheduled, unscheduled or changed.
	requireError(t, call(t, api, admin, http.MethodPost, path+"/schedule", at), http.StatusConflict, apierror.Conflict)
	requireError(t, call(t, api, admin, http.MethodPost, path+"/unschedule", nil), http.StatusConflict, apierror.Conflict)
	runScheduled(t, tenant, got)
	if box.count() != 1 {
		t.Errorf("%d sent, want 1: the job ran twice", box.count())
	}

	// Sending a scheduled mailing now sends it once, and its job then
	// does nothing.
	now := createMailing(t, api, staff, tenant, map[string]any{
		"name": "Now", "require_opt_in": false, "en": map[string]any{"subject": "Now", "body": "Body"},
	})
	got = scheduleMailing(t, api, admin, tenant, now.Id, soon)
	sendMailing(t, api, admin, tenant, now.Id)
	waitForMailing(t, api, staff, tenant, now.Id)
	runScheduled(t, tenant, got)
	if len(box.to("sam@example.test")) != 2 {
		t.Errorf("%d messages to Sam, want 2", len(box.to("sam@example.test")))
	}

	// A scheduled mailing can be deleted, and is then not sent.
	gone := createMailing(t, api, staff, tenant, map[string]any{
		"name": "Gone", "require_opt_in": false, "en": map[string]any{"subject": "Gone", "body": "Body"},
	})
	got = scheduleMailing(t, api, admin, tenant, gone.Id, soon)
	requireStatus(t, call(t, api, staff, http.MethodDelete, mailingPath(tenant, gone.Id), nil), http.StatusNoContent)
	requireAudit(t, tenant, owner, "mailing.unscheduled by "+staff.id.String(), `"reason": "deleted"`)
	runScheduled(t, tenant, got)
	if len(box.to("sam@example.test")) != 2 {
		t.Error("a deleted mailing was sent")
	}
}

// When its time comes, a scheduled mailing that can no longer go out
// returns to draft, saying why, and nothing is sent.
func TestScheduledMailingFailures(t *testing.T) {
	api := newAPI(t, auth.Options{})
	tm := newTeam(t, api)
	owner, admin, staff := tm.people["owner"], tm.people["admin"], tm.people["staff"]
	tenant := tm.tenant.Id
	box := startMailWorker(t)
	putMailSettings(t, api, admin, tenant)
	soon := time.Now().Add(time.Hour)
	draft := func(name string, extra map[string]any) oapi.Mailing {
		body := map[string]any{"name": name, "require_opt_in": false, "en": map[string]any{"subject": name, "body": "Body"}}
		for k, v := range extra {
			body[k] = v
		}
		return createMailing(t, api, staff, tenant, body)
	}
	requireFailed := func(m oapi.Mailing, want oapi.MailingScheduleFailure) {
		t.Helper()
		got := getMailing(t, api, staff, tenant, m.Id)
		if got.Status != oapi.MailingStatusDraft || got.ScheduleFailure == nil || *got.ScheduleFailure != want || got.ScheduledAt != nil {
			t.Errorf("%s: mailing = %+v, want a draft that failed with %s", m.Name, got, want)
		}
		requireAudit(t, tenant, owner, "mailing.schedule_failed by "+uuid.Nil.String(), `"reason": "`+string(want)+`"`)
	}

	// No one would get it.
	nobody := scheduleMailing(t, api, admin, tenant, draft("Nobody", nil).Id, soon)
	runScheduled(t, tenant, nobody)
	requireFailed(nobody, oapi.MailingScheduleFailureNoRecipients)

	addPerson(t, api, staff, tenant, map[string]any{"first_name": "Sam", "emails": []string{"sam@example.test"}})

	// Its list was deleted.
	list := makeList(t, api, staff, tenant, "Everyone with email", map[string]any{"has_email": true})
	listed := scheduleMailing(t, api, admin, tenant, draft("Listed", map[string]any{"list_id": list.Id}).Id, soon)
	requireStatus(t, call(t, api, staff, http.MethodDelete, listPath(tenant, list.Id), nil), http.StatusNoContent)
	runScheduled(t, tenant, listed)
	requireFailed(listed, oapi.MailingScheduleFailureListGone)

	// The person who scheduled it is no longer an admin.
	demoted := scheduleMailing(t, api, admin, tenant, draft("Demoted", nil).Id, soon)
	requireStatus(t, call(t, api, owner, http.MethodPatch, memberPath(tenant, tm.ids["admin"]), map[string]any{"role": "staff"}), http.StatusOK)
	runScheduled(t, tenant, demoted)
	requireFailed(demoted, oapi.MailingScheduleFailureNotAllowed)

	// Changing it clears the reason; scheduling it again works.
	rec := call(t, api, staff, http.MethodPatch, mailingPath(tenant, demoted.Id), map[string]any{"name": "Demoted (again)"})
	requireStatus(t, rec, http.StatusOK)
	if got := decode[oapi.Mailing](t, rec); got.ScheduleFailure != nil {
		t.Errorf("changed = %+v", got)
	}
	again := scheduleMailing(t, api, owner, tenant, demoted.Id, soon)
	runScheduled(t, tenant, again)
	if got := waitForMailing(t, api, staff, tenant, demoted.Id); got.Status != oapi.MailingStatusSent {
		t.Errorf("rescheduled = %+v", got)
	}
	if box.count() != 1 {
		t.Errorf("%d sent, want 1", box.count())
	}
}

func TestScheduledMailingsAreThisTenantsOnly(t *testing.T) {
	api := newAPI(t, auth.Options{})
	tm := newTeam(t, api)
	tenant := tm.tenant.Id
	putMailSettings(t, api, tm.people["admin"], tenant)
	m := createMailing(t, api, tm.people["staff"], tenant, townHall)
	scheduled := scheduleMailing(t, api, tm.people["admin"], tenant, m.Id, time.Now().Add(time.Hour))

	outsider := newPlatformAdmin(t, api)
	other := createTenant(t, api, outsider, "Example Campaign")
	putMailSettings(t, api, outsider, other.Id)
	at := map[string]any{"send_at": time.Now().Add(time.Hour).Format(time.RFC3339)}
	for _, p := range []string{mailingPath(tenant, m.Id), mailingPath(other.Id, m.Id)} {
		requireError(t, call(t, api, outsider, http.MethodPost, p+"/schedule", at), http.StatusNotFound, apierror.NotFound)
		requireError(t, call(t, api, outsider, http.MethodPost, p+"/unschedule", nil), http.StatusNotFound, apierror.NotFound)
	}
	// A job naming the mailing under another tenant finds nothing there.
	w := &messaging.ScheduledSendWorker{DB: db.App, Inserter: inserter(t)}
	args := messaging.ScheduledSendArgs{TenantID: other.Id, MailingID: m.Id, UserID: outsider.id, At: *scheduled.ScheduledAt}
	if err := w.Work(t.Context(), &river.Job[messaging.ScheduledSendArgs]{Args: args}); err != nil {
		t.Fatal(err)
	}
	if got := getMailing(t, api, tm.people["staff"], tenant, m.Id); got.Status != oapi.MailingStatusScheduled {
		t.Errorf("mailing = %+v", got)
	}
}
