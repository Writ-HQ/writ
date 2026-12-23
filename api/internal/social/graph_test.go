package social

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// Everything here is fictional: the app, the Pages, the people and the
// tokens. A server stands in for graph.facebook.com.

const (
	testAppID     = "1234567890123"
	testAppSecret = "test-app-secret-not-real" //nolint:gosec // fictional
)

// graphCall is one call the fake Graph API took.
type graphCall struct {
	Method string
	Path   string
	Params url.Values
}

// fakeGraph is a stand-in for graph.facebook.com. answer gives the status
// and JSON body for a call; nil answers are 404.
type fakeGraph struct {
	t      *testing.T
	mu     sync.Mutex
	calls  []graphCall
	answer func(c graphCall) (int, string)
}

func (f *fakeGraph) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	params := r.URL.Query()
	if r.Method == http.MethodPost {
		if ct := r.Header.Get("Content-Type"); ct != "application/x-www-form-urlencoded" {
			f.t.Errorf("%s %s: Content-Type %q", r.Method, r.URL.Path, ct)
		}
		if len(params) != 0 {
			f.t.Errorf("%s %s: a POST with a query %q (tokens belong in the body)", r.Method, r.URL.Path, r.URL.RawQuery)
		}
		body, _ := io.ReadAll(r.Body)
		params, _ = url.ParseQuery(string(body))
	}
	c := graphCall{Method: r.Method, Path: r.URL.Path, Params: params}
	// Every call with a token carries the right proof of the app secret.
	if token := params.Get("access_token"); token != "" {
		if got, want := params.Get("appsecret_proof"), appSecretProof(token, testAppSecret); got != want {
			f.t.Errorf("%s %s: appsecret_proof %q, want %q", r.Method, r.URL.Path, got, want)
		}
	}
	f.mu.Lock()
	f.calls = append(f.calls, c)
	f.mu.Unlock()
	status, body := f.answer(c)
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = io.WriteString(w, body)
}

func (f *fakeGraph) took() []graphCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]graphCall(nil), f.calls...)
}

func newFakeGraph(t *testing.T, answer func(c graphCall) (int, string)) (*Graph, *fakeGraph) {
	t.Helper()
	f := &fakeGraph{t: t, answer: answer}
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	g := NewGraph(testAppID, testAppSecret, "")
	g.BaseURL = srv.URL
	return g, f
}

func graphErr(code, subcode int, typ string) string {
	return fmt.Sprintf(`{"error":{"message":"(#%d) A message from Meta","type":%q,"code":%d,"error_subcode":%d,"fbtrace_id":"AbCdEf123"}}`,
		code, typ, code, subcode)
}

func TestAppSecretProof(t *testing.T) {
	// HMAC-SHA256 of the token keyed with the secret, in lowercase hex:
	// echo -n token | openssl dgst -sha256 -hmac secret
	if got := appSecretProof("token", "secret"); got != "e941110e3d2bfe82621f0e3e1434730d7305d106c5f68c87165d0b27a4611a4a" {
		t.Errorf("appSecretProof() = %q", got)
	}
	if appSecretProof("token", "secret") == appSecretProof("token", "other") ||
		appSecretProof("token", "secret") == appSecretProof("other", "secret") {
		t.Error("the proof does not depend on both the token and the secret")
	}
}

func TestGraphConnect(t *testing.T) {
	const redirect = "https://app.example.test/en/app/inbox/connect"
	g, f := newFakeGraph(t, func(c graphCall) (int, string) {
		switch {
		case c.Path == "/v27.0/oauth/access_token" && c.Params.Get("code") != "":
			if c.Params.Get("code") != "the-code" || c.Params.Get("redirect_uri") != redirect ||
				c.Params.Get("client_id") != testAppID || c.Params.Get("client_secret") != testAppSecret {
				return 400, graphErr(100, 36007, "OAuthException")
			}
			return 200, `{"access_token":"short-user-token","token_type":"bearer","expires_in":5183944}`
		case c.Path == "/v27.0/oauth/access_token" && c.Params.Get("grant_type") == "fb_exchange_token":
			if c.Params.Get("fb_exchange_token") != "short-user-token" || c.Params.Get("client_secret") != testAppSecret {
				return 400, graphErr(190, 0, "OAuthException")
			}
			return 200, `{"access_token":"long-user-token","token_type":"bearer","expires_in":5183944}`
		case c.Path == "/v27.0/me/accounts":
			if c.Params.Get("access_token") != "long-user-token" ||
				!strings.Contains(c.Params.Get("fields"), "instagram_business_account{id,username,name}") {
				return 400, graphErr(190, 463, "OAuthException")
			}
			if c.Params.Get("after") == "" {
				return 200, `{"data":[
					{"id":"101000000000001","name":"Riverside Community Office","access_token":"page-token-1",
					 "category":"Government official","tasks":["MANAGE","MODERATE","MESSAGING","CREATE_CONTENT"],
					 "instagram_business_account":{"id":"17841400000000001","username":"riverside_office","name":"Riverside Office"}}
				],"paging":{"cursors":{"before":"QVFIUa","after":"QVFIUb"},"next":"https://graph.facebook.com/v27.0/me/accounts?after=QVFIUb"}}`
			}
			return 200, `{"data":[
				{"id":"101000000000002","name":"Lakeview Volunteers","access_token":"page-token-2","tasks":["MODERATE"]},
				{"id":"101000000000003","name":"A Page with no token for this person","tasks":["ANALYZE"]}
			],"paging":{"cursors":{"before":"QVFIUc","after":"QVFIUd"}}}`
		case strings.HasSuffix(c.Path, "/subscribed_apps") && c.Method == http.MethodPost:
			if c.Params.Get("subscribed_fields") != "messages,message_echoes,standby,feed" {
				return 400, graphErr(100, 0, "OAuthException")
			}
			return 200, `{"success":true}`
		}
		return 404, graphErr(803, 0, "OAuthException")
	})
	grants, err := g.Connect(context.Background(), "the-code", redirect, false)
	if err != nil {
		t.Fatalf("Connect() error = %v", err)
	}
	want := []Grant{
		{Platform: Facebook, ExternalID: "101000000000001", Name: "Riverside Community Office", Token: "page-token-1"},
		{Platform: Instagram, ExternalID: "17841400000000001", Name: "riverside_office", Token: "page-token-1", PageID: "101000000000001"},
		{Platform: Facebook, ExternalID: "101000000000002", Name: "Lakeview Volunteers", Token: "page-token-2"},
	}
	if fmt.Sprint(grants) != fmt.Sprint(want) {
		t.Errorf("Connect() = %+v\nwant %+v", grants, want)
	}
	var subscribed []string
	for _, c := range f.took() {
		if strings.HasSuffix(c.Path, "/subscribed_apps") {
			subscribed = append(subscribed, c.Path+" "+c.Params.Get("access_token"))
		}
	}
	if fmt.Sprint(subscribed) != "[/v27.0/101000000000001/subscribed_apps page-token-1 /v27.0/101000000000002/subscribed_apps page-token-2]" {
		t.Errorf("subscribed %v", subscribed)
	}

	// A code Meta refuses is ErrRejected, and its secret is in no error.
	_, err = g.Connect(context.Background(), "a-used-code", redirect, false)
	if !errors.Is(err, ErrRejected) || strings.Contains(err.Error(), testAppSecret) || strings.Contains(err.Error(), "a-used-code") {
		t.Errorf("Connect(refused) error = %v", err)
	}
	// So is a redirect URI that is not the login dialog's.
	if _, err := g.Connect(context.Background(), "the-code", "https://elsewhere.example.test/", false); !errors.Is(err, ErrRejected) {
		t.Errorf("Connect(another redirect) error = %v", err)
	}
}

func TestGraphConnectFailsWhenAPageCannotBeSubscribed(t *testing.T) {
	g, _ := newFakeGraph(t, func(c graphCall) (int, string) {
		switch c.Path {
		case "/v27.0/oauth/access_token":
			return 200, `{"access_token":"user-token"}`
		case "/v27.0/me/accounts":
			return 200, `{"data":[{"id":"101000000000001","name":"Riverside","access_token":"page-token-1"}]}`
		}
		// pages_manage_metadata was not granted.
		return 403, graphErr(200, 0, "OAuthException")
	})
	if _, err := g.Connect(context.Background(), "the-code", "https://app.example.test/", false); !errors.Is(err, ErrRejected) {
		t.Errorf("Connect() error = %v, want ErrRejected", err)
	}
}

// Someone connecting only a Page was not asked for Instagram's
// permissions, so Meta is not asked about Instagram, and an account it
// mentions anyway is left out.
func TestGraphConnectFacebookOnly(t *testing.T) {
	g, f := newFakeGraph(t, func(c graphCall) (int, string) {
		switch c.Path {
		case "/v27.0/oauth/access_token":
			return 200, `{"access_token":"user-token"}`
		case "/v27.0/me/accounts":
			return 200, `{"data":[{"id":"101000000000001","name":"Riverside","access_token":"page-token-1",
				"instagram_business_account":{"id":"17841400000000001","username":"riverside_office"}}]}`
		}
		return 200, `{"success":true}`
	})
	grants, err := g.Connect(context.Background(), "the-code", "https://app.example.test/", true)
	if err != nil {
		t.Fatalf("Connect() error = %v", err)
	}
	want := []Grant{{Platform: Facebook, ExternalID: "101000000000001", Name: "Riverside", Token: "page-token-1"}}
	if !slices.Equal(grants, want) {
		t.Errorf("Connect() = %+v, want %+v", grants, want)
	}
	for _, c := range f.took() {
		if strings.Contains(c.Params.Get("fields"), "instagram") {
			t.Errorf("%s asked for %q", c.Path, c.Params.Get("fields"))
		}
	}
}

func TestGraphUnsubscribe(t *testing.T) {
	g, f := newFakeGraph(t, func(c graphCall) (int, string) {
		if c.Method == http.MethodDelete && c.Path == "/v27.0/101000000000001/subscribed_apps" {
			return 200, `{"success":true,"messaging_success":true}`
		}
		return 400, graphErr(100, 33, "GraphMethodException")
	})
	if err := g.Unsubscribe(context.Background(), "101000000000001"); err != nil {
		t.Fatalf("Unsubscribe() error = %v", err)
	}
	// With the app's own token.
	if c := f.took()[0]; c.Params.Get("access_token") != testAppID+"|"+testAppSecret {
		t.Errorf("Unsubscribe() token = %q", c.Params.Get("access_token"))
	}
	if err := g.Unsubscribe(context.Background(), "101000000000009"); !errors.Is(err, ErrRejected) {
		t.Errorf("Unsubscribe(unknown) error = %v", err)
	}
	if err := g.Unsubscribe(context.Background(), "../me"); !errors.Is(err, ErrRejected) || len(f.took()) != 2 {
		t.Errorf("Unsubscribe(not an id) error = %v, after %d calls", err, len(f.took()))
	}
}

func TestGraphSend(t *testing.T) {
	g, f := newFakeGraph(t, func(c graphCall) (int, string) {
		var recipient struct{ ID string }
		var message struct{ Text string }
		_ = json.Unmarshal([]byte(c.Params.Get("recipient")), &recipient)
		_ = json.Unmarshal([]byte(c.Params.Get("message")), &message)
		if c.Method != http.MethodPost || message.Text != "Merci, nous vous répondrons demain." {
			return 400, graphErr(100, 0, "OAuthException")
		}
		return 200, fmt.Sprintf(`{"recipient_id":%q,"message_id":"m_%s"}`, recipient.ID, recipient.ID)
	})
	ctx := context.Background()
	fb := Recipient{Platform: Facebook, AccountID: "101000000000001", ParticipantID: "2400000000000001", Token: "page-token-1"}
	id, err := g.Send(ctx, fb, "Merci, nous vous répondrons demain.")
	if err != nil || id != "m_2400000000000001" {
		t.Fatalf("Send(Facebook) = %q, %v", id, err)
	}
	ig := Recipient{Platform: Instagram, AccountID: "17841400000000001", ParticipantID: "6100000000000001", Token: "page-token-1"}
	id, err = g.Send(ctx, ig, "Merci, nous vous répondrons demain.")
	if err != nil || id != "m_6100000000000001" {
		t.Fatalf("Send(Instagram) = %q, %v", id, err)
	}
	calls := f.took()
	// Messenger: the Page's messages edge, as a response; Instagram: the
	// Page token's own (me) messages edge.
	if calls[0].Path != "/v27.0/101000000000001/messages" || calls[0].Params.Get("messaging_type") != "RESPONSE" ||
		calls[0].Params.Get("access_token") != "page-token-1" {
		t.Errorf("Facebook call = %+v", calls[0])
	}
	if calls[1].Path != "/v27.0/me/messages" || calls[1].Params.Get("messaging_type") != "" {
		t.Errorf("Instagram call = %+v", calls[1])
	}
	if _, err := g.Send(ctx, Recipient{Platform: Facebook, AccountID: "1", ParticipantID: "../x"}, "Hi"); !errors.Is(err, ErrRejected) {
		t.Errorf("Send(not an id) error = %v", err)
	}
}

func TestGraphProfile(t *testing.T) {
	g, f := newFakeGraph(t, func(c graphCall) (int, string) {
		switch c.Path {
		case "/v27.0/2400000000000001":
			return 200, `{"name":"Jordan Example","id":"2400000000000001"}`
		case "/v27.0/6100000000000001":
			return 200, `{"name":null,"username":"sam.example","id":"6100000000000001"}`
		case "/v27.0/6100000000000002":
			return 200, `{"id":"6100000000000002"}`
		case "/v27.0/2400000000000009":
			// A Messenger account made with a phone number.
			return 400, graphErr(100, 2018218, "OAuthException")
		}
		return 404, graphErr(803, 0, "OAuthException")
	})
	ctx := context.Background()
	for _, c := range []struct {
		of   Recipient
		want string
	}{
		{Recipient{Platform: Facebook, AccountID: "101", ParticipantID: "2400000000000001", Token: "t"}, "Jordan Example"},
		{Recipient{Platform: Instagram, AccountID: "178", ParticipantID: "6100000000000001", Token: "t"}, "sam.example"},
		{Recipient{Platform: Instagram, AccountID: "178", ParticipantID: "6100000000000002", Token: "t"}, ""},
	} {
		if got, err := g.Profile(ctx, c.of); err != nil || got != c.want {
			t.Errorf("Profile(%s) = %q, %v; want %q", c.of.ParticipantID, got, err, c.want)
		}
	}
	calls := f.took()
	if calls[0].Params.Get("fields") != "name" || calls[1].Params.Get("fields") != "name,username" {
		t.Errorf("fields asked for: %q, %q", calls[0].Params.Get("fields"), calls[1].Params.Get("fields"))
	}
	if _, err := g.Profile(ctx, Recipient{Platform: Facebook, ParticipantID: "2400000000000009", Token: "t"}); !errors.Is(err, ErrRejected) {
		t.Errorf("Profile(no profile) error = %v, want ErrRejected", err)
	}
}

func TestGraphPublish(t *testing.T) {
	g, f := newFakeGraph(t, func(c graphCall) (int, string) {
		if c.Method == http.MethodPost && c.Path == "/v27.0/101000000000001/feed" {
			return 200, `{"id":"101000000000001_998877665544"}`
		}
		return 400, graphErr(100, 0, "OAuthException")
	})
	ctx := context.Background()
	page := PostTarget{Platform: Facebook, AccountID: "101000000000001", Token: "page-token-1"}
	id, err := g.Publish(ctx, page, OutgoingPost{Text: "Office hours this Saturday, 10 to 2.", Link: "https://example.test/hours"})
	if err != nil || id != "101000000000001_998877665544" {
		t.Fatalf("Publish() = %q, %v", id, err)
	}
	id, err = g.Publish(ctx, page, OutgoingPost{Text: "No link this time."})
	if err != nil || id == "" {
		t.Fatalf("Publish(no link) = %q, %v", id, err)
	}
	calls := f.took()
	if calls[0].Params.Get("message") != "Office hours this Saturday, 10 to 2." || calls[0].Params.Get("link") != "https://example.test/hours" ||
		calls[0].Params.Get("access_token") != "page-token-1" {
		t.Errorf("first call = %+v", calls[0])
	}
	if _, ok := calls[1].Params["link"]; ok {
		t.Errorf("a post with no link sent one: %+v", calls[1])
	}
}

func TestGraphErrors(t *testing.T) {
	cases := []struct {
		name      string
		status    int
		body      string
		rejected  bool
		reconnect bool
		window    bool
		throttled bool
	}{
		{"expired token", 400, graphErr(190, 463, "OAuthException"), true, true, false, false},
		{"revoked token", 400, graphErr(190, 460, "OAuthException"), true, true, false, false},
		{"token with no subcode", 400, graphErr(190, 0, "OAuthException"), true, true, false, false},
		{"app removed", 400, graphErr(190, 458, "OAuthException"), true, true, false, false},
		{"no Page role", 400, graphErr(100, 492, "OAuthException"), true, true, false, false},
		{"Messenger window", 400, graphErr(10, 2018278, "OAuthException"), true, false, true, false},
		{"Instagram window", 400, graphErr(10, 2534022, "OAuthException"), true, false, true, false},
		{"permission missing", 403, graphErr(10, 0, "OAuthException"), true, false, false, false},
		{"pages_messaging not reviewed", 400, graphErr(200, 2018028, "OAuthException"), true, false, false, false},
		{"person not available", 400, graphErr(551, 1545041, "OAuthException"), true, false, false, false},
		{"duplicate post", 400, graphErr(506, 0, "OAuthException"), true, false, false, false},
		{"app rate limit", 400, graphErr(4, 0, "OAuthException"), false, false, false, true},
		{"user rate limit", 400, graphErr(17, 0, "OAuthException"), false, false, false, true},
		{"Page rate limit", 400, graphErr(32, 0, "OAuthException"), false, false, false, true},
		{"Messenger rate limit", 400, graphErr(613, 2534040, "OAuthException"), false, false, false, true},
		{"Pages business use case limit", 400, graphErr(80001, 0, "OAuthException"), false, false, false, true},
		{"Instagram business use case limit", 400, graphErr(80002, 0, "OAuthException"), false, false, false, true},
		{"Messenger business use case limit", 400, graphErr(80006, 0, "OAuthException"), false, false, false, true},
		{"429 with no body", 429, "", false, false, false, true},
		{"unknown error", 500, graphErr(1, 0, "OAuthException"), false, false, false, false},
		{"service down", 503, graphErr(2, 0, "OAuthException"), false, false, false, false},
		{"transient", 400, `{"error":{"type":"OAuthException","code":100,"is_transient":true}}`, false, false, false, false},
		{"a 502 from a proxy", 502, "<html>Bad Gateway</html>", false, false, false, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			g, _ := newFakeGraph(t, func(graphCall) (int, string) { return c.status, c.body })
			to := Recipient{Platform: Facebook, AccountID: "101000000000001", ParticipantID: "2400000000000001", Token: "page-token-1"}
			_, err := g.Send(context.Background(), to, "Hello from the office")
			if err == nil {
				t.Fatal("Send() succeeded")
			}
			got := [4]bool{errors.Is(err, ErrRejected), errors.Is(err, ErrNeedsReconnect), errors.Is(err, ErrWindowClosed), errors.Is(err, ErrThrottled)}
			if want := [4]bool{c.rejected, c.reconnect, c.window, c.throttled}; got != want {
				t.Errorf("Send() error %v is rejected/reconnect/window/throttled %v, want %v", err, got, want)
			}
			// The failures the workers record, as they would for the stand-in.
			wantFailure := FailUnknown
			switch {
			case c.window:
				wantFailure = FailWindowClosed
			case c.rejected, c.throttled:
				wantFailure = FailRejected
			}
			if f := failureFor(err); f != wantFailure {
				t.Errorf("failureFor() = %s, want %s", f, wantFailure)
			}
			for _, secret := range []string{"page-token-1", testAppSecret, "Hello from the office", "A message from Meta"} {
				if strings.Contains(err.Error(), secret) {
					t.Errorf("the error %q holds %q", err, secret)
				}
			}
		})
	}
}

func TestGraphTransportErrorsHoldNoSecrets(t *testing.T) {
	g := NewGraph(testAppID, testAppSecret, "")
	g.BaseURL = "http://127.0.0.1:1" // nothing listens there
	g.HTTP = &http.Client{Timeout: 2 * time.Second}
	_, err := g.Connect(context.Background(), "a-secret-code", "https://app.example.test/", false)
	if err == nil || errors.Is(err, ErrRejected) {
		t.Fatalf("Connect() error = %v, want an unknown error", err)
	}
	for _, secret := range []string{testAppSecret, "a-secret-code", "client_secret"} {
		if strings.Contains(err.Error(), secret) {
			t.Errorf("the error %q holds %q", err, secret)
		}
	}
	_, err = g.Send(context.Background(), Recipient{Platform: Facebook, AccountID: "101", ParticipantID: "2400000000000001", //nolint:gosec // fictional
		Token: "page-token-secret"}, "Hello")
	if err == nil || strings.Contains(err.Error(), "page-token-secret") || strings.Contains(err.Error(), "2400000000000001") {
		t.Errorf("Send() error = %v", err)
	}
}

func TestGraphVersion(t *testing.T) {
	for v, ok := range map[string]bool{"v27.0": true, "v9.0": true, "v26.0": true, "27.0": false, "v27": false, "latest": false, "": false} {
		if ValidGraphVersion(v) != ok {
			t.Errorf("ValidGraphVersion(%q) = %v", v, !ok)
		}
	}
	g, f := newFakeGraph(t, func(graphCall) (int, string) { return 200, `{"id":"1_2"}` })
	g.Version = "v26.0"
	if _, err := g.Publish(context.Background(), PostTarget{Platform: Facebook, AccountID: "1", Token: "t"}, OutgoingPost{Text: "x"}); err != nil {
		t.Fatal(err)
	}
	if p := f.took()[0].Path; p != "/v26.0/1/feed" {
		t.Errorf("path = %q", p)
	}
}
