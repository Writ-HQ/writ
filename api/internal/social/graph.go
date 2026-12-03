package social

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Graph is Meta for real: a client for Meta's Graph API (decision 0029).
// It uses Facebook Login's tokens (Pages, and the Instagram professional
// accounts linked to them), not Instagram Login's.
//
// It never logs, and its errors never hold, an access token, the app
// secret, the text of a message or post, or anyone's name: errors name
// what was being done, Meta's error code and subcode, and Meta's trace id.
type Graph struct {
	// AppID and AppSecret are the Meta app's (META_APP_ID,
	// META_APP_SECRET).
	AppID     string
	AppSecret string
	// Version is the Graph API version every call names, such as v27.0
	// (META_GRAPH_VERSION, default DefaultGraphVersion).
	Version string
	// BaseURL is where the Graph API is, without the version; empty is
	// https://graph.facebook.com. Tests point it at a server of their own.
	BaseURL string
	// HTTP makes the calls; nil is a client with graphTimeout.
	HTTP *http.Client
}

// DefaultGraphVersion is the Graph API version Writ was written against:
// the latest when it was (released 2026-11-04). Meta keeps each version
// for about two years; moving to a newer one is a config change
// (META_GRAPH_VERSION) after reading Meta's changelog.
const DefaultGraphVersion = "v27.0"

var graphVersionShape = regexp.MustCompile(`^v[1-9][0-9]?\.[0-9]$`)

// ValidGraphVersion reports whether v is the shape of a Graph API version.
func ValidGraphVersion(v string) bool { return graphVersionShape.MatchString(v) }

const (
	graphBaseURL = "https://graph.facebook.com"
	// graphTimeout bounds one call; callers' contexts bound them further.
	graphTimeout = 30 * time.Second
	// maxGraphBody is the most of an answer from Meta that is read.
	maxGraphBody = 1 << 20
	// maxPagePages bounds how many pages of /me/accounts are read (100
	// Pages each).
	maxPagePages = 10
)

// pageWebhookFields are the Page webhook fields Writ subscribes each Page
// to: messages sent to the Page, what the Page sent (echoes), and messages
// in conversations another app is answering (standby). The Instagram
// account linked to the Page sends its messages through the same
// subscription, with the Instagram "messages" field chosen in the app's
// dashboard (decision 0029).
var pageWebhookFields = []string{"messages", "message_echoes", "standby"}

// NewGraph returns a client for the Graph API at version, or at
// DefaultGraphVersion if version is "".
func NewGraph(appID, appSecret, version string) *Graph {
	if version == "" {
		version = DefaultGraphVersion
	}
	return &Graph{AppID: appID, AppSecret: appSecret, Version: version}
}

// GraphError is an error answer from the Graph API. It is ErrRejected,
// ErrNeedsReconnect, ErrWindowClosed or ErrThrottled as Meta's code and
// subcode say (see graphKind).
type GraphError struct {
	// Doing is what Writ was doing, such as "sending a message".
	Doing string
	// Status is the HTTP status.
	Status int
	// Type, Code and Subcode are Meta's error type, code and
	// error_subcode.
	Type    string
	Code    int
	Subcode int
	// Transient is Meta's is_transient.
	Transient bool
	// TraceID is Meta's fbtrace_id, for asking Meta about the error.
	TraceID string
}

func (e *GraphError) Error() string {
	return fmt.Sprintf("social: %s: Meta answered %d (%s code %d, subcode %d, trace %s)",
		e.Doing, e.Status, e.Type, e.Code, e.Subcode, e.TraceID)
}

// Is matches the error to the module's categories.
func (e *GraphError) Is(target error) bool {
	k := e.kind()
	switch target {
	case ErrRejected:
		return k == kindRejected || k == kindReconnect || k == kindWindow
	case ErrNeedsReconnect:
		return k == kindReconnect
	case ErrWindowClosed:
		return k == kindWindow
	case ErrThrottled:
		return k == kindThrottled
	}
	return false
}

type graphKind int

const (
	// kindUnknown: Meta's trouble, which may pass; whether it was done is
	// not known.
	kindUnknown graphKind = iota
	// kindRejected: refused for good (a permission missing, a bad
	// request, a person who cannot be messaged).
	kindRejected
	// kindReconnect: the token was revoked or has expired.
	kindReconnect
	// kindWindow: a reply outside the 24 hours Meta allows.
	kindWindow
	// kindThrottled: a rate limit; nothing was done.
	kindThrottled
)

// kind sorts an error by Meta's code and subcode (Graph API error
// handling, Messenger Platform error codes and rate limiting pages; see
// decision 0029).
func (e *GraphError) kind() graphKind {
	switch e.Subcode {
	// Authentication subcodes: app not installed, checkpointed, password
	// changed, expired, unconfirmed, invalid token, no Page role.
	case 458, 459, 460, 463, 464, 467, 492:
		return kindReconnect
	// Outside the messaging window: Messenger, then Instagram.
	case 2018278, 2534022:
		if e.Code == 10 {
			return kindWindow
		}
	}
	switch {
	case e.Code == 190 || e.Code == 102:
		return kindReconnect
	// Application, user, Page and custom rate limits, and the business
	// use case limits (80001 Pages, 80002 Instagram, 80006 Messenger).
	case e.Code == 4 || e.Code == 17 || e.Code == 32 || e.Code == 341 || e.Code == 613 ||
		(e.Code >= 80000 && e.Code <= 80014):
		return kindThrottled
	case e.Code == 1 || e.Code == 2 || e.Transient || e.Status >= 500:
		return kindUnknown
	case e.Status >= 400:
		return kindRejected
	}
	return kindUnknown
}

// graphErrorBody is how the Graph API answers with an error.
type graphErrorBody struct {
	Error *struct {
		Type        string `json:"type"`
		Code        int    `json:"code"`
		Subcode     int    `json:"error_subcode"`
		IsTransient bool   `json:"is_transient"`
		TraceID     string `json:"fbtrace_id"`
	} `json:"error"`
}

// appSecretProof is the HMAC-SHA256 of token with the app secret, in hex,
// which Meta checks on every call that sends it ("Require App Secret").
func appSecretProof(token, secret string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(token))
	return hex.EncodeToString(mac.Sum(nil))
}

// call makes one call to the Graph API. params go in the query of a GET
// or DELETE and in the form body of a POST; token, if not "", is sent
// with its appsecret_proof. out, if not nil, takes the JSON answer.
func (g *Graph) call(ctx context.Context, doing, method, path string, params url.Values, token string, out any) error {
	if params == nil {
		params = url.Values{}
	}
	if token != "" {
		params.Set("access_token", token)
		params.Set("appsecret_proof", appSecretProof(token, g.AppSecret))
	}
	base := g.BaseURL
	if base == "" {
		base = graphBaseURL
	}
	version := g.Version
	if version == "" {
		version = DefaultGraphVersion
	}
	target := strings.TrimRight(base, "/") + "/" + version + path
	var body io.Reader
	if method == http.MethodPost {
		body = strings.NewReader(params.Encode())
	} else {
		target += "?" + params.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, method, target, body)
	if err != nil {
		return fmt.Errorf("social: %s: making the request", doing)
	}
	if method == http.MethodPost {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "Writ")
	client := g.HTTP
	if client == nil {
		client = &http.Client{Timeout: graphTimeout}
	}
	resp, err := client.Do(req)
	if err != nil {
		// A *url.Error repeats the address, which holds the token and,
		// for the code exchange, the app secret: keep only its cause.
		var uerr *url.Error
		if errors.As(err, &uerr) {
			err = uerr.Err
		}
		return fmt.Errorf("social: %s: calling Meta: %w", doing, err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxGraphBody))
	if err != nil {
		return fmt.Errorf("social: %s: reading Meta's answer: %w", doing, err)
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		ge := &GraphError{Doing: doing, Status: resp.StatusCode}
		var eb graphErrorBody
		if json.Unmarshal(raw, &eb) == nil && eb.Error != nil {
			ge.Type, ge.Code, ge.Subcode = eb.Error.Type, eb.Error.Code, eb.Error.Subcode
			ge.Transient, ge.TraceID = eb.Error.IsTransient, eb.Error.TraceID
		} else if resp.StatusCode == http.StatusTooManyRequests {
			ge.Code = 4
		}
		return ge
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return fmt.Errorf("social: %s: Meta's answer is not the JSON expected", doing)
	}
	return nil
}

// errMalformed is an answer from Meta without what it should have.
func errMalformed(doing string) error {
	return fmt.Errorf("social: %s: Meta's answer is missing what Writ needs", doing)
}

type graphToken struct {
	AccessToken string `json:"access_token"`
}

type graphPage struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	AccessToken string `json:"access_token"`
	Instagram   *struct {
		ID       string `json:"id"`
		Username string `json:"username"`
		Name     string `json:"name"`
	} `json:"instagram_business_account"`
}

type graphPages struct {
	Data   []graphPage `json:"data"`
	Paging struct {
		Cursors struct {
			After string `json:"after"`
		} `json:"cursors"`
		Next string `json:"next"`
	} `json:"paging"`
}

type graphSuccess struct {
	Success bool `json:"success"`
}

// Connect exchanges the code (sent with the same redirect URI as the
// login dialog) for a user token, that for a long-lived user token, and
// that for the Pages the person allowed, with long-lived Page tokens and
// the Instagram accounts linked to them; then it subscribes each Page to
// the webhook. The user tokens are not kept.
func (g *Graph) Connect(ctx context.Context, code, redirectURI string) ([]Grant, error) {
	var short graphToken
	if err := g.call(ctx, "exchanging the login code", http.MethodGet, "/oauth/access_token", url.Values{
		"client_id": {g.AppID}, "client_secret": {g.AppSecret}, "redirect_uri": {redirectURI}, "code": {code},
	}, "", &short); err != nil {
		return nil, err
	}
	if short.AccessToken == "" {
		return nil, errMalformed("exchanging the login code")
	}
	var long graphToken
	if err := g.call(ctx, "getting a long-lived token", http.MethodGet, "/oauth/access_token", url.Values{
		"grant_type": {"fb_exchange_token"}, "client_id": {g.AppID}, "client_secret": {g.AppSecret},
		"fb_exchange_token": {short.AccessToken},
	}, "", &long); err != nil {
		return nil, err
	}
	if long.AccessToken == "" {
		return nil, errMalformed("getting a long-lived token")
	}
	pages, err := g.pages(ctx, long.AccessToken)
	if err != nil {
		return nil, err
	}
	var grants []Grant
	for _, p := range pages {
		if !validMetaID(p.ID) || p.AccessToken == "" {
			// No token: the person has no task on the Page that allows one.
			continue
		}
		if err := g.subscribe(ctx, p.ID, p.AccessToken); err != nil {
			return nil, err
		}
		grants = append(grants, Grant{Platform: Facebook, ExternalID: p.ID, Name: p.Name, Token: p.AccessToken})
		if ig := p.Instagram; ig != nil && validMetaID(ig.ID) {
			name := ig.Username
			if name == "" {
				name = ig.Name
			}
			grants = append(grants, Grant{Platform: Instagram, ExternalID: ig.ID, Name: name, Token: p.AccessToken, PageID: p.ID})
		}
	}
	return grants, nil
}

// pages lists the Pages the person allowed, with their tokens and linked
// Instagram accounts.
func (g *Graph) pages(ctx context.Context, userToken string) ([]graphPage, error) {
	var out []graphPage
	after := ""
	for range maxPagePages {
		params := url.Values{
			"fields": {"id,name,access_token,instagram_business_account{id,username,name}"},
			"limit":  {"100"},
		}
		if after != "" {
			params.Set("after", after)
		}
		var page graphPages
		if err := g.call(ctx, "listing the Pages", http.MethodGet, "/me/accounts", params, userToken, &page); err != nil {
			return nil, err
		}
		out = append(out, page.Data...)
		if page.Paging.Next == "" || page.Paging.Cursors.After == "" || len(page.Data) == 0 {
			break
		}
		after = page.Paging.Cursors.After
	}
	return out, nil
}

// subscribe subscribes a Page to the app's webhook, with its Page token.
func (g *Graph) subscribe(ctx context.Context, pageID, pageToken string) error {
	var ok graphSuccess
	if err := g.call(ctx, "subscribing a Page to the webhook", http.MethodPost, "/"+pageID+"/subscribed_apps", url.Values{
		"subscribed_fields": {strings.Join(pageWebhookFields, ",")},
	}, pageToken, &ok); err != nil {
		return err
	}
	if !ok.Success {
		return errMalformed("subscribing a Page to the webhook")
	}
	return nil
}

// Unsubscribe removes the app from a Page's subscriptions, with the app's
// own token (Meta's reference for the Page's subscribed_apps edge).
func (g *Graph) Unsubscribe(ctx context.Context, pageID string) error {
	if !validMetaID(pageID) {
		return &GraphError{Doing: "unsubscribing a Page", Status: http.StatusBadRequest}
	}
	var ok graphSuccess
	if err := g.call(ctx, "unsubscribing a Page", http.MethodDelete, "/"+pageID+"/subscribed_apps", nil,
		g.AppID+"|"+g.AppSecret, &ok); err != nil {
		return err
	}
	if !ok.Success {
		return errMalformed("unsubscribing a Page")
	}
	return nil
}

// Send sends a text reply with the Page's token: through the Messenger
// Platform's Send API for a Page, and through the Page's messages edge
// for its Instagram account.
func (g *Graph) Send(ctx context.Context, to Recipient, text string) (string, error) {
	const doing = "sending a message"
	if !validMetaID(to.AccountID) || !validMetaID(to.ParticipantID) {
		return "", &GraphError{Doing: doing, Status: http.StatusBadRequest}
	}
	recipient, _ := json.Marshal(map[string]string{"id": to.ParticipantID})
	message, _ := json.Marshal(map[string]string{"text": text})
	params := url.Values{"recipient": {string(recipient)}, "message": {string(message)}}
	path := "/me/messages"
	if to.Platform == Facebook {
		// A reply to someone who wrote, within the 24 hours.
		params.Set("messaging_type", "RESPONSE")
		path = "/" + to.AccountID + "/messages"
	}
	var out struct {
		MessageID string `json:"message_id"`
	}
	if err := g.call(ctx, doing, http.MethodPost, path, params, to.Token, &out); err != nil {
		return "", err
	}
	if out.MessageID == "" {
		return "", errMalformed(doing)
	}
	return out.MessageID, nil
}

// Profile asks for the name of someone who wrote: their name on Facebook
// (Messenger's user profile), or their name or else username on
// Instagram.
func (g *Graph) Profile(ctx context.Context, of Recipient) (string, error) {
	const doing = "asking for a name"
	if !validMetaID(of.ParticipantID) {
		return "", &GraphError{Doing: doing, Status: http.StatusBadRequest}
	}
	fields := "name"
	if of.Platform == Instagram {
		fields = "name,username"
	}
	var out struct {
		Name     string `json:"name"`
		Username string `json:"username"`
	}
	if err := g.call(ctx, doing, http.MethodGet, "/"+of.ParticipantID, url.Values{"fields": {fields}}, of.Token, &out); err != nil {
		return "", err
	}
	if out.Name != "" {
		return out.Name, nil
	}
	return out.Username, nil
}

// Publish posts on the Page's feed, with the Page's token.
func (g *Graph) Publish(ctx context.Context, page PageToken, text, link string) (string, error) {
	const doing = "publishing a post"
	if !validMetaID(page.PageID) {
		return "", &GraphError{Doing: doing, Status: http.StatusBadRequest}
	}
	params := url.Values{"message": {text}}
	if link != "" {
		params.Set("link", link)
	}
	var out struct {
		ID string `json:"id"`
	}
	if err := g.call(ctx, doing, http.MethodPost, "/"+page.PageID+"/feed", params, page.Token, &out); err != nil {
		return "", err
	}
	if out.ID == "" {
		return "", errMalformed(doing)
	}
	return out.ID, nil
}

// validAppID reports whether s is the shape of a Meta app id.
func validAppID(s string) bool {
	if len(s) < 5 || len(s) > 20 {
		return false
	}
	_, err := strconv.ParseUint(s, 10, 64)
	return err == nil
}
