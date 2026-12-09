package e2e

import (
	"encoding/base64"
	"encoding/json"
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
	// Who sent it back, and when, read back through GetPost and the list.
	sentBack := func(what string, p oapi.SocialPost) {
		t.Helper()
		if p.SentBackBy == nil || p.SentBackBy.Id != admin.id || p.SentBackAt == nil || !p.SentBackAt.Equal(*back.SentBackAt) ||
			p.ReviewNote == nil || *p.ReviewNote != "Add the address, please." {
			t.Errorf("%s: sent back = %+v", what, p)
		}
	}
	sentBack("read", getPost(t, api, staff, tenant, draft.Id))
	listed := call(t, api, staff, http.MethodGet, postsPath(tenant)+"?status=draft", nil)
	requireStatus(t, listed, http.StatusOK)
	drafts := decode[oapi.SocialPostPage](t, listed).Data
	if i := slices.IndexFunc(drafts, func(p oapi.SocialPost) bool { return p.Id == draft.Id }); i < 0 {
		t.Errorf("the post sent back is not among the drafts")
	} else {
		sentBack("listed", drafts[i])
	}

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
	if len(onPage) != 1 || onPage[0].text != text || onPage[0].link != "" || onPage[0].target.Token == "" || onPage[0].id != *published.ExternalId {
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
	campaign := createTenantOfKind(t, api, outsider, "Example Campaign", oapi.TenantKindCampaign).Id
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

// postsPage reads one page of posts: their ids and the next cursor ("" on
// the last page).
func postsPage(t *testing.T, api http.Handler, as person, tenantID uuid.UUID, query, cursor string) ([]uuid.UUID, string) {
	t.Helper()
	q := "?" + query
	if cursor != "" {
		q += "&cursor=" + cursor
	}
	rec := call(t, api, as, http.MethodGet, postsPath(tenantID)+q, nil)
	requireStatus(t, rec, http.StatusOK)
	p := decode[oapi.SocialPostPage](t, rec)
	ids := make([]uuid.UUID, len(p.Data))
	for i, post := range p.Data {
		ids[i] = post.Id
	}
	next := ""
	if p.Page.NextCursor != nil {
		next = *p.Page.NextCursor
	}
	return ids, next
}

// allPosts reads every page of posts, limit at a time.
func allPosts(t *testing.T, api http.Handler, as person, tenantID uuid.UUID, query string, limit int) []uuid.UUID {
	t.Helper()
	var all []uuid.UUID
	cursor := ""
	for range 20 {
		ids, next := postsPage(t, api, as, tenantID, fmt.Sprintf("%s&limit=%d", query, limit), cursor)
		all = append(all, ids...)
		if next == "" {
			return all
		}
		cursor = next
	}
	t.Fatalf("%s: more than 20 pages", query)
	return nil
}

// forgeCursor is cursor with its id (its first 16 bytes) replaced.
func forgeCursor(t *testing.T, cursor string, id uuid.UUID) string {
	t.Helper()
	raw, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil || len(raw) < 16 {
		t.Fatalf("cursor %q: %v", cursor, err)
	}
	copy(raw, id[:])
	return base64.RawURLEncoding.EncodeToString(raw)
}

func asJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// TestPostsInScheduleOrder pages through posts with the next to go out
// first: those with no time, then soonest first, across pages, on each
// tab, while posts are moved or deleted between pages.
func TestPostsInScheduleOrder(t *testing.T) {
	api := newAPI(t, auth.Options{})
	tm := newTeam(t, api)
	admin, staff := tm.people["admin"], tm.people["staff"]
	tenant := tm.tenant.Id
	page := connectSocial(t, api, admin, tenant, "code-"+uuid.NewString()).Connected[0]

	base := time.Now().Add(24 * time.Hour).Truncate(time.Minute)
	write := func(text string, at *time.Time) uuid.UUID {
		body := map[string]any{"account_id": page.Id, "text": text}
		if at != nil {
			body["scheduled_for"] = at.UTC()
		}
		return writePost(t, api, staff, tenant, body).Id
	}
	in := func(h int) *time.Time { at := base.Add(time.Duration(h) * time.Hour); return &at }
	move := func(id uuid.UUID, at *time.Time) {
		t.Helper()
		requireStatus(t, call(t, api, staff, http.MethodPatch, postPath(tenant, id), map[string]any{"scheduled_for": at.UTC()}),
			http.StatusOK)
	}
	same := func(what string, got, want []uuid.UUID) {
		t.Helper()
		if fmt.Sprint(got) != fmt.Sprint(want) {
			t.Errorf("%s = %v, want %v", what, got, want)
		}
	}
	const drafts = "order=scheduled&status=draft"

	third := write("Third", in(3))
	first := write("First", in(1))
	whenApproved := write("When approved", nil)
	second := write("Second", in(2))
	alsoSecond := write("Also second", in(2))
	// Every page size; with 3, a page ends between the two at the same
	// time, which go in the order of their ids.
	for _, limit := range []int{1, 2, 3, 5, 10} {
		same(fmt.Sprintf("by schedule, %d a page", limit), allPosts(t, api, staff, tenant, drafts, limit),
			[]uuid.UUID{whenApproved, first, second, alsoSecond, third})
	}

	// The default is still newest first, and pages by id.
	same("newest first", allPosts(t, api, staff, tenant, "status=draft", 2), []uuid.UUID{alsoSecond, second, whenApproved, first, third})

	// The last post on a page is moved to next month before the next page
	// is read: the next page starts where the first one ended, skipping
	// nothing, and the moved post comes again at its new place.
	got, cursor := postsPage(t, api, staff, tenant, drafts+"&limit=2", "")
	same("page 1", got, []uuid.UUID{whenApproved, first})
	move(first, in(30*24))
	got, _ = postsPage(t, api, staff, tenant, drafts+"&limit=10", cursor)
	same("after moving the last post later", got, []uuid.UUID{second, alsoSecond, third, first})

	// Moved earlier, it is not read again, and nothing before it is
	// either.
	got, cursor = postsPage(t, api, staff, tenant, drafts+"&limit=3", "")
	same("page 1", got, []uuid.UUID{whenApproved, second, alsoSecond})
	move(alsoSecond, in(-12))
	got, _ = postsPage(t, api, staff, tenant, drafts+"&limit=10", cursor)
	same("after moving the last post earlier", got, []uuid.UUID{third, first})

	// Deleted, its cursor still works.
	got, cursor = postsPage(t, api, staff, tenant, drafts+"&limit=2", "")
	same("page 1", got, []uuid.UUID{whenApproved, alsoSecond})
	requireStatus(t, call(t, api, staff, http.MethodDelete, postPath(tenant, alsoSecond), nil), http.StatusNoContent)
	got, _ = postsPage(t, api, staff, tenant, drafts+"&limit=10", cursor)
	same("after deleting the last post", got, []uuid.UUID{second, third, first})
	got, newestCursor := postsPage(t, api, staff, tenant, "status=draft&limit=1", "")
	same("newest, page 1", got, []uuid.UUID{second})

	// Waiting for approval, and scheduled.
	soon := write("Soon", in(4))
	later := write("Later", in(5))
	alsoSoon := write("Also soon", in(4))
	asap := write("As soon as approved", nil)
	for _, id := range []uuid.UUID{soon, later, alsoSoon, asap} {
		movePost(t, api, staff, tenant, id, "submit", nil)
	}
	for _, limit := range []int{1, 2, 3} {
		same(fmt.Sprintf("waiting for approval, %d a page", limit),
			allPosts(t, api, staff, tenant, "order=scheduled&status=pending", limit), []uuid.UUID{asap, soon, alsoSoon, later})
	}
	// (Approving the one with no time would publish it at once; these
	// wait for times a day away, and no worker runs here.)
	for _, id := range []uuid.UUID{later, alsoSoon, soon} {
		movePost(t, api, admin, tenant, id, "approve", nil)
	}
	for _, limit := range []int{1, 2} {
		same(fmt.Sprintf("scheduled, %d a page", limit),
			allPosts(t, api, staff, tenant, "order=scheduled&status=scheduled", limit), []uuid.UUID{soon, alsoSoon, later})
	}

	// Cursors. Each order has its own: one from the other is refused, and
	// so is one naming no post of this tenant.
	_, scheduledCursor := postsPage(t, api, staff, tenant, drafts+"&limit=1", "")
	badCursor := func(query, cursor string) oapi.Error {
		t.Helper()
		return requireError(t, call(t, api, staff, http.MethodGet, postsPath(tenant)+"?"+query+"&cursor="+cursor, nil),
			http.StatusBadRequest, apierror.InvalidCursor)
	}
	badCursor(drafts, newestCursor)
	badCursor("status=draft", scheduledCursor)
	badCursor(drafts, "not-a-cursor")
	unknownScheduled := badCursor(drafts, forgeCursor(t, scheduledCursor, uuid.New()))
	unknownNewest := badCursor("status=draft", forgeCursor(t, newestCursor, uuid.New()))

	// Another tenant's cursors are refused just as one naming no post is,
	// and the other tenant's posts never show.
	outsider := newPlatformAdmin(t, api)
	campaign := createTenantOfKind(t, api, outsider, "Example Campaign", oapi.TenantKindCampaign).Id
	theirPage := connectSocial(t, api, outsider, campaign, "code-"+uuid.NewString()).Connected[0]
	var theirs []uuid.UUID
	for _, text := range []string{"Their first", "Their second"} {
		theirs = append(theirs, writePost(t, api, outsider, campaign, map[string]any{"account_id": theirPage.Id, "text": text}).Id)
	}
	_, theirScheduled := postsPage(t, api, outsider, campaign, drafts+"&limit=1", "")
	_, theirNewest := postsPage(t, api, outsider, campaign, "status=draft&limit=1", "")
	if asJSON(t, badCursor(drafts, theirScheduled)) != asJSON(t, unknownScheduled) {
		t.Errorf("another tenant's cursor is told apart from one naming no post")
	}
	if asJSON(t, badCursor("status=draft", theirNewest)) != asJSON(t, unknownNewest) {
		t.Errorf("another tenant's cursor is told apart from one naming no post")
	}
	for _, id := range allPosts(t, api, staff, tenant, "order=scheduled", 2) {
		if slices.Contains(theirs, id) {
			t.Errorf("the office sees the campaign's post %s", id)
		}
	}
	// And the other way: the office's cursor in the campaign.
	requireError(t, call(t, api, outsider, http.MethodGet, postsPath(campaign)+"?"+drafts+"&cursor="+scheduledCursor, nil),
		http.StatusBadRequest, apierror.InvalidCursor)
	same("the campaign's posts", allPosts(t, api, outsider, campaign, "status=draft", 1), []uuid.UUID{theirs[1], theirs[0]})
}
