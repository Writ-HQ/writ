package e2e

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"

	"github.com/Writ-HQ/writ/api/internal/apierror"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/files"
	"github.com/Writ-HQ/writ/api/internal/oapi"
	"github.com/Writ-HQ/writ/api/internal/social"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

// Pictures for posts (decision 0034). Every picture is made here, blocks
// of colour; every place, Page and person is fictional, and Meta is a
// stand-in or a fake Graph API.

const fictionalGPS = "FICTIONAL-GPS-45.4215N-75.6972W"

func mediaPath(tenantID uuid.UUID) string {
	return "/v1/tenants/" + tenantID.String() + "/social-media"
}

// picture is a w×h JPEG in one colour, with an EXIF segment holding
// fictionalGPS, as a phone's photo holds where it was taken.
func picture(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.Set(x, y, color.RGBA{R: 40, G: 120, B: 200, A: 255})
		}
	}
	var b bytes.Buffer
	if err := jpeg.Encode(&b, img, nil); err != nil {
		t.Fatal(err)
	}
	raw := b.Bytes()
	seg := append([]byte("Exif\x00\x00II*\x00\x08\x00\x00\x00\x00\x00\x00\x00\x00\x00"), fictionalGPS...)
	var out bytes.Buffer
	out.Write(raw[:2])
	out.Write([]byte{0xFF, 0xE1})
	_ = binary.Write(&out, binary.BigEndian, uint16(len(seg)+2)) //nolint:gosec // a short test segment
	out.Write(seg)
	out.Write(raw[2:])
	return out.Bytes()
}

func uploadPicture(t *testing.T, api http.Handler, as person, tenantID uuid.UUID, data []byte, contentType string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, mediaPath(tenantID), bytes.NewReader(data))
	req.Header.Set("Content-Type", contentType)
	req.Header.Set("Authorization", "Bearer "+as.token)
	req.Header.Set("X-Request-ID", "req-tenants")
	rec := httptest.NewRecorder()
	api.ServeHTTP(rec, req)
	return rec
}

func uploaded(t *testing.T, api http.Handler, as person, tenantID uuid.UUID, w, h int) oapi.SocialMedia {
	t.Helper()
	rec := uploadPicture(t, api, as, tenantID, picture(t, w, h), "image/jpeg")
	requireStatus(t, rec, http.StatusCreated)
	return decode[oapi.SocialMedia](t, rec)
}

func TestPostPictures(t *testing.T) {
	api := newAPI(t, auth.Options{})
	startMailWorker(t)
	tm := newTeam(t, api)
	owner, staff, volunteer := tm.people["owner"], tm.people["staff"], tm.people["volunteer"]
	tenant := tm.tenant.Id
	got := connectSocial(t, api, owner, tenant, "code-"+uuid.NewString())
	page, insta := got.Connected[0], got.Connected[1]

	// Staff upload a picture. Writ keeps a fresh JPEG without the EXIF,
	// so the place it was taken is not kept, nor ever published.
	front := uploaded(t, api, staff, tenant, 120, 90)
	if front.Width != 120 || front.Height != 90 || front.ContentType != oapi.SocialMediaContentTypeImagejpeg || front.ByteSize < 1 {
		t.Errorf("uploaded = %+v", front)
	}
	key := files.MediaKey(tenant, front.Id)
	kept, err := testFiles.Get(t.Context(), key)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(kept, []byte{0xFF, 0xD8, 0xFF}) || bytes.Contains(kept, []byte(fictionalGPS)) || bytes.Contains(kept, []byte("Exif")) {
		t.Error("the kept picture still holds its EXIF")
	}
	// Its file is a link that shows it, for five minutes.
	rec := call(t, api, staff, http.MethodGet, mediaPath(tenant)+"/"+front.Id.String()+"/file", nil)
	requireStatus(t, rec, http.StatusSeeOther)
	link, err := url.Parse(rec.Header().Get("Location"))
	if err != nil || link.Host != linkHost || link.Path != "/"+key || link.Query().Get("ttl") != "5m0s" ||
		link.Query().Get("filename") != "" || rec.Header().Get("Cache-Control") != "no-store" {
		t.Errorf("link = %s", rec.Header().Get("Location"))
	}

	// What is not a picture Writ takes, whatever its Content-Type says.
	for name, data := range map[string][]byte{
		"a GIF":         []byte("GIF89a\x01\x00\x01\x00\x00\x00\x00;"),
		"a spreadsheet": []byte("first,last\nAlex,Example\n"),
		"nothing":       nil,
		"too big":       append(picture(t, 8, 8), make([]byte, social.MaxPictureBytes)...),
	} {
		body := requireError(t, uploadPicture(t, api, staff, tenant, data, "image/jpeg"), http.StatusUnprocessableEntity, apierror.ValidationFailed)
		if body.Details == nil || len(*body.Details) != 1 || *(*body.Details)[0].Field != "file" {
			t.Errorf("%s: %+v", name, body)
		}
	}
	// Volunteers upload nothing and see nothing.
	requireError(t, uploadPicture(t, api, volunteer, tenant, picture(t, 8, 8), "image/jpeg"), http.StatusForbidden, apierror.PermissionDenied)
	requireError(t, call(t, api, volunteer, http.MethodGet, mediaPath(tenant)+"/"+front.Id.String()+"/file", nil),
		http.StatusForbidden, apierror.PermissionDenied)
	requireError(t, call(t, api, staff, http.MethodGet, mediaPath(tenant)+"/"+uuid.NewString()+"/file", nil),
		http.StatusNotFound, apierror.NotFound)

	// A Facebook post with two pictures, in order, with alternative text.
	inside := uploaded(t, api, staff, tenant, 90, 120)
	fbText := "Our new office is open. Come and see us."
	draft := writePost(t, api, staff, tenant, map[string]any{
		"account_id": page.Id, "text": fbText, "link": "https://example.org/office",
		"pictures": []map[string]any{
			{"media_id": front.Id, "alt_text": "The office's front door / La porte d'entrée du bureau"},
			{"media_id": inside.Id},
		},
	})
	if len(draft.Pictures) != 2 || draft.Pictures[0].MediaId != front.Id || draft.Pictures[0].AltText == nil ||
		draft.Pictures[1].MediaId != inside.Id || draft.Pictures[1].AltText != nil || draft.Pictures[1].Width != 90 {
		t.Fatalf("pictures = %+v", draft.Pictures)
	}
	// A picture is on one post at a time.
	requireError(t, call(t, api, staff, http.MethodPost, postsPath(tenant), map[string]any{
		"account_id": page.Id, "text": "Again", "pictures": []map[string]any{{"media_id": front.Id}},
	}), http.StatusUnprocessableEntity, apierror.ValidationFailed)
	// Reordered, and one taken off: the post is changed and is a draft.
	changed := decodePost(t, call(t, api, staff, http.MethodPatch, postPath(tenant, draft.Id), map[string]any{
		"pictures": []map[string]any{{"media_id": inside.Id}, {"media_id": front.Id, "alt_text": "The office's front door"}},
	}))
	if len(changed.Pictures) != 2 || changed.Pictures[0].MediaId != inside.Id || *changed.Pictures[1].AltText != "The office's front door" {
		t.Errorf("reordered = %+v", changed.Pictures)
	}
	if one := decodePost(t, call(t, api, staff, http.MethodPatch, postPath(tenant, draft.Id), map[string]any{
		"pictures": []map[string]any{{"media_id": front.Id}},
	})); len(one.Pictures) != 1 {
		t.Errorf("one picture = %+v", one.Pictures)
	}
	// The one taken off can go on another post.
	other := writePost(t, api, staff, tenant, map[string]any{
		"account_id": page.Id, "text": "Inside the office.", "pictures": []map[string]any{{"media_id": inside.Id}},
	})
	// Patching other fields keeps the pictures.
	if kept := decodePost(t, call(t, api, staff, http.MethodPatch, postPath(tenant, other.Id), map[string]any{"text": "Inside."})); len(kept.Pictures) != 1 {
		t.Errorf("pictures after a change of text = %+v", kept.Pictures)
	}
	if none := decodePost(t, call(t, api, staff, http.MethodPatch, postPath(tenant, other.Id), map[string]any{"pictures": []any{}})); len(none.Pictures) != 0 {
		t.Errorf("pictures after removing them = %+v", none.Pictures)
	}

	// Approved and published: Meta fetches each picture from a link that
	// works for half an hour.
	movePost(t, api, owner, tenant, draft.Id, "approve", nil)
	published := waitForPost(t, api, staff, tenant, draft.Id, oapi.SocialPostStatusPublished)
	var onPage []publishedPost
	for _, p := range testMeta.publishedOn(page.ExternalId) {
		if p.id == *published.ExternalId {
			onPage = append(onPage, p)
		}
	}
	if len(onPage) != 1 || len(onPage[0].pictures) != 1 || onPage[0].text != fbText || onPage[0].link != "https://example.org/office" {
		t.Fatalf("published = %+v", onPage)
	}
	pic, _ := url.Parse(onPage[0].pictures[0].URL)
	if pic.Path != "/"+key || pic.Query().Get("ttl") != "30m0s" {
		t.Errorf("Meta's link = %s", onPage[0].pictures[0].URL)
	}

	// Instagram: at least one picture, from 4:5 to 1.91:1.
	square, tall := uploaded(t, api, staff, tenant, 100, 100), uploaded(t, api, staff, tenant, 80, 100)
	wide := uploaded(t, api, staff, tenant, 200, 80)
	for name, body := range map[string]map[string]any{
		"no picture": {"account_id": insta.Id, "text": "Words only."},
		"too wide":   {"account_id": insta.Id, "text": "Wide.", "pictures": []map[string]any{{"media_id": wide.Id}}},
		"too long":   {"account_id": insta.Id, "text": strings.Repeat("a", 2201), "pictures": []map[string]any{{"media_id": square.Id}}},
	} {
		rec := call(t, api, staff, http.MethodPost, postsPath(tenant), body)
		if rec.Code != http.StatusUnprocessableEntity {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}
	// A Facebook post moved to Instagram is checked too.
	fb := writePost(t, api, staff, tenant, map[string]any{"account_id": page.Id, "text": "No picture."})
	requireError(t, call(t, api, staff, http.MethodPatch, postPath(tenant, fb.Id), map[string]any{"account_id": insta.Id}),
		http.StatusUnprocessableEntity, apierror.ValidationFailed)

	// A carousel of two, prepared and published once.
	igText := "Office hours on Instagram too. #community"
	carousel := writePost(t, api, staff, tenant, map[string]any{
		"account_id": insta.Id, "text": igText, "pictures": []map[string]any{
			{"media_id": square.Id, "alt_text": "The waiting room"}, {"media_id": tall.Id},
		},
	})
	if carousel.Platform != oapi.Instagram || len(carousel.Pictures) != 2 {
		t.Fatalf("carousel = %+v", carousel)
	}
	movePost(t, api, owner, tenant, carousel.Id, "approve", nil)
	igPost := waitForPost(t, api, staff, tenant, carousel.Id, oapi.SocialPostStatusPublished)
	onInsta := testMeta.publishedOn(insta.ExternalId)
	if len(onInsta) != 1 || onInsta[0].id != *igPost.ExternalId || onInsta[0].container == "" ||
		testMeta.containersFor(igText) != 1 {
		t.Fatalf("on Instagram = %+v, containers %d", onInsta, testMeta.containersFor(igText))
	}

	// Meta asks Writ to slow down after the container is made: the post
	// goes back to scheduled, and the same container is published, once.
	slow := "throttled once on Instagram"
	again := uploaded(t, api, staff, tenant, 100, 100)
	retried := writePost(t, api, staff, tenant, map[string]any{
		"account_id": insta.Id, "text": slow, "pictures": []map[string]any{{"media_id": again.Id}},
	})
	movePost(t, api, owner, tenant, retried.Id, "approve", nil)
	waitForPost(t, api, staff, tenant, retried.Id, oapi.SocialPostStatusPublished)
	if n, c := countPublished(insta.ExternalId, slow), testMeta.containersFor(slow); n != 1 || c != 1 {
		t.Errorf("published %d times from %d containers, want once from one", n, c)
	}
	// Meta asks Writ to slow down while the container is made: made again
	// and published once.
	prep := "prepare throttled once"
	another := uploaded(t, api, staff, tenant, 100, 100)
	prepared := writePost(t, api, staff, tenant, map[string]any{
		"account_id": insta.Id, "text": prep, "pictures": []map[string]any{{"media_id": another.Id}},
	})
	movePost(t, api, owner, tenant, prepared.Id, "approve", nil)
	waitForPost(t, api, staff, tenant, prepared.Id, oapi.SocialPostStatusPublished)
	if n := countPublished(insta.ExternalId, prep); n != 1 {
		t.Errorf("published %d times", n)
	}
}

func decodePost(t *testing.T, rec *httptest.ResponseRecorder) oapi.SocialPost {
	t.Helper()
	requireStatus(t, rec, http.StatusOK)
	return decode[oapi.SocialPost](t, rec)
}

// Pictures are the tenant's own: another tenant's member cannot see one,
// and a picture's id from another tenant cannot be attached.
func TestPicturesStayInTheirTenant(t *testing.T) {
	api := newAPI(t, auth.Options{})
	a, b := newTeam(t, api), newTeam(t, api)
	ownerA, ownerB := a.people["owner"], b.people["owner"]
	pageB := connectSocial(t, api, ownerB, b.tenant.Id, "code-"+uuid.NewString()).Connected[0]
	theirs := uploaded(t, api, ownerA, a.tenant.Id, 60, 60)

	// Through tenant A's path: not a member, so not found.
	requireError(t, call(t, api, ownerB, http.MethodGet, mediaPath(a.tenant.Id)+"/"+theirs.Id.String()+"/file", nil),
		http.StatusNotFound, apierror.NotFound)
	requireError(t, uploadPicture(t, api, ownerB, a.tenant.Id, picture(t, 8, 8), "image/jpeg"), http.StatusNotFound, apierror.NotFound)
	// Through tenant B's own path: no such picture there.
	requireError(t, call(t, api, ownerB, http.MethodGet, mediaPath(b.tenant.Id)+"/"+theirs.Id.String()+"/file", nil),
		http.StatusNotFound, apierror.NotFound)
	// Attached to tenant B's post: refused, and nothing is written.
	body := requireError(t, call(t, api, ownerB, http.MethodPost, postsPath(b.tenant.Id), map[string]any{
		"account_id": pageB.Id, "text": "Not ours.", "pictures": []map[string]any{{"media_id": theirs.Id}},
	}), http.StatusUnprocessableEntity, apierror.ValidationFailed)
	if body.Details == nil || *(*body.Details)[0].Field != "pictures" {
		t.Errorf("body = %+v", body)
	}
	draft := writePost(t, api, ownerB, b.tenant.Id, map[string]any{"account_id": pageB.Id, "text": "Ours."})
	requireError(t, call(t, api, ownerB, http.MethodPatch, postPath(b.tenant.Id, draft.Id), map[string]any{
		"pictures": []map[string]any{{"media_id": theirs.Id}},
	}), http.StatusUnprocessableEntity, apierror.ValidationFailed)
	if p := getPost(t, api, ownerB, b.tenant.Id, draft.Id); len(p.Pictures) != 0 || p.Text != "Ours." {
		t.Errorf("tenant B's post = %+v", p)
	}
	// Tenant A's picture is still on no post, and still tenant A's.
	if rec := call(t, api, ownerA, http.MethodGet, mediaPath(a.tenant.Id)+"/"+theirs.Id.String()+"/file", nil); rec.Code != http.StatusSeeOther {
		t.Errorf("tenant A's own picture: %d", rec.Code)
	}
}

// A development server, whose files are in a folder, sends the picture
// itself.
func TestPictureFromAFolder(t *testing.T) {
	api := newAPIFull(t, auth.Options{}, tenants.Options{}, testFiles)
	tm := newTeam(t, api)
	staff := tm.people["staff"]
	media := uploaded(t, api, staff, tm.tenant.Id, 30, 20)
	rec := call(t, api, staff, http.MethodGet, mediaPath(tm.tenant.Id)+"/"+media.Id.String()+"/file", nil)
	requireStatus(t, rec, http.StatusOK)
	if rec.Header().Get("Content-Type") != "image/jpeg" || rec.Header().Get("Cache-Control") != "no-store" ||
		!bytes.HasPrefix(rec.Body.Bytes(), []byte{0xFF, 0xD8, 0xFF}) || bytes.Contains(rec.Body.Bytes(), []byte(fictionalGPS)) {
		t.Errorf("%v %d bytes", rec.Header(), rec.Body.Len())
	}
}

// fakeInstagram stands in for graph.facebook.com's Instagram content
// publishing, for the publishing job with the real Graph client.
type fakeInstagram struct {
	mu         sync.Mutex
	containers int
	statuses   []string // answered in turn; the last one again after
	publishes  int
	// throttleFirst makes the first media_publish answer with a rate
	// limit: nothing is published.
	throttleFirst bool
	published     int
}

func (f *fakeInstagram) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	switch {
	case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/media"):
		f.containers++
		_, _ = fmt.Fprintf(w, `{"id":"1790000000000%04d"}`, f.containers)
	case r.Method == http.MethodGet:
		st := f.statuses[0]
		if len(f.statuses) > 1 {
			f.statuses = f.statuses[1:]
		}
		_, _ = fmt.Fprintf(w, `{"status_code":%q}`, st)
	case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/media_publish"):
		f.publishes++
		if f.throttleFirst && f.publishes == 1 {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = fmt.Fprint(w, `{"error":{"type":"OAuthException","code":4,"fbtrace_id":"Fake"}}`)
			return
		}
		f.published++
		_, _ = fmt.Fprintf(w, `{"id":"1795000000000%04d"}`, f.published)
	default:
		w.WriteHeader(http.StatusNotFound)
		_, _ = fmt.Fprint(w, `{"error":{"type":"GraphMethodException","code":100}}`)
	}
}

func (f *fakeInstagram) counts() (containers, publishes, published int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.containers, f.publishes, f.published
}

// approvedInstagramPost writes an Instagram post with a picture and has an
// owner approve it, and returns the publishing job's arguments. No worker
// runs in the tests that use it: they work the job themselves.
func approvedInstagramPost(t *testing.T, api http.Handler, tm team, insta oapi.SocialAccount, text string) social.PublishArgs {
	t.Helper()
	media := uploaded(t, api, tm.people["staff"], tm.tenant.Id, 100, 100)
	p := writePost(t, api, tm.people["staff"], tm.tenant.Id, map[string]any{
		"account_id": insta.Id, "text": text, "pictures": []map[string]any{{"media_id": media.Id, "alt_text": "The waiting room"}},
	})
	approved := movePost(t, api, tm.people["owner"], tm.tenant.Id, p.Id, "approve", nil)
	return social.PublishArgs{TenantID: tm.tenant.Id, PostID: p.Id, ApprovedAt: *approved.ApprovedAt}
}

func workPublish(t *testing.T, w *social.PublishWorker, args social.PublishArgs, attempt int) error {
	t.Helper()
	return w.Work(t.Context(), &river.Job[social.PublishArgs]{
		JobRow: &rivertype.JobRow{Attempt: attempt, MaxAttempts: 10}, Args: args,
	})
}

// postContainer reads the container kept on a post.
func postContainer(t *testing.T, tm team, postID uuid.UUID) *string {
	t.Helper()
	var c *string
	inTenantQuery(t, tm.tenant.Id, tm.people["owner"], "SELECT container_id FROM social_posts WHERE id = $1", []any{postID}, &c)
	return c
}

func isSnooze(err error) bool {
	var s *river.JobSnoozeError
	return errors.As(err, &s)
}

// Instagram's two steps with the real Graph client, against a fake Graph
// API: a container is made once and kept, retries go on with it, and the
// post is published once.
func TestInstagramTwoStepsPublishOnce(t *testing.T) {
	api := newAPI(t, auth.Options{})
	tm := newTeam(t, api)
	insta := connectSocial(t, api, tm.people["owner"], tm.tenant.Id, "code-"+uuid.NewString()).Connected[1]
	fake := &fakeInstagram{statuses: []string{"IN_PROGRESS", "FINISHED"}, throttleFirst: true}
	srv := httptest.NewServer(fake)
	t.Cleanup(srv.Close)
	graph := social.NewGraph("1234567890123", "test-app-secret-not-real", "")
	graph.BaseURL = srv.URL
	w := &social.PublishWorker{DB: db.App, Meta: graph, Sealer: testSealer(t), Files: linkStore{testFiles}}

	args := approvedInstagramPost(t, api, tm, insta, "Two steps, once.")
	// 1: the container is made and kept; not ready, so the job waits.
	if err := workPublish(t, w, args, 1); !isSnooze(err) {
		t.Fatalf("first run = %v, want a snooze", err)
	}
	kept := postContainer(t, tm, args.PostID)
	if c, p, _ := fake.counts(); c != 1 || p != 0 || kept == nil || *kept != "17900000000000001" {
		t.Fatalf("after the first run: %d containers, %d publishes, kept %v", c, p, kept)
	}
	if st := getPost(t, api, tm.people["owner"], tm.tenant.Id, args.PostID).Status; st != oapi.SocialPostStatusScheduled {
		t.Errorf("status = %s", st)
	}
	// 2: ready; Meta asks Writ to slow down at publishing, so nothing is
	// published and the post is put back, its container kept.
	if err := workPublish(t, w, args, 1); err == nil || !errors.Is(err, social.ErrThrottled) {
		t.Fatalf("second run = %v, want throttled", err)
	}
	if st := getPost(t, api, tm.people["owner"], tm.tenant.Id, args.PostID).Status; st != oapi.SocialPostStatusScheduled {
		t.Errorf("status after the throttle = %s", st)
	}
	if c := postContainer(t, tm, args.PostID); c == nil || *c != *kept {
		t.Errorf("container after the throttle = %v", c)
	}
	// 3: the same container is published.
	if err := workPublish(t, w, args, 2); err != nil {
		t.Fatal(err)
	}
	post := getPost(t, api, tm.people["owner"], tm.tenant.Id, args.PostID)
	if post.Status != oapi.SocialPostStatusPublished || post.ExternalId == nil || *post.ExternalId != "17950000000000001" {
		t.Errorf("post = %+v", post)
	}
	// 4: the job run again (a duplicate, a retry) publishes nothing more.
	if err := workPublish(t, w, args, 3); err != nil {
		t.Fatal(err)
	}
	if c, p, n := fake.counts(); c != 1 || p != 2 || n != 1 {
		t.Errorf("%d containers, %d publish calls, %d published; want 1, 2 (one throttled), 1", c, p, n)
	}

	// A worker that stopped mid-publish leaves the post publishing: the
	// next run marks it failed (unknown) and never publishes it.
	stopped := approvedInstagramPost(t, api, tm, insta, "Stopped mid-call.")
	fake.mu.Lock()
	fake.statuses = []string{"FINISHED"}
	fake.mu.Unlock()
	err := database.WithTenant(t.Context(), db.App, tm.tenant.Id, tm.people["owner"].id, func(tx pgx.Tx) error {
		_, err := tx.Exec(t.Context(), "UPDATE social_posts SET status = 'publishing' WHERE id = $1", stopped.PostID)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	_, before, _ := fake.counts()
	if err := workPublish(t, w, stopped, 2); err != nil {
		t.Fatal(err)
	}
	p := getPost(t, api, tm.people["owner"], tm.tenant.Id, stopped.PostID)
	if p.Status != oapi.SocialPostStatusFailed || p.Failure == nil || *p.Failure != oapi.SocialPostFailureUnknown {
		t.Errorf("stopped post = %+v", p)
	}
	if _, after, _ := fake.counts(); after != before {
		t.Errorf("%d more publish calls", after-before)
	}

	// An expired container is forgotten and another made.
	expired := approvedInstagramPost(t, api, tm, insta, "Expired, made again.")
	fake.mu.Lock()
	fake.statuses = []string{"EXPIRED", "FINISHED"}
	fake.mu.Unlock()
	if err := workPublish(t, w, expired, 1); !isSnooze(err) {
		t.Fatalf("expired run = %v, want a snooze", err)
	}
	if c := postContainer(t, tm, expired.PostID); c != nil {
		t.Errorf("an expired container was kept: %s", *c)
	}
	if err := workPublish(t, w, expired, 1); err != nil {
		t.Fatal(err)
	}
	if st := getPost(t, api, tm.people["owner"], tm.tenant.Id, expired.PostID).Status; st != oapi.SocialPostStatusPublished {
		t.Errorf("status = %s", st)
	}

	// A post changed while its container was waiting forgets it: the old
	// job does nothing, and the container is never published.
	changed := approvedInstagramPost(t, api, tm, insta, "Changed while waiting.")
	fake.mu.Lock()
	fake.statuses = []string{"IN_PROGRESS"}
	fake.mu.Unlock()
	if err := workPublish(t, w, changed, 1); !isSnooze(err) {
		t.Fatalf("run = %v, want a snooze", err)
	}
	decodePost(t, call(t, api, tm.people["staff"], http.MethodPatch, postPath(tm.tenant.Id, changed.PostID), map[string]any{"text": "Changed."}))
	if c := postContainer(t, tm, changed.PostID); c != nil {
		t.Errorf("the change kept the container %s", *c)
	}
	_, before, _ = fake.counts()
	if err := workPublish(t, w, changed, 1); err != nil {
		t.Fatal(err)
	}
	if _, after, _ := fake.counts(); after != before {
		t.Error("the old approval's job published")
	}
}
