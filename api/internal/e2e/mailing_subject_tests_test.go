package e2e

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"

	"github.com/Writ-HQ/writ/api/internal/apierror"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/messaging"
	"github.com/Writ-HQ/writ/api/internal/oapi"
)

// Subject B of the tests here, against townHall's own subjects (A).
const (
	subjectBEN = "Come to the town hall"
	subjectBFR = "Venez à l’assemblée publique"
)

// subjectVariant says which subject an email carries: "a", "b", or "" for
// neither.
func subjectVariant(subject string) string {
	switch subject {
	case "Town hall", "Assemblée publique":
		return messaging.VariantA
	case subjectBEN, subjectBFR:
		return messaging.VariantB
	}
	return ""
}

// variantCounts counts the emails sent by subject.
func variantCounts(box *outbox) map[string]int {
	box.mu.Lock()
	defer box.mu.Unlock()
	out := map[string]int{}
	for _, e := range box.sent {
		out[subjectVariant(e.Subject)]++
	}
	return out
}

// testedMailing is townHall, to everyone who has not opted out, with a
// subject test of 10% for four hours.
func testedMailing(name string) map[string]any {
	return map[string]any{
		"name": name, "require_opt_in": false, "en": townHall["en"], "fr": townHall["fr"],
		"ab_test": map[string]any{"subject_en": subjectBEN, "subject_fr": subjectBFR, "share": 10, "wait_hours": 4},
	}
}

// addReaders adds n fictional people with addresses, a quarter of them
// written to in French, in one statement.
func addReaders(t *testing.T, tenantID uuid.UUID, as person, n int) {
	t.Helper()
	err := database.WithTenant(t.Context(), db.App, tenantID, as.id, func(tx pgx.Tx) error {
		_, err := tx.Exec(t.Context(), `WITH p AS (
				INSERT INTO people (tenant_id, first_name, language)
				SELECT current_tenant_id(), 'Reader ' || g, CASE WHEN g % 4 = 0 THEN 'fr' ELSE 'en' END
				FROM generate_series(1, $1::integer) AS g
				RETURNING id, first_name)
			INSERT INTO person_emails (tenant_id, person_id, email, ordinal)
			SELECT current_tenant_id(), id, 'reader' || split_part(first_name, ' ', 2) || '@example.test', 0 FROM p`, n)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}

// decideTest works a subject test's deciding job now, as the worker would
// at the test's end, or with fallback, a day after.
func decideTest(t *testing.T, tenantID uuid.UUID, m oapi.Mailing, clicks, fallback bool) {
	t.Helper()
	w := &messaging.TestDecideWorker{DB: db.App, TrackClicks: clicks, Inserter: inserter(t)}
	args := messaging.TestDecideArgs{TenantID: tenantID, MailingID: m.Id, UserID: *m.SentBy, Fallback: fallback}
	if err := w.Work(t.Context(), &river.Job[messaging.TestDecideArgs]{Args: args}); err != nil {
		t.Fatal(err)
	}
}

// decideJobs lists when a mailing's deciding jobs wait for, and whether
// each is the fallback.
func decideJobs(t *testing.T, mailingID uuid.UUID) map[bool]time.Time {
	t.Helper()
	rows, err := db.Superuser.Query(t.Context(),
		"SELECT coalesce((args->>'fallback')::boolean, false), scheduled_at FROM river.river_job WHERE kind = 'mailing.test_decide' AND args->>'mailing_id' = $1",
		mailingID.String())
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	out := map[bool]time.Time{}
	for rows.Next() {
		var fallback bool
		var at time.Time
		if err := rows.Scan(&fallback, &at); err != nil {
			t.Fatal(err)
		}
		out[fallback] = at
	}
	return out
}

func chooseWinner(t *testing.T, api http.Handler, as person, tenantID, mailingID uuid.UUID, variant string) *httptest.ResponseRecorder {
	t.Helper()
	return call(t, api, as, http.MethodPost, mailingPath(tenantID, mailingID)+"/winner", map[string]any{"variant": variant})
}

// A test's draft, groups and fallback: subject B in each of the mailing's
// languages; two groups of 10% sent first while the rest wait; with clicks
// not counted and no one choosing, A goes to the rest a day after the end.
func TestMailingSubjectTest(t *testing.T) {
	api := newAPI(t, auth.Options{})
	tm := newTeam(t, api)
	owner, admin, staff := tm.people["owner"], tm.people["admin"], tm.people["staff"]
	tenant := tm.tenant.Id
	putMailSettings(t, api, admin, tenant)
	addReaders(t, tenant, admin, 1000)

	m := createMailing(t, api, staff, tenant, testedMailing("Town hall test"))
	if a := m.AbTest; a == nil || *a.SubjectEn != subjectBEN || *a.SubjectFr != subjectBFR || a.Share != 10 || a.WaitHours != 4 ||
		m.TestEndsAt != nil || m.Winner != nil || m.StatsByVariant != nil {
		t.Fatalf("draft = %+v", m)
	}

	// Subject B is in each of the mailing's languages, and only those,
	// and is not subject A.
	path := mailingPath(tenant, m.Id)
	test := func(en, fr any) map[string]any {
		return map[string]any{"ab_test": map[string]any{"subject_en": en, "subject_fr": fr, "share": 10, "wait_hours": 4}}
	}
	requireBadField(t, call(t, api, staff, http.MethodPatch, path, test(subjectBEN, nil)), "ab_test.subject_fr")
	requireBadField(t, call(t, api, staff, http.MethodPatch, path, test("Town hall", subjectBFR)), "ab_test.subject_en")
	// Removing a language removes subject B in it; adding one needs
	// subject B in it.
	rec := call(t, api, staff, http.MethodPatch, path, map[string]any{"clear": []string{"fr"}})
	requireStatus(t, rec, http.StatusOK)
	if got := decode[oapi.Mailing](t, rec); got.AbTest == nil || got.AbTest.SubjectFr != nil || *got.AbTest.SubjectEn != subjectBEN {
		t.Errorf("after removing French = %+v", got.AbTest)
	}
	requireBadField(t, call(t, api, staff, http.MethodPatch, path, map[string]any{"fr": townHall["fr"]}), "ab_test.subject_fr")
	rec = call(t, api, staff, http.MethodPatch, path, map[string]any{"fr": townHall["fr"], "ab_test": test(subjectBEN, subjectBFR)["ab_test"]})
	requireStatus(t, rec, http.StatusOK)
	if got := decode[oapi.Mailing](t, rec); got.AbTest == nil || got.AbTest.SubjectFr == nil || *got.AbTest.SubjectFr != subjectBFR {
		t.Errorf("after adding French back = %+v", got.AbTest)
	}
	requireBadField(t, call(t, api, staff, http.MethodPatch, path,
		map[string]any{"ab_test": map[string]any{"subject_en": subjectBEN, "subject_fr": subjectBFR, "share": 10, "wait_hours": 30}}),
		"ab_test.wait_hours")
	rec = call(t, api, staff, http.MethodPatch, path, map[string]any{"clear": []string{"ab_test"}})
	requireStatus(t, rec, http.StatusOK)
	if got := decode[oapi.Mailing](t, rec); got.AbTest != nil {
		t.Errorf("after clearing = %+v", got.AbTest)
	}
	rec = call(t, api, staff, http.MethodPatch, path, test("  "+subjectBEN+"  ", subjectBFR))
	requireStatus(t, rec, http.StatusOK)
	if got := decode[oapi.Mailing](t, rec); got.AbTest == nil || *got.AbTest.SubjectEn != subjectBEN {
		t.Errorf("set again = %+v", got.AbTest)
	}

	// A test email tries each subject in each language.
	tests := &outbox{}
	tw := &messaging.TestWorker{DB: db.App, Mailer: tests.mailer(), Files: testFiles}
	if err := tw.Work(t.Context(), &river.Job[messaging.TestArgs]{Args: messaging.TestArgs{TenantID: tenant, MailingID: m.Id, UserID: staff.id}}); err != nil {
		t.Fatal(err)
	}
	var subjects []string
	for _, e := range tests.sent {
		subjects = append(subjects, e.Subject)
	}
	slices.Sort(subjects)
	if want := []string{"[Essai] Assemblée publique", "[Essai] " + subjectBFR, "[Test] " + subjectBEN, "[Test] Town hall"}; !slices.Equal(subjects, want) {
		t.Errorf("test subjects = %q, want %q", subjects, want)
	}

	rec = call(t, api, staff, http.MethodGet, path+"/audience", nil)
	requireStatus(t, rec, http.StatusOK)
	if a := decode[oapi.MailingAudience](t, rec); a.Count != 1000 || a.TestGroup == nil || *a.TestGroup != 100 {
		t.Errorf("audience = %+v", a)
	}

	// Sending sends the groups only: the mailing is testing.
	sent := sendMailing(t, api, admin, tenant, m.Id)
	if sent.Status != oapi.MailingStatusTesting || sent.TestEndsAt == nil || sent.StatsByVariant == nil || sent.Winner != nil {
		t.Fatalf("sent = %+v", sent)
	}
	if ends := time.Until(*sent.TestEndsAt); ends < 4*time.Hour-time.Minute || ends > 4*time.Hour+time.Minute {
		t.Errorf("the test ends in %v, want 4h", ends)
	}
	if got := recipientStatuses(t, tenant, admin, m.Id); got["queued"] != 200 || got["held"] != 800 || len(got) != 2 {
		t.Errorf("recipients = %v", got)
	}
	if jobs := decideJobs(t, m.Id); len(jobs) != 1 || !jobs[false].Equal(*sent.TestEndsAt) {
		t.Errorf("deciding jobs = %v, want one at %v", jobs, *sent.TestEndsAt)
	}
	requireAudit(t, tenant, owner, "mailing.sent by "+admin.id.String(), `"subject_test": {"group": 100, "share": 10, "wait_hours": 4}`)

	// No winner while the groups are going out.
	requireError(t, chooseWinner(t, api, owner, tenant, m.Id, "b"), http.StatusConflict, apierror.Conflict)

	box := &outbox{}
	args := messaging.SendArgs{TenantID: tenant, MailingID: m.Id, UserID: admin.id, Test: true}
	if err := sendDirectly(t, box, args); err != nil {
		t.Fatal(err)
	}
	if got := variantCounts(box); got["a"] != 100 || got["b"] != 100 || len(got) != 2 {
		t.Errorf("groups got %v", got)
	}
	frenchB := 0
	for _, e := range box.sent {
		if e.Subject == subjectBFR {
			frenchB++
		}
	}
	if frenchB == 0 || frenchB == 100 {
		t.Errorf("%d of group b got French, want some", frenchB)
	}
	got := getMailing(t, api, staff, tenant, m.Id)
	if v := got.StatsByVariant; got.Status != oapi.MailingStatusTesting || v == nil || v.A.Sent != 100 || v.B.Sent != 100 ||
		got.Stats.Sent != 200 || got.Stats.Waiting != 800 {
		t.Errorf("after the groups = %+v %+v %+v", got, got.Stats, got.StatsByVariant)
	}

	// The end, with clicks not counted: the team chooses, or A goes a day
	// later.
	decideTest(t, tenant, sent, false, false)
	if got := getMailing(t, api, staff, tenant, m.Id); got.Status != oapi.MailingStatusTesting || got.Winner != nil {
		t.Errorf("after the end = %+v", got)
	}
	if jobs := decideJobs(t, m.Id); !jobs[true].Equal(sent.TestEndsAt.Add(24 * time.Hour)) {
		t.Errorf("deciding jobs = %v, want the fallback a day after %v", jobs, *sent.TestEndsAt)
	}
	requireError(t, chooseWinner(t, api, staff, tenant, m.Id, "b"), http.StatusForbidden, apierror.PermissionDenied)
	decideTest(t, tenant, sent, false, true)
	got = getMailing(t, api, staff, tenant, m.Id)
	if w := got.Winner; got.Status != oapi.MailingStatusSending || w == nil || w.Variant != oapi.MailingVariantA ||
		w.How != oapi.MailingWinnerHowFallback || w.ChosenBy != nil {
		t.Errorf("after the fallback = %+v, %+v", got, got.Winner)
	}
	requireAudit(t, tenant, owner, "mailing.winner_chosen by "+uuid.Nil.String(), `"how": "fallback"`)
	requireError(t, chooseWinner(t, api, owner, tenant, m.Id, "b"), http.StatusConflict, apierror.Conflict)

	// The rest get A, each once.
	args.Test = false
	if err := sendDirectly(t, box, args); err != nil {
		t.Fatal(err)
	}
	if got := variantCounts(box); got["a"] != 900 || got["b"] != 100 || box.count() != 1000 {
		t.Errorf("everyone got %v", got)
	}
	got = getMailing(t, api, staff, tenant, m.Id)
	if got.Status != oapi.MailingStatusSent || got.Stats.Sent != 1000 || got.StatsByVariant == nil || got.StatsByVariant.B.Sent != 100 {
		t.Errorf("sent = %+v, %+v", got, got.Stats)
	}

	// Someone in group b sees, in their access report, the subject they got.
	var inB uuid.UUID
	err := database.WithTenant(t.Context(), db.App, tenant, admin.id, func(tx pgx.Tx) error {
		return tx.QueryRow(t.Context(), "SELECT person_id FROM mailing_recipients WHERE mailing_id = $1 AND variant = 'b' LIMIT 1", m.Id).Scan(&inB)
	})
	if err != nil {
		t.Fatal(err)
	}
	rec = call(t, api, admin, http.MethodGet, personPath(tenant, inB)+"/mailings", nil)
	requireStatus(t, rec, http.StatusOK)
	if page := decode[oapi.ReceivedMailingPage](t, rec); len(page.Data) != 1 ||
		(ptrValue(page.Data[0].SubjectEn) != subjectBEN && ptrValue(page.Data[0].SubjectFr) != subjectBFR) {
		t.Errorf("access report = %+v", page.Data)
	}
}

func ptrValue(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// The higher click rate wins when clicks are counted, and a tie goes to
// A; an owner or admin may choose instead; cancelling while testing stops
// the rest; a scheduled mailing starts its test at its time.
func TestMailingSubjectTestWinners(t *testing.T) {
	api := newAPI(t, auth.Options{})
	tm := newTeam(t, api)
	owner, admin, staff := tm.people["owner"], tm.people["admin"], tm.people["staff"]
	tenant := tm.tenant.Id
	putMailSettings(t, api, admin, tenant)
	addReaders(t, tenant, admin, 1000)
	box := &outbox{}

	start := func(name string) oapi.Mailing {
		t.Helper()
		m := createMailing(t, api, staff, tenant, testedMailing(name))
		sent := sendMailing(t, api, admin, tenant, m.Id)
		if err := sendDirectly(t, box, messaging.SendArgs{TenantID: tenant, MailingID: m.Id, UserID: admin.id, Test: true}); err != nil {
			t.Fatal(err)
		}
		return sent
	}

	// More of group b clicked, by rate.
	clicked := start("Clicked")
	err := database.WithTenant(t.Context(), db.App, tenant, admin.id, func(tx pgx.Tx) error {
		_, err := tx.Exec(t.Context(), `UPDATE mailing_recipients SET clicked_at = now()
			WHERE id IN (SELECT id FROM mailing_recipients WHERE mailing_id = $1 AND variant = 'b' LIMIT 12)
				OR id IN (SELECT id FROM mailing_recipients WHERE mailing_id = $1 AND variant = 'a' LIMIT 5)`, clicked.Id)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	decideTest(t, tenant, clicked, true, false)
	got := getMailing(t, api, staff, tenant, clicked.Id)
	if w := got.Winner; got.Status != oapi.MailingStatusSending || w == nil || w.Variant != oapi.MailingVariantB || w.How != oapi.MailingWinnerHowClicks {
		t.Fatalf("by clicks = %+v, %+v", got, got.Winner)
	}
	if v := got.StatsByVariant; v.A.Clicked != 5 || v.B.Clicked != 12 {
		t.Errorf("clicks = %+v, %+v", v.A, v.B)
	}
	rest := &outbox{}
	if err := sendDirectly(t, rest, messaging.SendArgs{TenantID: tenant, MailingID: clicked.Id, UserID: admin.id}); err != nil {
		t.Fatal(err)
	}
	if got := variantCounts(rest); got["b"] != 800 || len(got) != 1 {
		t.Errorf("the rest got %v", got)
	}

	// No clicks at all is a tie: A.
	tie := start("Tie")
	decideTest(t, tenant, tie, true, false)
	if got := getMailing(t, api, staff, tenant, tie.Id); got.Winner == nil || got.Winner.Variant != oapi.MailingVariantA || got.Winner.How != oapi.MailingWinnerHowClicks {
		t.Errorf("tie = %+v", got.Winner)
	}

	// An owner chooses, before the end; the deciding job then does nothing.
	chosen := start("Chosen")
	rec := chooseWinner(t, api, owner, tenant, chosen.Id, "b")
	requireStatus(t, rec, http.StatusOK)
	if got := decode[oapi.Mailing](t, rec); got.Status != oapi.MailingStatusSending || got.Winner == nil ||
		got.Winner.Variant != oapi.MailingVariantB || got.Winner.How != oapi.MailingWinnerHowChosen ||
		got.Winner.ChosenBy == nil || *got.Winner.ChosenBy != owner.id {
		t.Errorf("chosen = %+v, %+v", got, got.Winner)
	}
	requireAudit(t, tenant, owner, "mailing.winner_chosen by "+owner.id.String(), `"how": "chosen"`)
	if got := recipientStatuses(t, tenant, admin, chosen.Id); got["held"] != 0 || got["queued"] != 800 {
		t.Errorf("after choosing = %v", got)
	}
	decideTest(t, tenant, chosen, true, false)
	if got := getMailing(t, api, staff, tenant, chosen.Id); got.Winner.How != oapi.MailingWinnerHowChosen {
		t.Errorf("the deciding job changed it: %+v", got.Winner)
	}
	requireError(t, chooseWinner(t, api, owner, tenant, chosen.Id, "a"), http.StatusConflict, apierror.Conflict)
	// Their rest is not sent here: stopped, so later tests' workers find
	// nothing of theirs to send.
	for _, id := range []uuid.UUID{tie.Id, chosen.Id} {
		requireStatus(t, call(t, api, owner, http.MethodPost, mailingPath(tenant, id)+"/cancel", nil), http.StatusOK)
	}

	// The provider is down for longer than the groups' job keeps trying:
	// until its last attempt the test waits for it; at the last, whoever
	// in the groups was not sent never will be, and the test can end.
	outage := createMailing(t, api, staff, tenant, testedMailing("Outage"))
	outage = sendMailing(t, api, admin, tenant, outage.Id)
	down := &outbox{failAfter: 50}
	sendJob := func(attempt int) error {
		w := &messaging.SendWorker{DB: db.App, Mailer: down.mailer(), Files: testFiles}
		return w.Work(t.Context(), &river.Job[messaging.SendArgs]{
			JobRow: &rivertype.JobRow{Attempt: attempt, MaxAttempts: 25},
			Args:   messaging.SendArgs{TenantID: tenant, MailingID: outage.Id, UserID: admin.id, Test: true},
		})
	}
	if err := sendJob(1); err == nil {
		t.Fatal("no error from a provider that is down")
	}
	decider := &messaging.TestDecideWorker{DB: db.App, TrackClicks: true, Inserter: inserter(t)}
	decide := func() error {
		return decider.Work(t.Context(), &river.Job[messaging.TestDecideArgs]{
			Args: messaging.TestDecideArgs{TenantID: tenant, MailingID: outage.Id, UserID: admin.id},
		})
	}
	var snoozed *river.JobSnoozeError
	if err := decide(); !errors.As(err, &snoozed) {
		t.Errorf("deciding while the groups wait = %v, want a snooze", err)
	}
	if err := sendJob(25); err == nil || !strings.HasPrefix(err.Error(), "messaging: sending: the provider is down") || strings.Contains(err.Error(), "ERROR") {
		t.Fatal("no error from a provider that is down")
	}
	if got := recipientStatuses(t, tenant, admin, outage.Id); got["sent"] != 50 || got["cancelled"] != 150 || got["held"] != 800 {
		t.Errorf("after the last attempt = %v", got)
	}
	requireAudit(t, tenant, owner, "mailing.test_groups_failed", `"not_sent": 150`)
	if err := decide(); err != nil {
		t.Fatal(err)
	}
	if got := getMailing(t, api, staff, tenant, outage.Id); got.Status != oapi.MailingStatusSending || got.Winner == nil {
		t.Errorf("after the outage = %+v", got)
	}
	requireStatus(t, call(t, api, owner, http.MethodPost, mailingPath(tenant, outage.Id)+"/cancel", nil), http.StatusOK)

	// Scheduled, it starts its test at its time; cancelled while testing,
	// the rest are never sent and there is nothing to decide.
	scheduled := createMailing(t, api, staff, tenant, testedMailing("Scheduled"))
	scheduled = scheduleMailing(t, api, admin, tenant, scheduled.Id, time.Now().Add(time.Hour))
	runScheduled(t, tenant, scheduled)
	scheduled = getMailing(t, api, staff, tenant, scheduled.Id)
	if scheduled.Status != oapi.MailingStatusTesting || scheduled.TestEndsAt == nil {
		t.Fatalf("scheduled = %+v", scheduled)
	}
	rec = call(t, api, owner, http.MethodPost, mailingPath(tenant, scheduled.Id)+"/cancel", nil)
	requireStatus(t, rec, http.StatusOK)
	if got := decode[oapi.Mailing](t, rec); got.Status != oapi.MailingStatusCancelled || got.Stats.Cancelled != 1000 {
		t.Errorf("cancelled = %+v, %+v", got, got.Stats)
	}
	before := box.count()
	if err := sendDirectly(t, box, messaging.SendArgs{TenantID: tenant, MailingID: scheduled.Id, UserID: admin.id, Test: true}); err != nil {
		t.Fatal(err)
	}
	decideTest(t, tenant, scheduled, true, false)
	if got := getMailing(t, api, staff, tenant, scheduled.Id); box.count() != before || got.Status != oapi.MailingStatusCancelled || got.Winner != nil {
		t.Errorf("after cancelling: %d sent, %+v", box.count()-before, got)
	}
}

// A test needs 1,000 people: sending refuses fewer, and a scheduled one
// returns to draft saying why.
func TestMailingSubjectTestTooSmall(t *testing.T) {
	api := newAPI(t, auth.Options{})
	tm := newTeam(t, api)
	admin, staff := tm.people["admin"], tm.people["staff"]
	tenant := tm.tenant.Id
	putMailSettings(t, api, admin, tenant)
	addReaders(t, tenant, admin, 20)

	m := createMailing(t, api, staff, tenant, testedMailing("Small"))
	rec := call(t, api, staff, http.MethodGet, mailingPath(tenant, m.Id)+"/audience", nil)
	requireStatus(t, rec, http.StatusOK)
	if a := decode[oapi.MailingAudience](t, rec); a.Count != 20 || a.TestGroup == nil || *a.TestGroup != 2 {
		t.Errorf("audience = %+v", a)
	}
	requireError(t, call(t, api, admin, http.MethodPost, mailingPath(tenant, m.Id)+"/send", nil), http.StatusConflict, apierror.AudienceTooSmall)
	if got := recipientStatuses(t, tenant, admin, m.Id); len(got) != 0 {
		t.Errorf("recipients after refusing = %v", got)
	}

	scheduled := scheduleMailing(t, api, admin, tenant, m.Id, time.Now().Add(time.Hour))
	runScheduled(t, tenant, scheduled)
	got := getMailing(t, api, staff, tenant, m.Id)
	if got.Status != oapi.MailingStatusDraft || got.ScheduleFailure == nil || *got.ScheduleFailure != oapi.MailingScheduleFailureAudienceTooSmall {
		t.Errorf("after its time = %+v", got)
	}
	if got := recipientStatuses(t, tenant, admin, m.Id); len(got) != 0 {
		t.Errorf("recipients after its time = %v", got)
	}

	// Without the test it goes.
	rec = call(t, api, staff, http.MethodPatch, mailingPath(tenant, m.Id), map[string]any{"clear": []string{"ab_test"}})
	requireStatus(t, rec, http.StatusOK)
	if sent := sendMailing(t, api, admin, tenant, m.Id); sent.Status != oapi.MailingStatusSending || sent.StatsByVariant != nil {
		t.Errorf("sent = %+v", sent)
	}
	if err := sendDirectly(t, &outbox{}, messaging.SendArgs{TenantID: tenant, MailingID: m.Id, UserID: admin.id}); err != nil {
		t.Fatal(err)
	}
}
