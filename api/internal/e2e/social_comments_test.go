package e2e

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"

	"github.com/Writ-HQ/writ/api/internal/apierror"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/oapi"
	"github.com/Writ-HQ/writ/api/internal/social"
)

// Comments on the Pages' and Instagram accounts' posts (decision 0035).
// Everyone is fictional, and Meta is the stand-in or a fake Graph API.

// commentCall is a reply to a comment, or a comment hidden, shown or
// deleted, as recordingMeta took it.
type commentCall struct {
	action string
	on     social.CommentTarget
	text   string
	id     string
}

var commentSeq atomic.Int64

// metaNumber is a new number of the shape Meta gives posts and comments.
func metaNumber() string {
	return strconv.FormatInt(700_000_000_000_000+time.Now().UnixNano()%100_000_000_000_000/1000*1000+commentSeq.Add(1)%1000, 10)
}

func (m *recordingMeta) ReplyComment(_ context.Context, on social.CommentTarget, text string) (string, error) {
	switch text {
	case "rejected":
		return "", social.ErrRejected
	case "token expired":
		return "", metaTokenExpired
	}
	id := metaNumber()
	if i := strings.LastIndexByte(on.CommentID, '_'); i >= 0 {
		id = on.CommentID[:i] + "_" + id
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.commentCalls = append(m.commentCalls, commentCall{action: "reply", on: on, text: text, id: id})
	return id, nil
}

func (m *recordingMeta) HideComment(_ context.Context, on social.CommentTarget, hidden bool) error {
	action := "hide"
	if !hidden {
		action = "unhide"
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.commentCalls = append(m.commentCalls, commentCall{action: action, on: on})
	return nil
}

func (m *recordingMeta) DeleteComment(_ context.Context, on social.CommentTarget) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.commentCalls = append(m.commentCalls, commentCall{action: "delete", on: on})
	return nil
}

// commentCallsOn returns what was done to a comment, by Meta's id.
func (m *recordingMeta) commentCallsOn(commentID string) []commentCall {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []commentCall
	for _, c := range m.commentCalls {
		if c.on.CommentID == commentID {
			out = append(out, c)
		}
	}
	return out
}

// A Page's feed as Meta sends it (Page webhook reference, feed field): a
// post by the Page and a reaction, which Writ ignores, and a comment,
// with its text's non-ASCII characters escaped as Meta escapes them.
const feedWebhookFixture = `{"object":"page","entry":[{"id":"{PAGE}","time":{NOW},"changes":[
{"field":"feed","value":{"item":"status","verb":"add","post_id":"{PAGE}_{POST}","from":{"id":"{PAGE}","name":"Example Office"},"message":"Office hours this week","created_time":{T0}}},
{"field":"feed","value":{"from":{"id":"{PSID}","name":"Avery Ouellet"},"post":{"status_type":"mobile_status_update","is_published":true,"updated_time":"2026-12-04T15:00:00+0000","permalink_url":"https://www.facebook.com/{PAGE}/posts/{POST}","promotion_status":"inactive","id":"{PAGE}_{POST}"},"message":"Est-ce que le bureau est ouvert le 26 décembre ?","post_id":"{PAGE}_{POST}","comment_id":"{POST}_{C1}","created_time":{T1},"item":"comment","parent_id":"{PAGE}_{POST}","verb":"add"}},
{"field":"feed","value":{"item":"reaction","verb":"add","reaction_type":"like","post_id":"{PAGE}_{POST}","from":{"id":"{PSID2}","name":"Sam Tremblay"},"created_time":{T1}}}
]}]}`

// An Instagram comment as Meta sends it with Facebook Login (Instagram
// webhook examples, comments field).
const instagramCommentFixture = `{"object":"instagram","entry":[{"id":"{IG}","time":{NOW},"changes":[
{"field":"comments","value":{"from":{"id":"{IGSID}","username":"sam.tremblay.example"},"media":{"id":"{MEDIA}","media_product_type":"FEED"},"comment_id":"{IGC1}","text":"Thank you for visiting our school! 🙏"}}
]}]}`

// postFeed sends one feed change for a Page.
func postFeed(t *testing.T, api http.Handler, pageID string, value map[string]any) {
	t.Helper()
	body, err := json.Marshal(map[string]any{"object": "page", "entry": []map[string]any{{
		"id": pageID, "time": time.Now().Unix(), "changes": []map[string]any{{"field": "feed", "value": value}},
	}}})
	if err != nil {
		t.Fatal(err)
	}
	requireStatus(t, postRawWebhook(t, api, body, metaSecret), http.StatusOK)
}

func commentsPath(tenantID, threadID uuid.UUID) string {
	return threadPath(tenantID, threadID) + "/comments"
}

func listComments(t *testing.T, api http.Handler, as person, tenantID, threadID uuid.UUID) []oapi.SocialComment {
	t.Helper()
	rec := call(t, api, as, http.MethodGet, commentsPath(tenantID, threadID)+"?limit=100", nil)
	requireStatus(t, rec, http.StatusOK)
	return decode[oapi.SocialCommentPage](t, rec).Data
}

func inboxSummary(t *testing.T, api http.Handler, as person, tenantID uuid.UUID) oapi.InboxSummary {
	t.Helper()
	rec := call(t, api, as, http.MethodGet, "/v1/tenants/"+tenantID.String()+"/inbox-summary", nil)
	requireStatus(t, rec, http.StatusOK)
	return decode[oapi.InboxSummary](t, rec)
}

// commentByText finds a comment in a thread by its text.
func commentByText(t *testing.T, comments []oapi.SocialComment, text string) oapi.SocialComment {
	t.Helper()
	for _, c := range comments {
		if c.Text != nil && *c.Text == text {
			return c
		}
	}
	t.Fatalf("no comment %q in %+v", text, comments)
	return oapi.SocialComment{}
}

func waitForComment(t *testing.T, api http.Handler, as person, tenantID, threadID, id uuid.UUID, ok func(c oapi.SocialComment) bool) oapi.SocialComment {
	t.Helper()
	var got oapi.SocialComment
	waitFor(t, "a comment", func() bool {
		for _, c := range listComments(t, api, as, tenantID, threadID) {
			if c.Id == id {
				got = c
				return ok(c)
			}
		}
		return false
	})
	return got
}

func moderate(t *testing.T, api http.Handler, as person, tenantID, threadID, commentID uuid.UUID, action string) *httptest.ResponseRecorder {
	t.Helper()
	return call(t, api, as, http.MethodPost, commentsPath(tenantID, threadID)+"/"+commentID.String()+"/moderation",
		map[string]any{"action": action})
}

func connectedPair(t *testing.T, api http.Handler, as person, tenantID uuid.UUID) (page, ig oapi.SocialAccount) {
	t.Helper()
	for _, a := range connectSocial(t, api, as, tenantID, "code-"+uuid.NewString()).Connected {
		switch a.Platform {
		case oapi.Facebook:
			page = a
		case oapi.Instagram:
			ig = a
		}
	}
	return page, ig
}

func TestSocialComments(t *testing.T) {
	api := newAPI(t, auth.Options{})
	startWorker(t)
	tm := newTeam(t, api)
	admin, staff, volunteer := tm.people["admin"], tm.people["staff"], tm.people["volunteer"]
	tenant := tm.tenant.Id
	page, ig := connectedPair(t, api, admin, tenant)

	base, _ := strconv.ParseInt(participantID(), 10, 64)
	avery, sam := strconv.FormatInt(base, 10), strconv.FormatInt(base+1, 10)
	post, media := metaNumber(), metaNumber()
	c1, igc1 := post+"_"+metaNumber(), metaNumber()
	now := time.Now()
	r := strings.NewReplacer("{PAGE}", page.ExternalId, "{IG}", ig.ExternalId, "{PSID}", avery, "{PSID2}", sam,
		"{IGSID}", sam, "{POST}", post, "{C1}", strings.TrimPrefix(c1, post+"_"), "{MEDIA}", media, "{IGC1}", igc1,
		"{NOW}", strconv.FormatInt(now.UnixMilli(), 10), "{T0}", strconv.FormatInt(now.Add(-time.Hour).Unix(), 10),
		"{T1}", strconv.FormatInt(now.Add(-30*time.Minute).Unix(), 10))
	feedBody, igBody := []byte(r.Replace(feedWebhookFixture)), []byte(r.Replace(instagramCommentFixture))
	for _, body := range [][]byte{feedBody, igBody} {
		requireStatus(t, postRawWebhook(t, api, body, metaSecret), http.StatusOK)
		// Meta sends again when unsure: kept once.
		requireStatus(t, postRawWebhook(t, api, body, metaSecret), http.StatusOK)
		requireStatus(t, postRawWebhook(t, api, body, "another-secret"), http.StatusForbidden)
	}

	// Two comment threads, no conversations; both count as unread, and
	// the summary says they are comments.
	threads := listThreads(t, api, staff, tenant, "?kind=comments")
	if len(threads) != 2 {
		t.Fatalf("comment threads = %+v", threads)
	}
	if n := len(listThreads(t, api, staff, tenant, "?kind=messages")); n != 0 {
		t.Errorf("conversations = %d, want 0", n)
	}
	requireError(t, call(t, api, staff, http.MethodGet, threadsPath(tenant)+"?kind=posts", nil), http.StatusBadRequest, apierror.BadRequest)
	if s := inboxSummary(t, api, staff, tenant); s.Unread != 2 || s.Comments != 2 || s.Messages != 0 {
		t.Errorf("summary = %+v", s)
	}
	var fbThread, igThread oapi.SocialThread
	for _, th := range threads {
		if th.Platform == oapi.Facebook {
			fbThread = th
		} else {
			igThread = th
		}
	}
	wantURL := "https://www.facebook.com/" + page.ExternalId + "/posts/" + post
	if fbThread.Kind != oapi.Comments || fbThread.PostId == nil || *fbThread.PostId != page.ExternalId+"_"+post ||
		fbThread.PostUrl == nil || *fbThread.PostUrl != wantURL || fbThread.ParticipantName == nil ||
		*fbThread.ParticipantName != "Avery Ouellet" || fbThread.ReplyUntil != nil || !fbThread.Unread ||
		fbThread.Preview == nil || *fbThread.Preview != "Est-ce que le bureau est ouvert le 26 décembre ?" {
		t.Errorf("Facebook comment thread = %+v", fbThread)
	}
	if igThread.PostId == nil || *igThread.PostId != media || igThread.PostUrl != nil || igThread.ParticipantName == nil ||
		*igThread.ParticipantName != "sam.tremblay.example" || igThread.AccountId != ig.Id {
		t.Errorf("Instagram comment thread = %+v", igThread)
	}
	comments := listComments(t, api, staff, tenant, fbThread.Id)
	if len(comments) != 1 || comments[0].Direction != oapi.In || comments[0].Status != oapi.SocialMessageStatusReceived ||
		comments[0].Hidden || comments[0].RemovedAt != nil || comments[0].ReplyTo != nil {
		t.Fatalf("comments = %+v", comments)
	}
	first := comments[0]
	// A comment thread has no messages, and a conversation no comments.
	requireError(t, call(t, api, staff, http.MethodGet, threadPath(tenant, fbThread.Id)+"/messages", nil), http.StatusNotFound, apierror.NotFound)
	requireError(t, call(t, api, staff, http.MethodPost, threadPath(tenant, fbThread.Id)+"/messages", map[string]any{"text": "Hi"}),
		http.StatusNotFound, apierror.NotFound)
	hello := metaMessage{from: participantID(), to: page.ExternalId, mid: "m_" + uuid.NewString(), text: "A message, not a comment"}
	requireStatus(t, postWebhook(t, api, "page", page.ExternalId, metaSecret, hello), http.StatusOK)
	conversation := listThreads(t, api, staff, tenant, "?kind=messages")[0]
	requireError(t, call(t, api, staff, http.MethodGet, commentsPath(tenant, conversation.Id), nil), http.StatusNotFound, apierror.NotFound)
	if s := inboxSummary(t, api, staff, tenant); s.Unread != 3 || s.Comments != 2 || s.Messages != 1 {
		t.Errorf("summary with a conversation = %+v", s)
	}

	// Avery comments again on the same post (same thread), and on another
	// post (a thread of its own).
	postFeed(t, api, page.ExternalId, map[string]any{
		"item": "comment", "verb": "add", "comment_id": post + "_" + metaNumber(), "post_id": page.ExternalId + "_" + post,
		"parent_id": page.ExternalId + "_" + post, "from": map[string]any{"id": avery, "name": "Avery Ouellet"},
		"message": "And on the 27th?", "created_time": time.Now().Unix(),
	})
	other := metaNumber()
	postFeed(t, api, page.ExternalId, map[string]any{
		"item": "comment", "verb": "add", "comment_id": other + "_" + metaNumber(), "post_id": page.ExternalId + "_" + other,
		"parent_id": page.ExternalId + "_" + other, "from": map[string]any{"id": avery, "name": "Avery Ouellet"},
		"message": "Great news.", "created_time": time.Now().Unix(),
	})
	if n := len(listComments(t, api, staff, tenant, fbThread.Id)); n != 2 {
		t.Errorf("Avery's thread has %d comments, want 2", n)
	}
	if n := len(listThreads(t, api, staff, tenant, "?kind=comments")); n != 3 {
		t.Errorf("comment threads = %d, want 3", n)
	}
	second := commentByText(t, listComments(t, api, staff, tenant, fbThread.Id), "And on the 27th?")

	// Linked to a person by hand, as conversations are.
	alex := addPerson(t, api, staff, tenant, map[string]any{"first_name": "Avery", "last_name": "Ouellet"})
	rec := call(t, api, staff, http.MethodPatch, threadPath(tenant, fbThread.Id), map[string]any{"person_id": alex.Id})
	requireStatus(t, rec, http.StatusOK)
	if th := decode[oapi.SocialThread](t, rec); th.Person == nil || th.Person.Id != alex.Id {
		t.Errorf("linked thread = %+v", th)
	}
	if n := len(listThreads(t, api, staff, tenant, "?kind=comments&person_id="+alex.Id.String())); n != 1 {
		t.Errorf("Alex's comment threads = %d", n)
	}

	// Volunteers see none of it.
	requireError(t, call(t, api, volunteer, http.MethodGet, commentsPath(tenant, fbThread.Id), nil), http.StatusForbidden, apierror.PermissionDenied)
	requireError(t, call(t, api, volunteer, http.MethodPost, commentsPath(tenant, fbThread.Id),
		map[string]any{"reply_to": first.Id, "text": "Hi"}), http.StatusForbidden, apierror.PermissionDenied)
	requireError(t, moderate(t, api, volunteer, tenant, fbThread.Id, first.Id, "hide"), http.StatusForbidden, apierror.PermissionDenied)

	// Staff reply publicly; the worker sends it once, to the comment.
	reply := "Oui, de 9 h à 17 h."
	rec = call(t, api, staff, http.MethodPost, commentsPath(tenant, fbThread.Id), map[string]any{"reply_to": first.Id, "text": reply})
	requireStatus(t, rec, http.StatusAccepted)
	queued := decode[oapi.SocialComment](t, rec)
	if queued.Direction != oapi.Out || queued.Status != oapi.SocialMessageStatusQueued || queued.ReplyTo == nil ||
		*queued.ReplyTo != first.Id || queued.SentBy == nil || queued.SentBy.Id != staff.id {
		t.Errorf("queued reply = %+v", queued)
	}
	waitForComment(t, api, staff, tenant, fbThread.Id, queued.Id, func(c oapi.SocialComment) bool {
		return c.Status == oapi.SocialMessageStatusSent
	})
	calls := testMeta.commentCallsOn(c1)
	if len(calls) != 1 || calls[0].action != "reply" || calls[0].text != reply || calls[0].on.AccountID != page.ExternalId ||
		calls[0].on.Platform != social.Facebook || calls[0].on.Token == "" {
		t.Fatalf("calls on the comment = %+v", calls)
	}
	if th := getThread(t, api, staff, tenant, fbThread.Id); th.Unread {
		t.Error("replying should mark the thread read")
	}
	// Meta sends the Page's reply back in the feed: it is the same one.
	// One made in Meta's own tools is added, as the Page's.
	own := map[string]any{"item": "comment", "verb": "add", "comment_id": calls[0].id, "post_id": page.ExternalId + "_" + post,
		"parent_id": c1, "from": map[string]any{"id": page.ExternalId, "name": "Example Office"}, "message": reply,
		"created_time": time.Now().Unix()}
	postFeed(t, api, page.ExternalId, own)
	suite := map[string]any{"item": "comment", "verb": "add", "comment_id": post + "_" + metaNumber(), "post_id": page.ExternalId + "_" + post,
		"parent_id": c1, "from": map[string]any{"id": page.ExternalId, "name": "Example Office"}, "message": "Sent from Business Suite.",
		"created_time": time.Now().Unix()}
	postFeed(t, api, page.ExternalId, suite)
	// The Page's own comment on its post, answering no one, is no one's.
	postFeed(t, api, page.ExternalId, map[string]any{"item": "comment", "verb": "add", "comment_id": post + "_" + metaNumber(),
		"post_id": page.ExternalId + "_" + post, "parent_id": page.ExternalId + "_" + post,
		"from": map[string]any{"id": page.ExternalId, "name": "Example Office"}, "message": "Thanks, everyone!"})
	comments = listComments(t, api, staff, tenant, fbThread.Id)
	if len(comments) != 4 {
		t.Fatalf("after the Page's comments, comments = %+v", comments)
	}
	fromSuite := commentByText(t, comments, "Sent from Business Suite.")
	if fromSuite.Direction != oapi.Out || fromSuite.Status != oapi.SocialMessageStatusSent || fromSuite.SentBy != nil ||
		fromSuite.ReplyTo == nil || *fromSuite.ReplyTo != first.Id {
		t.Errorf("the reply from Meta's tools = %+v", fromSuite)
	}
	if th := getThread(t, api, staff, tenant, fbThread.Id); th.Unread {
		t.Error("the Page's own comments marked the thread unread")
	}

	// Avery edits the first comment: the text changes, and it is new to
	// read.
	postFeed(t, api, page.ExternalId, map[string]any{"item": "comment", "verb": "edited", "comment_id": c1,
		"post_id": page.ExternalId + "_" + post, "from": map[string]any{"id": avery, "name": "Avery Ouellet"},
		"message": "Est-ce ouvert le 26 ou le 27 ?"})
	edited := commentByText(t, listComments(t, api, staff, tenant, fbThread.Id), "Est-ce ouvert le 26 ou le 27 ?")
	if edited.Id != first.Id || edited.EditedAt == nil {
		t.Errorf("edited = %+v", edited)
	}
	if th := getThread(t, api, staff, tenant, fbThread.Id); !th.Unread {
		t.Error("an edit should mark the thread unread")
	}

	// Hiding and showing: staff may; the worker does it on Meta.
	rec = moderate(t, api, staff, tenant, fbThread.Id, second.Id, "hide")
	requireStatus(t, rec, http.StatusAccepted)
	if c := decode[oapi.SocialComment](t, rec); c.Moderation == nil || *c.Moderation != oapi.Hide || c.Hidden {
		t.Errorf("asked to hide = %+v", c)
	}
	waitForComment(t, api, staff, tenant, fbThread.Id, second.Id, func(c oapi.SocialComment) bool {
		return c.Hidden && c.Moderation == nil
	})
	requireStatus(t, moderate(t, api, staff, tenant, fbThread.Id, second.Id, "unhide"), http.StatusAccepted)
	waitForComment(t, api, staff, tenant, fbThread.Id, second.Id, func(c oapi.SocialComment) bool {
		return !c.Hidden && c.Moderation == nil
	})
	// Deleting is for owners and admins; the Page's own replies are not
	// moderated here; a bad action is refused.
	requireError(t, moderate(t, api, staff, tenant, fbThread.Id, second.Id, "delete"), http.StatusForbidden, apierror.PermissionDenied)
	requireError(t, moderate(t, api, admin, tenant, fbThread.Id, queued.Id, "hide"), http.StatusUnprocessableEntity, apierror.ValidationFailed)
	requireError(t, moderate(t, api, admin, tenant, fbThread.Id, second.Id, "pin"), http.StatusUnprocessableEntity, apierror.ValidationFailed)
	requireStatus(t, moderate(t, api, admin, tenant, fbThread.Id, second.Id, "delete"), http.StatusAccepted)
	deleted := waitForComment(t, api, staff, tenant, fbThread.Id, second.Id, func(c oapi.SocialComment) bool {
		return c.RemovedAt != nil
	})
	if deleted.Text != nil || deleted.Moderation != nil {
		t.Errorf("deleted = %+v", deleted)
	}
	var did []string
	for _, c := range testMeta.commentCalls {
		if c.on.AccountID == page.ExternalId && c.action != "reply" {
			did = append(did, c.action)
		}
	}
	if strings.Join(did, ",") != "hide,unhide,delete" {
		t.Errorf("Meta was asked to %v", did)
	}
	// A removed comment cannot be replied to or changed.
	requireError(t, call(t, api, staff, http.MethodPost, commentsPath(tenant, fbThread.Id),
		map[string]any{"reply_to": second.Id, "text": "Hi"}), http.StatusConflict, apierror.CommentUnavailable)
	requireError(t, moderate(t, api, staff, tenant, fbThread.Id, second.Id, "hide"), http.StatusConflict, apierror.CommentUnavailable)

	// Avery removes the first comment on Facebook: Writ forgets its text.
	postFeed(t, api, page.ExternalId, map[string]any{"item": "comment", "verb": "remove", "comment_id": c1,
		"post_id": page.ExternalId + "_" + post, "from": map[string]any{"id": avery}})
	for _, c := range listComments(t, api, staff, tenant, fbThread.Id) {
		if c.Id == first.Id && (c.Text != nil || c.RemovedAt == nil) {
			t.Errorf("the removed comment = %+v", c)
		}
	}

	// Instagram: a reply goes to the comment through the Page's token; a
	// hidden comment cannot be replied to there.
	igFirst := listComments(t, api, staff, tenant, igThread.Id)[0]
	rec = call(t, api, staff, http.MethodPost, commentsPath(tenant, igThread.Id), map[string]any{"reply_to": igFirst.Id, "text": "Merci!"})
	requireStatus(t, rec, http.StatusAccepted)
	igReply := decode[oapi.SocialComment](t, rec)
	waitForComment(t, api, staff, tenant, igThread.Id, igReply.Id, func(c oapi.SocialComment) bool {
		return c.Status == oapi.SocialMessageStatusSent
	})
	if calls := testMeta.commentCallsOn(igc1); len(calls) != 1 || calls[0].on.Platform != social.Instagram ||
		calls[0].on.AccountID != ig.ExternalId {
		t.Errorf("calls on the Instagram comment = %+v", calls)
	}
	requireStatus(t, moderate(t, api, staff, tenant, igThread.Id, igFirst.Id, "hide"), http.StatusAccepted)
	waitForComment(t, api, staff, tenant, igThread.Id, igFirst.Id, func(c oapi.SocialComment) bool { return c.Hidden })
	requireError(t, call(t, api, staff, http.MethodPost, commentsPath(tenant, igThread.Id),
		map[string]any{"reply_to": igFirst.Id, "text": "Hi"}), http.StatusConflict, apierror.CommentUnavailable)
	// A comment of another thread is not this thread's to reply to.
	requireError(t, call(t, api, staff, http.MethodPost, commentsPath(tenant, igThread.Id),
		map[string]any{"reply_to": first.Id, "text": "Hi"}), http.StatusUnprocessableEntity, apierror.ValidationFailed)

	// Another tenant sees none of it, whatever it names.
	outsider := newPlatformAdmin(t, api)
	campaign := createTenantOfKind(t, api, outsider, "Example Campaign", oapi.TenantKindCampaign).Id
	requireError(t, call(t, api, outsider, http.MethodGet, commentsPath(campaign, fbThread.Id), nil), http.StatusNotFound, apierror.NotFound)
	requireError(t, call(t, api, outsider, http.MethodPost, commentsPath(campaign, fbThread.Id),
		map[string]any{"reply_to": first.Id, "text": "Hi"}), http.StatusNotFound, apierror.NotFound)
	requireError(t, moderate(t, api, outsider, campaign, fbThread.Id, igFirst.Id, "hide"), http.StatusNotFound, apierror.NotFound)
	requireError(t, call(t, api, outsider, http.MethodGet, commentsPath(tenant, fbThread.Id), nil), http.StatusNotFound, apierror.NotFound)
	if n := len(listThreads(t, api, outsider, campaign, "?kind=comments")); n != 0 {
		t.Errorf("the campaign sees %d comment threads", n)
	}

	// Merging two people moves the link.
	dup := addPerson(t, api, staff, tenant, map[string]any{"first_name": "Avery", "last_name": "Ouellet"})
	requireStatus(t, call(t, api, staff, http.MethodPatch, threadPath(tenant, igThread.Id), map[string]any{"person_id": dup.Id}), http.StatusOK)
	requireStatus(t, call(t, api, staff, http.MethodPost, personPath(tenant, alex.Id)+"/merge", map[string]any{"duplicate_id": dup.Id}), http.StatusOK)
	if th := getThread(t, api, staff, tenant, igThread.Id); th.Person == nil || th.Person.Id != alex.Id {
		t.Errorf("after the merge, the Instagram thread = %+v", th.Person)
	}

	// Replies, hiding and deleting are audited with ids only.
	var actions []string
	for _, e := range eventsAbout(t, tenant, admin, "social_thread") {
		if strings.HasPrefix(e.action, "social_comment.") {
			actions = append(actions, e.action)
			raw, _ := json.Marshal(e.metadata)
			if strings.Contains(string(raw), "Merci") || strings.Contains(string(raw), "Avery") {
				t.Errorf("an audit event holds personal data: %s", raw)
			}
		}
	}
	if len(actions) != 6 {
		t.Errorf("comment audit events = %v", actions)
	}
}

// fakeCommentsGraph stands in for graph.facebook.com's comment edges, for
// the workers with the real Graph client.
type fakeCommentsGraph struct {
	mu      sync.Mutex
	replies int // calls to reply
	made    int // replies made
	hidden  map[string]string
	deleted []string
	// throttleFirst makes the first reply answer with a rate limit:
	// nothing is made.
	throttleFirst bool
	// expired makes every reply answer that the token has expired.
	expired bool
}

func (f *fakeCommentsGraph) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	_ = r.ParseForm()
	w.Header().Set("Content-Type", "application/json")
	path := strings.TrimPrefix(r.URL.Path, "/v27.0/")
	fail := func(code, subcode int) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = fmt.Fprintf(w, `{"error":{"type":"OAuthException","code":%d,"error_subcode":%d,"fbtrace_id":"Fake"}}`, code, subcode)
	}
	switch {
	case r.Method == http.MethodPost && strings.HasSuffix(path, "/comments"):
		f.replies++
		switch {
		case f.expired:
			fail(190, 463)
		case f.throttleFirst && f.replies == 1:
			fail(4, 0)
		default:
			f.made++
			_ = json.NewEncoder(w).Encode(map[string]string{"id": fmt.Sprintf("%s_88800000000%04d", strings.Split(path, "_")[0], f.made)})
		}
	case r.Method == http.MethodPost:
		if f.hidden == nil {
			f.hidden = map[string]string{}
		}
		f.hidden[path] = r.PostForm.Get("is_hidden")
		_, _ = fmt.Fprint(w, `{"success":true}`)
	case r.Method == http.MethodDelete:
		f.deleted = append(f.deleted, path)
		if len(f.deleted) > 1 {
			// Gone already: Meta's "does not exist".
			fail(100, 33)
			return
		}
		_, _ = fmt.Fprint(w, `{"success":true}`)
	default:
		fail(100, 0)
	}
}

func workCommentReply(t *testing.T, w *social.CommentReplyWorker, id uuid.UUID, tenant uuid.UUID, attempt int) error {
	t.Helper()
	return w.Work(t.Context(), &river.Job[social.CommentReplyArgs]{
		JobRow: &rivertype.JobRow{Attempt: attempt, MaxAttempts: 10}, Args: social.CommentReplyArgs{TenantID: tenant, CommentID: id},
	})
}

func workModerate(t *testing.T, w *social.ModerateWorker, id uuid.UUID, tenant uuid.UUID, attempt int) error {
	t.Helper()
	return w.Work(t.Context(), &river.Job[social.ModerateArgs]{
		JobRow: &rivertype.JobRow{Attempt: attempt, MaxAttempts: 5}, Args: social.ModerateArgs{TenantID: tenant, CommentID: id},
	})
}

// With the real Graph client against a fake Graph API, and the jobs worked
// by hand: a reply Meta throttles is sent on the next try, once; a job run
// again sends nothing more; a reply a worker stopped in the middle of is
// marked unknown and never sent; hiding and deleting reach Meta, and a
// comment already gone counts as deleted; a refused token marks the Page.
func TestCommentRepliesAtMostOnceWithGraph(t *testing.T) {
	api := newAPI(t, auth.Options{})
	tm := newTeam(t, api)
	owner, staff := tm.people["owner"], tm.people["staff"]
	tenant := tm.tenant.Id
	page, _ := connectedPair(t, api, owner, tenant)
	fake := &fakeCommentsGraph{throttleFirst: true}
	srv := httptest.NewServer(fake)
	t.Cleanup(srv.Close)
	graph := social.NewGraph("1234567890123", "test-app-secret-not-real", "")
	graph.BaseURL = srv.URL
	replies := &social.CommentReplyWorker{DB: db.App, Meta: graph, Sealer: testSealer(t)}
	moderation := &social.ModerateWorker{DB: db.App, Meta: graph, Sealer: testSealer(t)}

	post, commenter := metaNumber(), participantID()
	commentID := post + "_" + metaNumber()
	postFeed(t, api, page.ExternalId, map[string]any{"item": "comment", "verb": "add", "comment_id": commentID,
		"post_id": page.ExternalId + "_" + post, "parent_id": page.ExternalId + "_" + post,
		"from": map[string]any{"id": commenter, "name": "Jordan Example"}, "message": "When is the next town hall?"})
	thread := listThreads(t, api, staff, tenant, "?kind=comments")[0]
	comment := listComments(t, api, staff, tenant, thread.Id)[0]
	replyTo := func(text string) uuid.UUID {
		rec := call(t, api, staff, http.MethodPost, commentsPath(tenant, thread.Id), map[string]any{"reply_to": comment.Id, "text": text})
		requireStatus(t, rec, http.StatusAccepted)
		return decode[oapi.SocialComment](t, rec).Id
	}
	statusOf := func(id uuid.UUID) oapi.SocialComment {
		for _, c := range listComments(t, api, staff, tenant, thread.Id) {
			if c.Id == id {
				return c
			}
		}
		t.Fatalf("no comment %s", id)
		return oapi.SocialComment{}
	}

	id := replyTo("On January 15, at the library.")
	// 1: throttled; nothing made, put back for River to try again.
	if err := workCommentReply(t, replies, id, tenant, 1); err == nil {
		t.Fatal("a throttled reply returned no error")
	}
	if c := statusOf(id); c.Status != oapi.SocialMessageStatusQueued {
		t.Errorf("after the throttle = %+v", c)
	}
	// 2: sent. 3: the job again (a duplicate, a retry): nothing more.
	for attempt := 2; attempt <= 3; attempt++ {
		if err := workCommentReply(t, replies, id, tenant, attempt); err != nil {
			t.Fatal(err)
		}
	}
	if c := statusOf(id); c.Status != oapi.SocialMessageStatusSent {
		t.Errorf("after sending = %+v", c)
	}
	if fake.replies != 2 || fake.made != 1 {
		t.Errorf("%d calls to reply and %d made; want 2 (one throttled) and 1", fake.replies, fake.made)
	}

	// A worker stopped while sending: the next run marks it unknown and
	// never calls Meta.
	stopped := replyTo("Stopped in the middle.")
	err := database.WithTenant(t.Context(), db.App, tenant, owner.id, func(tx pgx.Tx) error {
		_, err := tx.Exec(t.Context(), "UPDATE social_comments SET status = 'sending' WHERE id = $1", stopped)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := workCommentReply(t, replies, stopped, tenant, 2); err != nil {
		t.Fatal(err)
	}
	if c := statusOf(stopped); c.Status != oapi.SocialMessageStatusFailed || c.Failure == nil || *c.Failure != oapi.SocialCommentFailureUnknown {
		t.Errorf("stopped reply = %+v", c)
	}
	if fake.replies != 2 {
		t.Errorf("%d calls to reply, want still 2", fake.replies)
	}

	// Hiding reaches Meta as is_hidden on the comment.
	requireStatus(t, moderate(t, api, staff, tenant, thread.Id, comment.Id, "hide"), http.StatusAccepted)
	if err := workModerate(t, moderation, comment.Id, tenant, 1); err != nil {
		t.Fatal(err)
	}
	if fake.hidden[commentID] != "true" || !statusOf(comment.Id).Hidden {
		t.Errorf("hidden on Meta: %v; the comment: %+v", fake.hidden, statusOf(comment.Id))
	}
	// Deleting: an answer lost the first time, so the job runs again and
	// Meta says the comment does not exist. It is deleted either way.
	requireStatus(t, moderate(t, api, owner, tenant, thread.Id, comment.Id, "delete"), http.StatusAccepted)
	fake.mu.Lock()
	fake.deleted = append(fake.deleted, "an earlier try")
	fake.mu.Unlock()
	if err := workModerate(t, moderation, comment.Id, tenant, 2); err != nil {
		t.Fatal(err)
	}
	if c := statusOf(comment.Id); c.RemovedAt == nil || c.Text != nil || c.Moderation != nil || c.ModerationFailure != nil {
		t.Errorf("deleted comment = %+v", c)
	}

	// A token Meta refuses: the reply fails, and the Page is marked.
	postFeed(t, api, page.ExternalId, map[string]any{"item": "comment", "verb": "add", "comment_id": post + "_" + metaNumber(),
		"post_id": page.ExternalId + "_" + post, "parent_id": page.ExternalId + "_" + post,
		"from": map[string]any{"id": commenter, "name": "Jordan Example"}, "message": "Hello again"})
	again := commentByText(t, listComments(t, api, staff, tenant, thread.Id), "Hello again")
	rec := call(t, api, staff, http.MethodPost, commentsPath(tenant, thread.Id), map[string]any{"reply_to": again.Id, "text": "Hi"})
	requireStatus(t, rec, http.StatusAccepted)
	refused := decode[oapi.SocialComment](t, rec).Id
	fake.mu.Lock()
	fake.expired = true
	fake.mu.Unlock()
	if err := workCommentReply(t, replies, refused, tenant, 1); err != nil {
		t.Fatal(err)
	}
	if c := statusOf(refused); c.Status != oapi.SocialMessageStatusFailed || c.Failure == nil || *c.Failure != oapi.SocialCommentFailureRejected {
		t.Errorf("refused reply = %+v", c)
	}
	if a := getAccount(t, api, staff, tenant, page.Id); a.NeedsReconnectSince == nil {
		t.Error("the Page was not marked as needing to be connected again")
	}
}
