package e2e

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/apierror"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/oapi"
)

// Everyone and every Page here is fictional, and Meta is a stand-in.

func postsPath(tenantID uuid.UUID) string {
	return "/v1/tenants/" + tenantID.String() + "/social-posts"
}

func postPath(tenantID, postID uuid.UUID) string {
	return postsPath(tenantID) + "/" + postID.String()
}

func getPost(t *testing.T, api http.Handler, as person, tenantID, postID uuid.UUID) oapi.SocialPost {
	t.Helper()
	rec := call(t, api, as, http.MethodGet, postPath(tenantID, postID), nil)
	requireStatus(t, rec, http.StatusOK)
	return decode[oapi.SocialPost](t, rec)
}

// movePost calls one of a post's actions and returns the post.
func movePost(t *testing.T, api http.Handler, as person, tenantID, postID uuid.UUID, action string, body any) oapi.SocialPost {
	t.Helper()
	rec := call(t, api, as, http.MethodPost, postPath(tenantID, postID)+"/"+action, body)
	requireStatus(t, rec, http.StatusOK)
	return decode[oapi.SocialPost](t, rec)
}

func writePost(t *testing.T, api http.Handler, as person, tenantID uuid.UUID, body map[string]any) oapi.SocialPost {
	t.Helper()
	rec := call(t, api, as, http.MethodPost, postsPath(tenantID), body)
	requireStatus(t, rec, http.StatusCreated)
	return decode[oapi.SocialPost](t, rec)
}

func waitForPost(t *testing.T, api http.Handler, as person, tenantID, postID uuid.UUID, status oapi.SocialPostStatus) oapi.SocialPost {
	t.Helper()
	var p oapi.SocialPost
	waitFor(t, "the post to be "+string(status), func() bool {
		p = getPost(t, api, as, tenantID, postID)
		return p.Status == status
	})
	return p
}

// publishJobs runs sql over the post's publish jobs in River's table and
// returns how many rows it touched.
func publishJobs(t *testing.T, tenantID uuid.UUID, as person, postID uuid.UUID, sql string) int64 {
	t.Helper()
	var n int64
	err := database.WithTenant(t.Context(), db.App, tenantID, as.id, func(tx pgx.Tx) error {
		tag, err := tx.Exec(t.Context(), sql+" WHERE kind = 'social.publish' AND args->>'post_id' = $1", postID.String())
		n = tag.RowsAffected()
		return err
	})
	if err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return n
}

// publishJobsLeft counts the post's publish jobs not yet finished.
func publishJobsLeft(t *testing.T, tenantID uuid.UUID, as person, postID uuid.UUID) int {
	t.Helper()
	var n int
	inTenantQuery(t, tenantID, as, "SELECT count(*) FROM river.river_job WHERE kind = 'social.publish' AND args->>'post_id' = $1 AND state <> 'completed'",
		[]any{postID.String()}, &n)
	return n
}

func countPublished(pageID, text string) int {
	n := 0
	for _, p := range testMeta.publishedOn(pageID) {
		if p.text == text {
			n++
		}
	}
	return n
}

func TestScheduledPosts(t *testing.T) {
	api := newAPI(t, auth.Options{})
	startMailWorker(t)
	tm := newTeam(t, api)
	owner, admin, staff, volunteer := tm.people["owner"], tm.people["admin"], tm.people["staff"], tm.people["volunteer"]
	tenant := tm.tenant.Id
	got := connectSocial(t, api, admin, tenant, "code-"+uuid.NewString())
	page, insta := got.Connected[0], got.Connected[1]

	// Volunteers see no posts.
	requireError(t, call(t, api, volunteer, http.MethodGet, postsPath(tenant), nil), http.StatusForbidden, apierror.PermissionDenied)
	requireError(t, call(t, api, volunteer, http.MethodPost, postsPath(tenant), map[string]any{"account_id": page.Id, "text": "Hi"}),
		http.StatusForbidden, apierror.PermissionDenied)

	// Staff write a draft.
	draft := writePost(t, api, staff, tenant, map[string]any{
		"account_id": page.Id, "text": "Office hours this Friday, 9 to 5.", "link": "https://example.org/office-hours",
	})
	if draft.Status != oapi.SocialPostStatusDraft || draft.CreatedBy.Id != staff.id || draft.Platform != oapi.Facebook ||
		draft.AccountId != page.Id || draft.Link == nil || draft.ScheduledFor != nil || draft.ApprovedBy != nil || draft.SubmittedBy != nil {
		t.Errorf("draft = %+v", draft)
	}
	// What cannot be a post.
	for name, body := range map[string]map[string]any{
		"Instagram":       {"account_id": insta.Id, "text": "Hi"},
		"no such account": {"account_id": uuid.New(), "text": "Hi"},
		"no text":         {"account_id": page.Id, "text": "  "},
		"a link not http": {"account_id": page.Id, "text": "Hi", "link": "ftp://example.org/file"},
		"a time passed":   {"account_id": page.Id, "text": "Hi", "scheduled_for": time.Now().Add(-time.Minute)},
		"too long":        {"account_id": page.Id, "text": strings.Repeat("a", 5001)},
	} {
		rec := call(t, api, staff, http.MethodPost, postsPath(tenant), body)
		if rec.Code != http.StatusUnprocessableEntity && rec.Code != http.StatusBadRequest {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}

	// Staff ask for approval, and cannot give it.
	requireError(t, call(t, api, staff, http.MethodPost, postPath(tenant, draft.Id)+"/approve", nil), http.StatusForbidden, apierror.PermissionDenied)
	pending := movePost(t, api, staff, tenant, draft.Id, "submit", nil)
	if pending.Status != oapi.SocialPostStatusPending || pending.SubmittedBy == nil || pending.SubmittedBy.Id != staff.id || pending.SubmittedAt == nil {
		t.Errorf("submitted = %+v", pending)
	}
	requireError(t, call(t, api, staff, http.MethodPost, postPath(tenant, draft.Id)+"/submit", nil), http.StatusConflict, apierror.Conflict)
	requireError(t, call(t, api, staff, http.MethodPost, postPath(tenant, draft.Id)+"/reject", map[string]any{"note": "No"}),
		http.StatusForbidden, apierror.PermissionDenied)

	// An admin sends it back, saying why.
	requireError(t, call(t, api, admin, http.MethodPost, postPath(tenant, draft.Id)+"/reject", map[string]any{"note": " "}),
		http.StatusUnprocessableEntity, apierror.ValidationFailed)
	back := movePost(t, api, admin, tenant, draft.Id, "reject", map[string]any{"note": "Add the address, please."})
	if back.Status != oapi.SocialPostStatusDraft || back.ReviewNote == nil || *back.ReviewNote != "Add the address, please." ||
		back.SentBackBy == nil || back.SentBackBy.Id != admin.id || back.SentBackAt == nil {
		t.Errorf("sent back = %+v", back)
	}
	requireError(t, call(t, api, admin, http.MethodPost, postPath(tenant, draft.Id)+"/reject", map[string]any{"note": "Again"}),
		http.StatusConflict, apierror.Conflict)

	// Staff change it and ask again; the note goes.
	text := "Office hours this Friday, 9 to 5, at 100 Example Street."
	rec := call(t, api, staff, http.MethodPatch, postPath(tenant, draft.Id), map[string]any{"text": text, "clear": []string{"link"}})
	requireStatus(t, rec, http.StatusOK)
	if changed := decode[oapi.SocialPost](t, rec); changed.Text != text || changed.Link != nil || changed.Status != oapi.SocialPostStatusDraft {
		t.Errorf("changed = %+v", changed)
	}
	requireError(t, call(t, api, staff, http.MethodPatch, postPath(tenant, draft.Id), map[string]any{"clear": []string{"text"}}),
		http.StatusUnprocessableEntity, apierror.ValidationFailed)
	if again := movePost(t, api, staff, tenant, draft.Id, "submit", nil); again.ReviewNote != nil || again.SentBackBy != nil ||
		again.SentBackAt != nil || again.Status != oapi.SocialPostStatusPending {
		t.Errorf("submitted again = %+v", again)
	}

	// An owner approves it. With no time set, it is published at once.
	approved := movePost(t, api, owner, tenant, draft.Id, "approve", nil)
	if approved.ApprovedBy == nil || approved.ApprovedBy.Id != owner.id || approved.ApprovedAt == nil {
		t.Errorf("approved = %+v", approved)
	}
	published := waitForPost(t, api, staff, tenant, draft.Id, oapi.SocialPostStatusPublished)
	if published.ExternalId == nil || published.PublishedAt == nil || published.Failure != nil {
		t.Errorf("published = %+v", published)
	}
	onPage := testMeta.publishedOn(page.ExternalId)
	if len(onPage) != 1 || onPage[0].text != text || onPage[0].link != "" || onPage[0].page.Token == "" || onPage[0].id != *published.ExternalId {
		t.Fatalf("published on the Page = %+v", onPage)
	}
	// Published is done: it is not changed or approved again.
	requireError(t, call(t, api, staff, http.MethodPatch, postPath(tenant, draft.Id), map[string]any{"text": "Changed"}),
		http.StatusConflict, apierror.Conflict)
	requireError(t, call(t, api, owner, http.MethodPost, postPath(tenant, draft.Id)+"/approve", nil), http.StatusConflict, apierror.Conflict)

	// A post for later waits for its time, even if its job runs early.
	later := writePost(t, api, staff, tenant, map[string]any{
		"account_id": page.Id, "text": "Town hall next week.", "scheduled_for": time.Now().Add(time.Hour),
	})
	scheduled := movePost(t, api, admin, tenant, later.Id, "approve", nil)
	if scheduled.Status != oapi.SocialPostStatusScheduled || scheduled.ScheduledFor == nil {
		t.Fatalf("scheduled = %+v", scheduled)
	}
	if n := publishJobs(t, tenant, admin, later.Id, "UPDATE river.river_job SET scheduled_at = now()"); n != 1 {
		t.Fatalf("%d publish jobs", n)
	}
	waitFor(t, "the early job to wait again", func() bool {
		var waiting bool
		inTenantQuery(t, tenant, admin, "SELECT state = 'scheduled' AND scheduled_at > now() + interval '30 minutes' FROM river.river_job WHERE kind = 'social.publish' AND args->>'post_id' = $1",
			[]any{later.Id.String()}, &waiting)
		return waiting
	})
	if p := getPost(t, api, staff, tenant, later.Id); p.Status != oapi.SocialPostStatusScheduled || countPublished(page.ExternalId, later.Text) != 0 {
		t.Errorf("published early: %+v", p)
	}
	// Its time comes.
	inTenantAs(t, tenant, admin, "UPDATE social_posts SET scheduled_for = now() WHERE id = $1", later.Id)
	publishJobs(t, tenant, admin, later.Id, "UPDATE river.river_job SET scheduled_at = now()")
	waitForPost(t, api, staff, tenant, later.Id, oapi.SocialPostStatusPublished)
	if n := countPublished(page.ExternalId, later.Text); n != 1 {
		t.Errorf("published %d times", n)
	}

	// Changing a scheduled post sends it back to draft. Approved again,
	// it is published once: the first approval's job does nothing.
	twice := writePost(t, api, staff, tenant, map[string]any{
		"account_id": page.Id, "text": "Holiday hours.", "scheduled_for": time.Now().Add(time.Hour),
	})
	movePost(t, api, admin, tenant, twice.Id, "approve", nil)
	rec = call(t, api, staff, http.MethodPatch, postPath(tenant, twice.Id), map[string]any{"text": "Holiday hours: closed on the 25th."})
	requireStatus(t, rec, http.StatusOK)
	if p := decode[oapi.SocialPost](t, rec); p.Status != oapi.SocialPostStatusDraft || p.ApprovedBy != nil || p.ApprovedAt != nil {
		t.Errorf("changed after approval = %+v", p)
	}
	movePost(t, api, owner, tenant, twice.Id, "approve", nil)
	inTenantAs(t, tenant, admin, "UPDATE social_posts SET scheduled_for = now() WHERE id = $1", twice.Id)
	if n := publishJobs(t, tenant, admin, twice.Id, "UPDATE river.river_job SET scheduled_at = now()"); n != 2 {
		t.Fatalf("%d publish jobs, want 2", n)
	}
	waitForPost(t, api, staff, tenant, twice.Id, oapi.SocialPostStatusPublished)
	waitFor(t, "both jobs to finish", func() bool { return publishJobsLeft(t, tenant, admin, twice.Id) == 0 })
	if p := getPost(t, api, staff, tenant, twice.Id); p.Status != oapi.SocialPostStatusPublished || p.ApprovedBy.Id != owner.id ||
		countPublished(page.ExternalId, "Holiday hours: closed on the 25th.") != 1 || countPublished(page.ExternalId, "Holiday hours.") != 0 {
		t.Errorf("after both jobs = %+v", p)
	}

	// Meta refuses one: it is marked so, and changing it makes it a draft.
	refused := writePost(t, api, staff, tenant, map[string]any{"account_id": page.Id, "text": "rejected"})
	movePost(t, api, admin, tenant, refused.Id, "approve", nil)
	failed := waitForPost(t, api, staff, tenant, refused.Id, oapi.SocialPostStatusFailed)
	if failed.Failure == nil || *failed.Failure != oapi.SocialPostFailureRejected {
		t.Errorf("failed = %+v", failed)
	}
	rec = call(t, api, staff, http.MethodPatch, postPath(tenant, refused.Id), map[string]any{"text": "Fixed."})
	requireStatus(t, rec, http.StatusOK)
	if p := decode[oapi.SocialPost](t, rec); p.Status != oapi.SocialPostStatusDraft || p.Failure != nil {
		t.Errorf("changed after failing = %+v", p)
	}

	// Listing.
	rec = call(t, api, staff, http.MethodGet, postsPath(tenant)+"?status=published", nil)
	requireStatus(t, rec, http.StatusOK)
	if list := decode[oapi.SocialPostPage](t, rec).Data; len(list) != 3 || list[0].Id != twice.Id {
		t.Errorf("published posts = %+v", list)
	}
	rec = call(t, api, staff, http.MethodGet, postsPath(tenant)+"?limit=1&account_id="+page.Id.String(), nil)
	requireStatus(t, rec, http.StatusOK)
	if p := decode[oapi.SocialPostPage](t, rec); len(p.Data) != 1 || p.Page.NextCursor == nil {
		t.Errorf("a page of one = %+v", p)
	}
	requireError(t, call(t, api, staff, http.MethodGet, postsPath(tenant)+"?status=archived", nil), http.StatusBadRequest, apierror.BadRequest)
	requireError(t, call(t, api, staff, http.MethodGet, postsPath(tenant)+"?order=oldest", nil), http.StatusBadRequest, apierror.BadRequest)

	// Other tenants see none of it.
	outsider := newPlatformAdmin(t, api)
	campaign := createTenantOfKind(t, api, outsider, "Example Campaign", oapi.Campaign).Id
	requireError(t, call(t, api, outsider, http.MethodGet, postPath(tenant, draft.Id), nil), http.StatusNotFound, apierror.NotFound)
	requireError(t, call(t, api, outsider, http.MethodGet, postPath(campaign, draft.Id), nil), http.StatusNotFound, apierror.NotFound)
	requireError(t, call(t, api, outsider, http.MethodPost, postPath(campaign, refused.Id)+"/approve", nil), http.StatusNotFound, apierror.NotFound)
	requireError(t, call(t, api, outsider, http.MethodDelete, postPath(campaign, refused.Id), nil), http.StatusNotFound, apierror.NotFound)
	requireError(t, call(t, api, outsider, http.MethodPost, postsPath(campaign), map[string]any{"account_id": page.Id, "text": "Hi"}),
		http.StatusUnprocessableEntity, apierror.ValidationFailed)
	rec = call(t, api, outsider, http.MethodGet, postsPath(campaign), nil)
	requireStatus(t, rec, http.StatusOK)
	if n := len(decode[oapi.SocialPostPage](t, rec).Data); n != 0 {
		t.Errorf("the other tenant sees %d posts", n)
	}

	// Once the Page is disconnected, nothing more is approved for it.
	requireStatus(t, call(t, api, admin, http.MethodDelete, socialAccountsPath(tenant)+"/"+page.Id.String(), nil), http.StatusNoContent)
	requireError(t, call(t, api, admin, http.MethodPost, postPath(tenant, refused.Id)+"/approve", nil), http.StatusConflict, apierror.Conflict)
	requireError(t, call(t, api, staff, http.MethodPost, postsPath(tenant), map[string]any{"account_id": page.Id, "text": "Hi"}),
		http.StatusUnprocessableEntity, apierror.ValidationFailed)

	// Deleting.
	requireStatus(t, call(t, api, staff, http.MethodDelete, postPath(tenant, refused.Id), nil), http.StatusNoContent)
	requireError(t, call(t, api, staff, http.MethodGet, postPath(tenant, refused.Id), nil), http.StatusNotFound, apierror.NotFound)
	requireError(t, call(t, api, staff, http.MethodDelete, postPath(tenant, refused.Id), nil), http.StatusNotFound, apierror.NotFound)

	actions := auditActions(t, tenant, admin)
	for _, want := range []string{"social_post.created", "social_post.submitted", "social_post.rejected", "social_post.updated",
		"social_post.approved", "social_post.published", "social_post.failed", "social_post.deleted"} {
		if !slices.ContainsFunc(actions, func(a string) bool { return a == want || strings.HasPrefix(a, want+" ") }) {
			t.Errorf("audit log %v has no %s", actions, want)
		}
	}
}

// TestPostsInScheduleOrder pages through posts with the next to go out
// first: those with no time, then soonest first, across pages.
func TestPostsInScheduleOrder(t *testing.T) {
	api := newAPI(t, auth.Options{})
	tm := newTeam(t, api)
	staff := tm.people["staff"]
	tenant := tm.tenant.Id
	page := connectSocial(t, api, tm.people["admin"], tenant, "code-"+uuid.NewString()).Connected[0]

	base := time.Now().Add(24 * time.Hour).Truncate(time.Minute)
	write := func(text string, at *time.Time) uuid.UUID {
		body := map[string]any{"account_id": page.Id, "text": text}
		if at != nil {
			body["scheduled_for"] = at.UTC()
		}
		return writePost(t, api, staff, tenant, body).Id
	}
	in := func(h int) *time.Time { at := base.Add(time.Duration(h) * time.Hour); return &at }
	third := write("Third", in(3))
	first := write("First", in(1))
	whenApproved := write("When approved", nil)
	second := write("Second", in(2))
	alsoSecond := write("Also second", in(2))
	want := []uuid.UUID{whenApproved, first, second, alsoSecond, third}

	var got []uuid.UUID
	cursor := ""
	for range 10 {
		q := "?order=scheduled&status=draft&limit=2"
		if cursor != "" {
			q += "&cursor=" + cursor
		}
		rec := call(t, api, staff, http.MethodGet, postsPath(tenant)+q, nil)
		requireStatus(t, rec, http.StatusOK)
		p := decode[oapi.SocialPostPage](t, rec)
		for _, post := range p.Data {
			got = append(got, post.Id)
		}
		if p.Page.NextCursor == nil {
			break
		}
		cursor = *p.Page.NextCursor
	}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("by schedule = %v, want %v", got, want)
	}

	// The default is still newest first.
	rec := call(t, api, staff, http.MethodGet, postsPath(tenant), nil)
	requireStatus(t, rec, http.StatusOK)
	if list := decode[oapi.SocialPostPage](t, rec).Data; len(list) != 5 || list[0].Id != alsoSecond || list[4].Id != third {
		t.Errorf("newest first = %+v", list)
	}
}
