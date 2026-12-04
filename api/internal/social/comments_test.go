package social

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

// Everyone here is fictional. The payloads follow Meta's examples for the
// Page webhook's feed field and the Instagram comments field (decision
// 0035).

func feedChange(t *testing.T, value string) change {
	t.Helper()
	return change{Field: "feed", Value: json.RawMessage(value)}
}

func TestFeedComments(t *testing.T) {
	added := `{
		"from": {"id": "2400000000000001", "name": "Avery Ouellet"},
		"post": {"status_type": "mobile_status_update", "is_published": true, "updated_time": "2026-12-04T15:00:00+0000",
			"permalink_url": "https://www.facebook.com/101000000000001/posts/555000000000001", "promotion_status": "inactive",
			"id": "101000000000001_555000000000001"},
		"message": "Will the office be open on Boxing Day?",
		"post_id": "101000000000001_555000000000001",
		"comment_id": "555000000000001_777000000000001",
		"created_time": 1796396400,
		"item": "comment",
		"parent_id": "101000000000001_555000000000001",
		"verb": "add"
	}`
	got := commentEvents(Facebook, []change{feedChange(t, added)})
	if len(got) != 1 {
		t.Fatalf("commentEvents() = %+v", got)
	}
	ev := got[0]
	if ev.verb != commentAdded || ev.commentID != "555000000000001_777000000000001" ||
		ev.postID != "101000000000001_555000000000001" || ev.parentID != "" || ev.fromID != "2400000000000001" ||
		ev.fromName != "Avery Ouellet" || ev.text == nil || *ev.text != "Will the office be open on Boxing Day?" ||
		ev.postURL == nil || !ev.at.Equal(time.Unix(1796396400, 0)) {
		t.Errorf("an added comment = %+v", ev)
	}

	// A reply to a comment names the comment as its parent; the time may
	// come as text.
	reply := `{"from": {"id": "2400000000000002", "name": "Sam Tremblay"}, "message": "Me too!",
		"post_id": "101000000000001_555000000000001", "comment_id": "555000000000001_777000000000002",
		"parent_id": "555000000000001_777000000000001", "created_time": "2026-12-04T16:30:00+0000",
		"item": "comment", "verb": "add"}`
	got = commentEvents(Facebook, []change{feedChange(t, reply)})
	if len(got) != 1 || got[0].parentID != "555000000000001_777000000000001" ||
		!got[0].at.Equal(time.Date(2026, 12, 4, 16, 30, 0, 0, time.UTC)) || got[0].postURL != nil {
		t.Errorf("a reply = %+v", got)
	}

	for verb, want := range map[string]commentVerb{
		"edited": commentEdited, "remove": commentRemoved, "hide": commentHidden, "unhide": commentShown,
	} {
		body := `{"item": "comment", "verb": "` + verb + `", "comment_id": "555000000000001_777000000000001",
			"post_id": "101000000000001_555000000000001", "message": "Changed: is it open on the 26th?",
			"from": {"id": "2400000000000001", "name": "Avery Ouellet"}}`
		got := commentEvents(Facebook, []change{feedChange(t, body)})
		if len(got) != 1 || got[0].verb != want {
			t.Errorf("verb %s = %+v", verb, got)
		}
	}

	// Posts, reactions, likes and other fields are not comments; an
	// Instagram field on a Page, a comment id that is not one, and a
	// verb Writ does not know are left out.
	for name, c := range map[string]change{
		"a post":          feedChange(t, `{"item": "status", "verb": "add", "post_id": "101000000000001_555000000000002"}`),
		"a reaction":      feedChange(t, `{"item": "reaction", "verb": "add", "reaction_type": "like", "post_id": "1_2"}`),
		"a bad id":        feedChange(t, `{"item": "comment", "verb": "add", "comment_id": "../x", "post_id": "1_2"}`),
		"an unknown verb": feedChange(t, `{"item": "comment", "verb": "block", "comment_id": "1_2", "post_id": "1_2"}`),
		"another field":   {Field: "ratings", Value: json.RawMessage(`{"item": "comment", "verb": "add", "comment_id": "1_2"}`)},
		"not JSON":        {Field: "feed", Value: json.RawMessage(`"x"`)},
		"Instagram's":     {Field: "comments", Value: json.RawMessage(`{"id": "17900000000000001", "text": "Hi"}`)},
	} {
		if got := commentEvents(Facebook, []change{c}); len(got) != 0 {
			t.Errorf("%s: commentEvents() = %+v", name, got)
		}
	}
}

func TestInstagramComments(t *testing.T) {
	// Meta's current example names the comment comment_id; older ones id.
	for name, body := range map[string]string{
		"comment_id": `{"from": {"id": "6100000000000001", "username": "avery.exemple"},
			"media": {"id": "17890000000000001", "media_product_type": "FEED"},
			"comment_id": "17860000000000001", "text": "Thank you for coming to our school!"}`,
		"id": `{"from": {"id": "6100000000000001", "username": "avery.exemple"},
			"media": {"id": "17890000000000001", "media_product_type": "FEED"},
			"id": "17860000000000001", "text": "Thank you for coming to our school!"}`,
	} {
		got := commentEvents(Instagram, []change{{Field: "comments", Value: json.RawMessage(body)}})
		if len(got) != 1 {
			t.Fatalf("%s: commentEvents() = %+v", name, got)
		}
		ev := got[0]
		if ev.verb != commentAdded || ev.commentID != "17860000000000001" || ev.postID != "17890000000000001" ||
			ev.fromID != "6100000000000001" || ev.fromName != "avery.exemple" || ev.parentID != "" ||
			ev.text == nil || *ev.text != "Thank you for coming to our school!" {
			t.Errorf("%s: comment = %+v", name, ev)
		}
	}
	reply := `{"from": {"id": "6100000000000002", "username": "sam.t"}, "media": {"id": "17890000000000001"},
		"comment_id": "17860000000000002", "parent_id": "17860000000000001", "text": "Same here"}`
	got := commentEvents(Instagram, []change{{Field: "comments", Value: json.RawMessage(reply)}})
	if len(got) != 1 || got[0].parentID != "17860000000000001" {
		t.Errorf("a reply = %+v", got)
	}
	// Live video comments cannot be replied to or hidden: left out, as is
	// the Page's feed field on Instagram.
	for _, c := range []change{
		{Field: "live_comments", Value: json.RawMessage(reply)},
		{Field: "feed", Value: json.RawMessage(`{"item": "comment", "verb": "add", "comment_id": "1_2", "post_id": "1_2"}`)},
	} {
		if got := commentEvents(Instagram, []change{c}); len(got) != 0 {
			t.Errorf("%s: commentEvents() = %+v", c.Field, got)
		}
	}
}

func TestMetaTime(t *testing.T) {
	for raw, want := range map[string]time.Time{
		`1796396400`:                 time.Unix(1796396400, 0),
		`"1796396400"`:               time.Unix(1796396400, 0),
		`"2026-12-04T16:30:00+0000"`: time.Date(2026, 12, 4, 16, 30, 0, 0, time.UTC),
		`"2026-12-04T16:30:00Z"`:     time.Date(2026, 12, 4, 16, 30, 0, 0, time.UTC),
	} {
		if got := metaTime(json.RawMessage(raw)); !got.Equal(want) {
			t.Errorf("metaTime(%s) = %v, want %v", raw, got, want)
		}
	}
	for _, raw := range []string{``, `null`, `"yesterday"`, `-5`, `4102444800`} {
		if got := metaTime(json.RawMessage(raw)); time.Since(got) > time.Minute || time.Until(got) > time.Minute {
			t.Errorf("metaTime(%s) = %v, want now", raw, got)
		}
	}
}

func TestCommentShapes(t *testing.T) {
	for _, ok := range []string{"17860000000000001", "555000000000001_777000000000001", "1_2_3"} {
		if !validCommentID(ok) {
			t.Errorf("validCommentID(%q) = false", ok)
		}
	}
	for _, bad := range []string{"", "abc", "1_", "_1", "1/2", "1_2_3_4", strings.Repeat("1", 31)} {
		if validCommentID(bad) {
			t.Errorf("validCommentID(%q) = true", bad)
		}
	}
	for _, ok := range []string{"https://www.facebook.com/101/posts/555", "https://facebook.com/x", "https://www.instagram.com/p/x/"} {
		if !validPostURL(ok) {
			t.Errorf("validPostURL(%q) = false", ok)
		}
	}
	for _, bad := range []string{"http://www.facebook.com/x", "https://facebook.com.example.org/x", "javascript:alert(1)",
		"https://www.facebook.com/x\"onmouseover", "https://evil.example/facebook.com/", strings.Repeat("https://facebook.com/", 30)} {
		if validPostURL(bad) {
			t.Errorf("validPostURL(%q) = true", bad)
		}
	}
	if s := cleanTextTo(strings.Repeat("é", maxCommentRunes+5), maxCommentRunes); s == nil || len([]rune(*s)) != maxCommentRunes {
		t.Error("a long comment was not cut to the limit")
	}
}

func TestGraphComments(t *testing.T) {
	g, f := newFakeGraph(t, func(c graphCall) (int, string) {
		switch {
		case c.Method == http.MethodPost && strings.HasSuffix(c.Path, "/comments"), c.Method == http.MethodPost && strings.HasSuffix(c.Path, "/replies"):
			if c.Params.Get("message") != "Yes, from 9 to 5. See you there!" {
				return 400, graphErr(100, 0, "OAuthException")
			}
			return 200, `{"id":"555000000000001_777000000000009"}`
		case c.Method == http.MethodPost:
			return 200, `{"success":true}`
		case c.Method == http.MethodDelete && c.Path == "/v27.0/555000000000001_777000000000404":
			return 400, `{"error":{"message":"Unsupported delete request. Object does not exist","type":"GraphMethodException","code":100,"error_subcode":33,"fbtrace_id":"AbC"}}`
		case c.Method == http.MethodDelete:
			return 200, `{"success":true}`
		}
		return 404, graphErr(100, 0, "OAuthException")
	})
	ctx := context.Background()
	fb := CommentTarget{Platform: Facebook, AccountID: "101000000000001", CommentID: "555000000000001_777000000000001", Token: "page-token-1"}
	ig := CommentTarget{Platform: Instagram, AccountID: "17841400000000001", CommentID: "17860000000000001", Token: "page-token-1"}
	if id, err := g.ReplyComment(ctx, fb, "Yes, from 9 to 5. See you there!"); err != nil || id != "555000000000001_777000000000009" {
		t.Fatalf("ReplyComment(Facebook) = %q, %v", id, err)
	}
	if _, err := g.ReplyComment(ctx, ig, "Yes, from 9 to 5. See you there!"); err != nil {
		t.Fatalf("ReplyComment(Instagram) = %v", err)
	}
	if err := g.HideComment(ctx, fb, true); err != nil {
		t.Fatal(err)
	}
	if err := g.HideComment(ctx, ig, false); err != nil {
		t.Fatal(err)
	}
	if err := g.DeleteComment(ctx, fb); err != nil {
		t.Fatal(err)
	}
	gone := fb
	gone.CommentID = "555000000000001_777000000000404"
	if err := g.DeleteComment(ctx, gone); err != nil {
		t.Errorf("DeleteComment() of a comment already gone = %v, want nil", err)
	}
	calls := f.took()
	want := []struct{ method, path, key, value string }{
		{http.MethodPost, "/v27.0/555000000000001_777000000000001/comments", "message", "Yes, from 9 to 5. See you there!"},
		{http.MethodPost, "/v27.0/17860000000000001/replies", "message", "Yes, from 9 to 5. See you there!"},
		{http.MethodPost, "/v27.0/555000000000001_777000000000001", "is_hidden", "true"},
		{http.MethodPost, "/v27.0/17860000000000001", "hide", "false"},
		{http.MethodDelete, "/v27.0/555000000000001_777000000000001", "access_token", "page-token-1"},
	}
	for i, w := range want {
		c := calls[i]
		if c.Method != w.method || c.Path != w.path || c.Params.Get(w.key) != w.value || c.Params.Get("access_token") != "page-token-1" {
			t.Errorf("call %d = %+v, want %s %s with %s=%s", i, c, w.method, w.path, w.key, w.value)
		}
	}
	if calls[3].Params.Has("is_hidden") || calls[2].Params.Has("hide") {
		t.Error("a platform got the other's hide field")
	}
	// An id that is not one never reaches Meta.
	bad := CommentTarget{Platform: Facebook, CommentID: "../me/feed", Token: "page-token-1"}
	if _, err := g.ReplyComment(ctx, bad, "Hi"); !errors.Is(err, ErrRejected) {
		t.Errorf("ReplyComment(not an id) = %v", err)
	}
	if err := g.HideComment(ctx, bad, true); !errors.Is(err, ErrRejected) {
		t.Errorf("HideComment(not an id) = %v", err)
	}
	if err := g.DeleteComment(ctx, bad); !errors.Is(err, ErrRejected) {
		t.Errorf("DeleteComment(not an id) = %v", err)
	}
	if n := len(f.took()); n != len(calls) {
		t.Errorf("%d more calls reached Meta", n-len(calls))
	}
}

func TestGraphCommentErrors(t *testing.T) {
	for name, c := range map[string]struct {
		status  int
		body    string
		failure Failure
	}{
		"permission missing":  {403, graphErr(10, 0, "OAuthException"), FailRejected},
		"expired token":       {400, graphErr(190, 463, "OAuthException"), FailRejected},
		"throttled":           {400, graphErr(32, 0, "OAuthException"), FailRejected},
		"hidden on Instagram": {400, graphErr(100, 0, "IGApiException"), FailRejected},
		"Meta down":           {503, graphErr(2, 0, "OAuthException"), FailUnknown},
	} {
		g, _ := newFakeGraph(t, func(graphCall) (int, string) { return c.status, c.body })
		on := CommentTarget{Platform: Facebook, AccountID: "101000000000001", CommentID: "555000000000001_777000000000001", Token: "page-token-1"}
		_, err := g.ReplyComment(context.Background(), on, "Thanks, Avery")
		if err == nil {
			t.Fatalf("%s: ReplyComment() succeeded", name)
		}
		if f := commentFailure(err); f != c.failure {
			t.Errorf("%s: commentFailure() = %s, want %s", name, f, c.failure)
		}
		if err := g.HideComment(context.Background(), on, true); commentFailure(err) != c.failure {
			t.Errorf("%s: HideComment() failure = %s", name, commentFailure(err))
		}
		for _, secret := range []string{"page-token-1", testAppSecret, "Thanks, Avery"} {
			if strings.Contains(err.Error(), secret) {
				t.Errorf("%s: the error %q holds %q", name, err, secret)
			}
		}
	}
}

func TestStandInComments(t *testing.T) {
	dir := t.TempDir()
	s := StandIn{Dir: dir}
	ctx := context.Background()
	fb := CommentTarget{Platform: Facebook, AccountID: "101000000000001", CommentID: "555000000000001_777000000000001"}
	id, err := s.ReplyComment(ctx, fb, "Thank you!")
	if err != nil || !validCommentID(id) || !strings.HasPrefix(id, "555000000000001_") {
		t.Fatalf("ReplyComment(Facebook) = %q, %v", id, err)
	}
	ig := CommentTarget{Platform: Instagram, AccountID: "17841400000000001", CommentID: "17860000000000001"}
	if id, err := s.ReplyComment(ctx, ig, "Merci!"); err != nil || !validMetaID(id) {
		t.Fatalf("ReplyComment(Instagram) = %q, %v", id, err)
	}
	if _, err := s.ReplyComment(ctx, ig, "rejected"); !errors.Is(err, ErrRejected) {
		t.Errorf("a reply the stand-in refuses: %v", err)
	}
	if err := s.HideComment(ctx, fb, true); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteComment(ctx, ig); err != nil {
		t.Fatal(err)
	}
	files, err := os.ReadDir(dir)
	if err != nil || len(files) != 4 {
		t.Errorf("the stand-in wrote %d files (%v), want 4", len(files), err)
	}
}

// The service refuses comment work for roles without the permission, and
// when Meta is off, before it touches the database.
func TestCommentsRefusedBeforeReading(t *testing.T) {
	ctx := context.Background()
	user := auth.User{ID: uuid.New()}
	volunteer := tenants.Membership{Tenant: tenants.Tenant{ID: uuid.New()}, Role: tenants.RoleVolunteer}
	staff := tenants.Membership{Tenant: tenants.Tenant{ID: uuid.New()}, Role: tenants.RoleStaff}
	off := NewService(nil, nil, Options{})
	checks := map[string]error{}
	_, _, checks["volunteer reads comments"] = off.ListComments(ctx, user, volunteer, uuid.New(), "", 0)
	_, checks["volunteer replies to a comment"] = off.ReplyComment(ctx, user, volunteer, uuid.New(), uuid.New(), "Hi")
	_, checks["volunteer hides a comment"] = off.ModerateComment(ctx, user, volunteer, uuid.New(), uuid.New(), Hide)
	_, checks["staff deletes a comment"] = off.ModerateComment(ctx, user, staff, uuid.New(), uuid.New(), Delete)
	for name, err := range checks {
		if !errors.Is(err, ErrForbidden) {
			t.Errorf("%s: error = %v, want ErrForbidden", name, err)
		}
	}
	if _, err := off.ReplyComment(ctx, user, staff, uuid.New(), uuid.New(), "Hi"); !errors.Is(err, ErrOff) {
		t.Errorf("ReplyComment() with Meta off = %v", err)
	}
	if _, err := off.ModerateComment(ctx, user, staff, uuid.New(), uuid.New(), Hide); !errors.Is(err, ErrOff) {
		t.Errorf("ModerateComment() with Meta off = %v", err)
	}
	on := NewService(nil, nil, Options{Meta: StandIn{Dir: t.TempDir()}, Sealer: testSealer(t, 1)})
	var invalidErr *InvalidError
	if _, err := on.ReplyComment(ctx, user, staff, uuid.New(), uuid.New(), strings.Repeat("a", MaxReplyRunes+1)); !errors.As(err, &invalidErr) {
		t.Errorf("ReplyComment() too long = %v", err)
	}
	if _, err := on.ModerateComment(ctx, user, staff, uuid.New(), uuid.New(), "pin"); !errors.As(err, &invalidErr) || invalidErr.Field != "action" {
		t.Errorf("ModerateComment(pin) = %v", err)
	}
	bad := ThreadKind("posts")
	if _, _, err := on.ListThreads(ctx, user, staff, ThreadFilter{Kind: &bad}, "", 0); !errors.As(err, &invalidErr) {
		t.Errorf("ListThreads() with a bad kind = %v", err)
	}
	if (InboxSummary{Messages: 2, Comments: 3}).Unread() != 5 {
		t.Error("the unread count leaves a kind out")
	}
}
