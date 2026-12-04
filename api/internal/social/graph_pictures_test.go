package social

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// Fictional Pages, accounts, links and tokens; a server stands in for
// graph.facebook.com (decision 0034).

const (
	testPage  = "101000000000001"
	testInsta = "17841400000000001"
)

var (
	testPictures = []OutgoingPicture{
		{URL: "https://files.example.test/tenants/a/media/1.jpg?X-Amz-Signature=abc", AltText: "The office's front door"},
		{URL: "https://files.example.test/tenants/a/media/2.jpg?X-Amz-Signature=def"},
	}
	pageTarget  = PostTarget{Platform: Facebook, AccountID: testPage, Token: "page-token-1"}
	instaTarget = PostTarget{Platform: Instagram, AccountID: testInsta, Token: "page-token-1"}
)

func TestGraphPublishOnePhoto(t *testing.T) {
	g, f := newFakeGraph(t, func(c graphCall) (int, string) {
		if c.Method == http.MethodPost && c.Path == "/v27.0/"+testPage+"/photos" {
			return 200, `{"id":"555000000000001","post_id":"` + testPage + `_777"}`
		}
		return 400, graphErr(100, 0, "OAuthException")
	})
	id, err := g.Publish(context.Background(), pageTarget, OutgoingPost{
		Text: "Our new office is open.", Link: "https://example.test/office", Pictures: testPictures[:1],
	})
	if err != nil || id != testPage+"_777" {
		t.Fatalf("Publish() = %q, %v", id, err)
	}
	calls := f.took()
	if len(calls) != 1 {
		t.Fatalf("%d calls", len(calls))
	}
	p := calls[0].Params
	if p.Get("url") != testPictures[0].URL || p.Get("caption") != "Our new office is open.\n\nhttps://example.test/office" ||
		p.Get("alt_text_custom") != "The office's front door" || p.Has("published") || p.Has("message") || p.Has("link") {
		t.Errorf("photo call = %v", p)
	}
}

func TestGraphPublishSeveralPhotos(t *testing.T) {
	uploads := 0
	g, f := newFakeGraph(t, func(c graphCall) (int, string) {
		switch {
		case c.Method == http.MethodPost && c.Path == "/v27.0/"+testPage+"/photos":
			uploads++
			return 200, fmt.Sprintf(`{"id":"55500000000000%d"}`, uploads)
		case c.Method == http.MethodPost && c.Path == "/v27.0/"+testPage+"/feed":
			return 200, `{"id":"` + testPage + `_888"}`
		}
		return 400, graphErr(100, 0, "OAuthException")
	})
	id, err := g.Publish(context.Background(), pageTarget, OutgoingPost{Text: "Two pictures.", Pictures: testPictures})
	if err != nil || id != testPage+"_888" {
		t.Fatalf("Publish() = %q, %v", id, err)
	}
	calls := f.took()
	if len(calls) != 3 {
		t.Fatalf("%d calls", len(calls))
	}
	// Each picture unpublished first, with its own alternative text.
	for i, c := range calls[:2] {
		if c.Params.Get("published") != "false" || c.Params.Get("url") != testPictures[i].URL || c.Params.Has("caption") {
			t.Errorf("upload %d = %v", i, c.Params)
		}
	}
	if calls[0].Params.Get("alt_text_custom") != "The office's front door" || calls[1].Params.Has("alt_text_custom") {
		t.Error("alternative text not as given")
	}
	feed := calls[2].Params
	var first, second map[string]string
	_ = json.Unmarshal([]byte(feed.Get("attached_media[0]")), &first)
	_ = json.Unmarshal([]byte(feed.Get("attached_media[1]")), &second)
	if feed.Get("message") != "Two pictures." || first["media_fbid"] != "555000000000001" || second["media_fbid"] != "555000000000002" ||
		feed.Has("link") {
		t.Errorf("feed call = %v", feed)
	}
}

func TestGraphPublishNeedsLinks(t *testing.T) {
	g, f := newFakeGraph(t, func(graphCall) (int, string) { return 200, `{"id":"1"}` })
	_, err := g.Publish(context.Background(), pageTarget, OutgoingPost{Text: "x", Pictures: []OutgoingPicture{{}}})
	if !errors.Is(err, ErrRejected) || !strings.Contains(err.Error(), "FILES_BUCKET") {
		t.Errorf("Publish(no link) = %v", err)
	}
	if _, err := g.Prepare(context.Background(), instaTarget, OutgoingPost{Text: "x", Pictures: []OutgoingPicture{{}}}); !errors.Is(err, ErrRejected) {
		t.Errorf("Prepare(no link) = %v", err)
	}
	if n := len(f.took()); n != 0 {
		t.Errorf("%d calls made", n)
	}
}

func TestGraphInstagramOnePicture(t *testing.T) {
	g, f := newFakeGraph(t, func(c graphCall) (int, string) {
		switch {
		case c.Method == http.MethodPost && c.Path == "/v27.0/"+testInsta+"/media":
			return 200, `{"id":"17900000000000001"}`
		case c.Method == http.MethodGet && c.Path == "/v27.0/17900000000000001":
			return 200, `{"status_code":"FINISHED","id":"17900000000000001"}`
		case c.Method == http.MethodPost && c.Path == "/v27.0/"+testInsta+"/media_publish":
			return 200, `{"id":"17950000000000001"}`
		}
		return 400, graphErr(100, 0, "OAuthException")
	})
	ctx := context.Background()
	post := OutgoingPost{Text: "Our new office is open. #community", Link: "https://example.test/office", Pictures: testPictures[:1]}
	container, err := g.Prepare(ctx, instaTarget, post)
	if err != nil || container != "17900000000000001" {
		t.Fatalf("Prepare() = %q, %v", container, err)
	}
	st, err := g.ContainerStatus(ctx, instaTarget, container)
	if err != nil || st != ContainerFinished {
		t.Fatalf("ContainerStatus() = %q, %v", st, err)
	}
	post.Container = container
	id, err := g.Publish(ctx, instaTarget, post)
	if err != nil || id != "17950000000000001" {
		t.Fatalf("Publish() = %q, %v", id, err)
	}
	calls := f.took()
	create, status, publish := calls[0].Params, calls[1].Params, calls[2].Params
	if create.Get("image_url") != testPictures[0].URL || create.Get("alt_text") != "The office's front door" ||
		create.Get("caption") != "Our new office is open. #community\n\nhttps://example.test/office" ||
		create.Has("is_carousel_item") || create.Has("media_type") || create.Get("access_token") != "page-token-1" {
		t.Errorf("create = %v", create)
	}
	if status.Get("fields") != "status_code" || status.Get("access_token") != "page-token-1" {
		t.Errorf("status = %v", status)
	}
	if len(publish) != 3 || publish.Get("creation_id") != container {
		t.Errorf("publish = %v", publish)
	}
}

func TestGraphInstagramCarousel(t *testing.T) {
	made := 0
	g, f := newFakeGraph(t, func(c graphCall) (int, string) {
		if c.Method == http.MethodPost && c.Path == "/v27.0/"+testInsta+"/media" {
			made++
			return 200, fmt.Sprintf(`{"id":"1790000000000000%d"}`, made)
		}
		return 400, graphErr(100, 0, "OAuthException")
	})
	container, err := g.Prepare(context.Background(), instaTarget, OutgoingPost{Text: "Two pictures.", Pictures: testPictures})
	if err != nil || container != "17900000000000003" {
		t.Fatalf("Prepare() = %q, %v", container, err)
	}
	calls := f.took()
	for i, c := range calls[:2] {
		if c.Params.Get("is_carousel_item") != "true" || c.Params.Get("image_url") != testPictures[i].URL || c.Params.Has("caption") {
			t.Errorf("item %d = %v", i, c.Params)
		}
	}
	parent := calls[2].Params
	if parent.Get("media_type") != "CAROUSEL" || parent.Get("children") != "17900000000000001,17900000000000002" ||
		parent.Get("caption") != "Two pictures." || parent.Has("image_url") {
		t.Errorf("carousel = %v", parent)
	}
}

func TestGraphInstagramStates(t *testing.T) {
	answer := ""
	g, _ := newFakeGraph(t, func(graphCall) (int, string) { return 200, answer })
	for body, want := range map[string]ContainerState{
		`{"status_code":"IN_PROGRESS"}`: ContainerInProgress,
		`{"status_code":"EXPIRED"}`:     ContainerExpired,
		`{"status_code":"ERROR"}`:       ContainerError,
		`{"status_code":"PUBLISHED"}`:   ContainerPublished,
	} {
		answer = body
		if st, err := g.ContainerStatus(context.Background(), instaTarget, "17900000000000001"); err != nil || st != want {
			t.Errorf("%s: %q, %v", body, st, err)
		}
	}
	answer = `{"status_code":"SOMETHING_NEW"}`
	if _, err := g.ContainerStatus(context.Background(), instaTarget, "17900000000000001"); err == nil || errors.Is(err, ErrRejected) {
		t.Errorf("an unknown state = %v, want an error that is not a refusal", err)
	}
	if _, err := g.ContainerStatus(context.Background(), instaTarget, "../me"); !errors.Is(err, ErrRejected) {
		t.Errorf("a bad id = %v", err)
	}
	if _, err := g.Publish(context.Background(), instaTarget, OutgoingPost{Text: "no container"}); !errors.Is(err, ErrRejected) {
		t.Errorf("Publish without a container = %v", err)
	}
}

// Instagram's content publishing errors: the daily limit, a container not
// ready and one expired mean nothing was published, and may be tried
// again; a picture Meta cannot fetch or use is refused.
func TestGraphInstagramErrors(t *testing.T) {
	for _, c := range []struct {
		name      string
		body      string
		throttled bool
		rejected  bool
	}{
		{"publishing limit", graphErr(9, 2207042, "OAuthException"), true, false},
		{"not ready", graphErr(9007, 2207027, "OAuthException"), true, false},
		{"expired", graphErr(-2, 2207020, "OAuthException"), true, false},
		{"cannot fetch", graphErr(9004, 2207052, "OAuthException"), false, true},
		{"aspect ratio", graphErr(36003, 2207009, "OAuthException"), false, true},
		{"format", graphErr(36001, 2207005, "OAuthException"), false, true},
	} {
		g, _ := newFakeGraph(t, func(graphCall) (int, string) { return 400, c.body })
		_, err := g.Publish(context.Background(), instaTarget, OutgoingPost{Container: "17900000000000001"})
		if errors.Is(err, ErrThrottled) != c.throttled || errors.Is(err, ErrRejected) != c.rejected {
			t.Errorf("%s: %v (throttled %v, rejected %v)", c.name, err, errors.Is(err, ErrThrottled), errors.Is(err, ErrRejected))
		}
		if err != nil && (strings.Contains(err.Error(), "page-token-1") || strings.Contains(err.Error(), "X-Amz-Signature")) {
			t.Errorf("%s: the error holds a secret: %v", c.name, err)
		}
	}
}

// The web app's login dialog asks Meta for exactly what Graph needs.
func TestPermissionsMatchTheWebApp(t *testing.T) {
	src, err := os.ReadFile(filepath.Join("..", "..", "..", "web", "src", "lib", "inbox", "inbox.ts"))
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`(?s)export const META_SCOPES = \[(.*?)\] as const;`).FindSubmatch(src)
	if m == nil {
		t.Fatal("META_SCOPES not found in inbox.ts")
	}
	var web []string
	for _, q := range regexp.MustCompile(`"([a-z_]+)"`).FindAllSubmatch(m[1], -1) {
		web = append(web, string(q[1]))
	}
	slices.Sort(web)
	if !slices.Equal(web, Permissions) {
		t.Errorf("the web app asks for %v; Graph needs %v", web, Permissions)
	}
	if !slices.Contains(Permissions, "instagram_content_publish") {
		t.Error("Instagram posts need instagram_content_publish")
	}
}
