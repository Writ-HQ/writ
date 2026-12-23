package e2e

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Writ-HQ/writ/api/internal/apierror"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/files"
	"github.com/Writ-HQ/writ/api/internal/oapi"
	"github.com/Writ-HQ/writ/api/internal/social"
)

// Everyone here is fictional, and Meta is a stand-in.

const (
	metaSecret      = "test-app-secret"
	metaVerifyToken = "test-verify-token-0001"
)

// recordingMeta is the stand-in for Meta that the API and the worker
// share: it connects like social.StandIn, and remembers what it sends.
type recordingMeta struct {
	social.StandIn
	mu           sync.Mutex
	sent         []sentReply
	posts        []publishedPost
	containers   map[string]social.OutgoingPost
	unsubscribed []string
	throttled    map[string]bool
	// beforeRefusing runs, for a reply with that text, between the worker
	// reading the token and Meta refusing it.
	beforeRefusing map[string]func()
	// expiredFor are the people whose names Meta refuses to give because
	// the token no longer works.
	expiredFor map[string]bool
	// commentCalls are the replies to comments, and the comments hidden,
	// shown and deleted (social_comments_test.go).
	commentCalls []commentCall
}

// whileRefusing makes Meta refuse a reply with text as with an expired
// token, after running fn.
func (m *recordingMeta) whileRefusing(text string, fn func()) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.beforeRefusing == nil {
		m.beforeRefusing = map[string]func(){}
	}
	m.beforeRefusing[text] = fn
}

// refuseNameOf makes Meta answer a name lookup for participant as with an
// expired token.
func (m *recordingMeta) refuseNameOf(participant string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.expiredFor == nil {
		m.expiredFor = map[string]bool{}
	}
	m.expiredFor[participant] = true
}

func (m *recordingMeta) Unsubscribe(_ context.Context, pageID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.unsubscribed = append(m.unsubscribed, pageID)
	return nil
}

// unsubscribedFrom returns how often a Page was unsubscribed.
func (m *recordingMeta) unsubscribedFrom(pageID string) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := 0
	for _, p := range m.unsubscribed {
		if p == pageID {
			n++
		}
	}
	return n
}

type publishedPost struct {
	target   social.PostTarget
	text     string
	link     string
	pictures []social.OutgoingPicture
	// container is, on Instagram, the container published.
	container string
	id        string
}

func (m *recordingMeta) Publish(_ context.Context, to social.PostTarget, post social.OutgoingPost) (string, error) {
	text := post.Text
	if text == "rejected" {
		return "", social.ErrRejected
	}
	if text == "token expired" {
		return "", metaTokenExpired
	}
	if strings.HasPrefix(text, "throttled once") && m.throttledOnce(text) {
		return "", social.ErrThrottled
	}
	if to.Platform == social.Instagram && !m.prepared(post.Container) {
		return "", social.ErrRejected
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	id := to.AccountID + "_" + strconv.FormatInt(time.Now().UnixNano(), 10)
	m.posts = append(m.posts, publishedPost{target: to, text: text, link: post.Link, pictures: post.Pictures,
		container: post.Container, id: id})
	return id, nil
}

// Prepare makes an Instagram container, as Meta does, and remembers it
// and its pictures.
func (m *recordingMeta) Prepare(ctx context.Context, to social.PostTarget, post social.OutgoingPost) (string, error) {
	if strings.HasPrefix(post.Text, "prepare throttled once") && m.throttledOnce("prepare "+post.Text) {
		return "", social.ErrThrottled
	}
	id, err := m.StandIn.Prepare(ctx, to, post)
	if err != nil {
		return "", err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.containers == nil {
		m.containers = map[string]social.OutgoingPost{}
	}
	m.containers[id] = post
	return id, nil
}

// prepared reports whether Prepare made a container.
func (m *recordingMeta) prepared(container string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	_, ok := m.containers[container]
	return ok
}

// containersFor counts the containers made for posts with text.
func (m *recordingMeta) containersFor(text string) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := 0
	for _, p := range m.containers {
		if p.Text == text {
			n++
		}
	}
	return n
}

// publishedOn returns what was published on a Page or Instagram account.
func (m *recordingMeta) publishedOn(accountID string) []publishedPost {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []publishedPost
	for _, p := range m.posts {
		if p.target.AccountID == accountID {
			out = append(out, p)
		}
	}
	return out
}

type sentReply struct {
	to   social.Recipient
	text string
	id   string
}

// metaTokenExpired is Meta's answer when the Page's token no longer works.
var metaTokenExpired = &social.GraphError{Doing: "sending a message", Status: 400, Type: "OAuthException", Code: 190, Subcode: 463}

// metaOutsideWindow is Meta's answer to a reply after the 24 hours.
var metaOutsideWindow = &social.GraphError{Doing: "sending a message", Status: 400, Type: "OAuthException", Code: 10, Subcode: 2018278}

// throttledOnce reports whether Meta should ask Writ to slow down for
// key, which it does the first time only.
func (m *recordingMeta) throttledOnce(key string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.throttled == nil {
		m.throttled = map[string]bool{}
	}
	if m.throttled[key] {
		return false
	}
	m.throttled[key] = true
	return true
}

func (m *recordingMeta) Send(_ context.Context, to social.Recipient, text string) (string, error) {
	m.mu.Lock()
	before := m.beforeRefusing[text]
	m.mu.Unlock()
	if before != nil {
		before()
		return "", metaTokenExpired
	}
	switch {
	case text == "rejected":
		return "", social.ErrRejected
	case text == "outside the window":
		return "", metaOutsideWindow
	case text == "token expired":
		return "", metaTokenExpired
	case strings.HasPrefix(text, "throttled once") && m.throttledOnce(text):
		return "", social.ErrThrottled
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	id := "m_sent_" + uuid.NewString()
	m.sent = append(m.sent, sentReply{to: to, text: text, id: id})
	return id, nil
}

func (m *recordingMeta) Profile(_ context.Context, of social.Recipient) (string, error) {
	m.mu.Lock()
	expired := m.expiredFor[of.ParticipantID]
	m.mu.Unlock()
	if expired {
		return "", metaTokenExpired
	}
	return "Jordan Example " + of.ParticipantID[len(of.ParticipantID)-4:], nil
}

// sentTo returns what was sent to a participant.
func (m *recordingMeta) sentTo(participant string) []sentReply {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []sentReply
	for _, s := range m.sent {
		if s.to.ParticipantID == participant {
			out = append(out, s)
		}
	}
	return out
}

var testMeta = &recordingMeta{}

func testSealer(t *testing.T) *social.Sealer {
	t.Helper()
	s, err := social.NewSealer(bytes.Repeat([]byte{7}, social.KeySize))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// socialOptionsWith is the social module's options, as cmd/server sets
// them, with the file store pictures are kept in.
func socialOptionsWith(t *testing.T, store files.Store) social.Options {
	t.Helper()
	return social.Options{Meta: testMeta, Sealer: testSealer(t), AppSecret: metaSecret, VerifyToken: metaVerifyToken,
		Files: store}
}

func socialAccountsPath(tenantID uuid.UUID) string {
	return "/v1/tenants/" + tenantID.String() + "/social-accounts"
}

func threadsPath(tenantID uuid.UUID) string {
	return "/v1/tenants/" + tenantID.String() + "/social-threads"
}

func threadPath(tenantID, threadID uuid.UUID) string {
	return threadsPath(tenantID) + "/" + threadID.String()
}

func connectSocial(t *testing.T, api http.Handler, as person, tenantID uuid.UUID, code string) oapi.ConnectSocialAccountsResult {
	t.Helper()
	rec := call(t, api, as, http.MethodPost, socialAccountsPath(tenantID)+"/connect",
		map[string]any{"code": code, "redirect_uri": "https://app.example.test/en/settings/social"})
	requireStatus(t, rec, http.StatusOK)
	return decode[oapi.ConnectSocialAccountsResult](t, rec)
}

// participantID returns a new id of the shape Meta gives people.
// participantSeq makes each participant's last four digits differ, so
// their names (nameOf) differ too: a clock that counts in microseconds
// would often give two the same.
var participantSeq atomic.Int64

func participantID() string {
	base := time.Now().UnixNano() % 1_000_000_000_000_000 / 10_000 * 10_000
	return strconv.FormatInt(2_000_000_000_000_000+base+participantSeq.Add(1)%10_000, 10)
}

// metaMessage is one message as Meta's webhook carries it.
type metaMessage struct {
	from, to string
	mid      string
	text     string
	echo     bool
	deleted  bool
	images   int
	at       time.Time
}

// postWebhook sends Meta's webhook for one account, signed with secret.
func postWebhook(t *testing.T, api http.Handler, object, accountID, secret string, messages ...metaMessage) *httptest.ResponseRecorder {
	t.Helper()
	var events []map[string]any
	for _, m := range messages {
		msg := map[string]any{"mid": m.mid}
		if m.text != "" {
			msg["text"] = m.text
		}
		if m.echo {
			msg["is_echo"] = true
		}
		if m.deleted {
			msg["is_deleted"] = true
		}
		var attachments []map[string]any
		for range m.images {
			attachments = append(attachments, map[string]any{"type": "image", "payload": map[string]any{"url": "https://example.test/i.jpg"}})
		}
		if attachments != nil {
			msg["attachments"] = attachments
		}
		at := m.at
		if at.IsZero() {
			at = time.Now()
		}
		events = append(events, map[string]any{
			"sender": map[string]any{"id": m.from}, "recipient": map[string]any{"id": m.to},
			"timestamp": at.UnixMilli(), "message": msg,
		})
	}
	body, err := json.Marshal(map[string]any{
		"object": object,
		"entry":  []map[string]any{{"id": accountID, "time": time.Now().UnixMilli(), "messaging": events}},
	})
	if err != nil {
		t.Fatal(err)
	}
	return postRawWebhook(t, api, body, secret)
}

// postRawWebhook sends a webhook body as it is, signed with secret.
func postRawWebhook(t *testing.T, api http.Handler, body []byte, secret string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/v1/webhooks/meta", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	req.Header.Set("X-Hub-Signature-256", "sha256="+hex.EncodeToString(mac.Sum(nil)))
	req.Header.Set("X-Request-ID", "req-tenants")
	rec := httptest.NewRecorder()
	api.ServeHTTP(rec, req)
	return rec
}

func listThreads(t *testing.T, api http.Handler, as person, tenantID uuid.UUID, query string) []oapi.SocialThread {
	t.Helper()
	rec := call(t, api, as, http.MethodGet, threadsPath(tenantID)+query, nil)
	requireStatus(t, rec, http.StatusOK)
	return decode[oapi.SocialThreadPage](t, rec).Data
}

func unreadCount(t *testing.T, api http.Handler, as person, tenantID uuid.UUID) int {
	t.Helper()
	rec := call(t, api, as, http.MethodGet, "/v1/tenants/"+tenantID.String()+"/inbox-summary", nil)
	requireStatus(t, rec, http.StatusOK)
	return decode[oapi.InboxSummary](t, rec).Unread
}

func threadWith(t *testing.T, api http.Handler, as person, tenantID uuid.UUID, participantName string) oapi.SocialThread {
	t.Helper()
	for _, th := range listThreads(t, api, as, tenantID, "?limit=100") {
		if th.ParticipantName != nil && *th.ParticipantName == participantName {
			return th
		}
	}
	t.Fatalf("no conversation with %s", participantName)
	return oapi.SocialThread{}
}

func listMessages(t *testing.T, api http.Handler, as person, tenantID, threadID uuid.UUID) []oapi.SocialMessage {
	t.Helper()
	rec := call(t, api, as, http.MethodGet, threadPath(tenantID, threadID)+"/messages?limit=100", nil)
	requireStatus(t, rec, http.StatusOK)
	return decode[oapi.SocialMessagePage](t, rec).Data
}

// waitFor reads until ok says yes.
func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatalf("still waiting for %s", what)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// nameOf is the name recordingMeta gives a participant.
func nameOf(participant string) string {
	return "Jordan Example " + participant[len(participant)-4:]
}

// Someone with no Instagram account connects only their Page (decision
// 0099).
func TestConnectFacebookOnly(t *testing.T) {
	api := newAPI(t, auth.Options{})
	tm := newTeam(t, api)
	rec := call(t, api, tm.people["admin"], http.MethodPost, socialAccountsPath(tm.tenant.Id)+"/connect", map[string]any{
		"code": "code-" + uuid.NewString(), "redirect_uri": "https://app.example.test/", "facebook_only": true})
	requireStatus(t, rec, http.StatusOK)
	got := decode[oapi.ConnectSocialAccountsResult](t, rec)
	if len(got.Connected) != 1 || got.Connected[0].Platform != oapi.Facebook {
		t.Fatalf("connected = %+v, want one Page and nothing else", got.Connected)
	}
}

func TestSocialInbox(t *testing.T) {
	api := newAPI(t, auth.Options{})
	startMailWorker(t)
	tm := newTeam(t, api)
	admin, staff, volunteer := tm.people["admin"], tm.people["staff"], tm.people["volunteer"]
	tenant := tm.tenant.Id

	// Volunteers see none of it; staff work the inbox; owners and admins
	// connect accounts.
	requireError(t, call(t, api, volunteer, http.MethodGet, socialAccountsPath(tenant), nil), http.StatusForbidden, apierror.PermissionDenied)
	requireError(t, call(t, api, volunteer, http.MethodGet, threadsPath(tenant), nil), http.StatusForbidden, apierror.PermissionDenied)
	requireError(t, call(t, api, volunteer, http.MethodGet, "/v1/tenants/"+tenant.String()+"/inbox-summary", nil),
		http.StatusForbidden, apierror.PermissionDenied)
	requireError(t, call(t, api, staff, http.MethodPost, socialAccountsPath(tenant)+"/connect",
		map[string]any{"code": "x", "redirect_uri": "https://app.example.test/"}), http.StatusForbidden, apierror.PermissionDenied)
	requireError(t, call(t, api, admin, http.MethodPost, socialAccountsPath(tenant)+"/connect",
		map[string]any{"code": "rejected", "redirect_uri": "https://app.example.test/"}), http.StatusUnprocessableEntity, apierror.ValidationFailed)
	requireError(t, call(t, api, admin, http.MethodPost, socialAccountsPath(tenant)+"/connect",
		map[string]any{"code": "x", "redirect_uri": "not a url"}), http.StatusUnprocessableEntity, apierror.ValidationFailed)

	code := "code-" + uuid.NewString()
	got := connectSocial(t, api, admin, tenant, code)
	if len(got.Connected) != 2 || len(got.Taken) != 0 {
		t.Fatalf("connected = %+v", got)
	}
	page, insta := got.Connected[0], got.Connected[1]
	if page.Platform != oapi.Facebook || insta.Platform != oapi.Instagram || page.Status != oapi.SocialAccountStatusConnected ||
		page.ConnectedBy != admin.id || page.DisconnectedAt != nil {
		t.Errorf("accounts = %+v, %+v", page, insta)
	}
	rec := call(t, api, staff, http.MethodGet, socialAccountsPath(tenant), nil)
	requireStatus(t, rec, http.StatusOK)
	if accounts := decode[oapi.SocialAccountPage](t, rec).Data; len(accounts) != 2 {
		t.Errorf("staff see %d accounts", len(accounts))
	}
	// Connecting again refreshes, and adds nothing.
	if again := connectSocial(t, api, admin, tenant, code); len(again.Connected) != 2 || again.Connected[0].Id != page.Id {
		t.Errorf("connecting again = %+v", again)
	}

	// Another tenant, here a campaign, cannot take the office's Page while
	// the office has it.
	outsider := newPlatformAdmin(t, api)
	campaign := createTenantOfKind(t, api, outsider, "Example Campaign", oapi.TenantKindCampaign).Id
	taken := connectSocial(t, api, outsider, campaign, code)
	if len(taken.Connected) != 0 || len(taken.Taken) != 2 || taken.Taken[0].ExternalId != page.ExternalId {
		t.Errorf("connecting a taken Page = %+v", taken)
	}

	// Someone writes to the Page.
	alex := participantID()
	first := metaMessage{from: alex, to: page.ExternalId, mid: "m_" + uuid.NewString(), text: "Is the office open on Friday?"}
	requireStatus(t, postWebhook(t, api, "page", page.ExternalId, metaSecret, first), http.StatusOK)
	// Meta sends it again; it is kept once.
	requireStatus(t, postWebhook(t, api, "page", page.ExternalId, metaSecret, first), http.StatusOK)
	waitFor(t, "the participant's name", func() bool {
		threads := listThreads(t, api, staff, tenant, "?account_id="+page.Id.String())
		return len(threads) == 1 && threads[0].ParticipantName != nil
	})
	thread := threadWith(t, api, staff, tenant, nameOf(alex))
	if thread.AccountId != page.Id || thread.AccountName != page.Name || thread.Platform != oapi.Facebook || !thread.Unread || thread.Status != oapi.SocialThreadStatusOpen ||
		thread.Preview == nil || *thread.Preview != first.text || thread.ReplyUntil == nil || thread.Person != nil {
		t.Errorf("thread = %+v", thread)
	}
	// It counts as unread, and the unread filter finds it.
	if n := unreadCount(t, api, staff, tenant); n != 1 {
		t.Errorf("unread count = %d, want 1", n)
	}
	if n := len(listThreads(t, api, staff, tenant, "?unread=true")); n != 1 {
		t.Errorf("unread conversations = %d, want 1", n)
	}
	if n := len(listThreads(t, api, staff, tenant, "?unread=false")); n != 0 {
		t.Errorf("read conversations = %d, want 0", n)
	}
	requireError(t, call(t, api, staff, http.MethodGet, threadsPath(tenant)+"?unread=maybe", nil), http.StatusBadRequest, apierror.BadRequest)
	messages := listMessages(t, api, staff, tenant, thread.Id)
	if len(messages) != 1 || messages[0].Direction != oapi.In || messages[0].Status != oapi.SocialMessageStatusReceived ||
		*messages[0].Text != first.text || len(messages[0].Attachments) != 0 || messages[0].SentBy != nil {
		t.Fatalf("messages = %+v", messages)
	}

	// Badly signed, or not configured: refused, and nothing is recorded.
	forged := metaMessage{from: alex, to: page.ExternalId, mid: "m_" + uuid.NewString(), text: "Forged"}
	requireError(t, postWebhook(t, api, "page", page.ExternalId, "wrong-secret", forged), http.StatusForbidden, apierror.PermissionDenied)
	if n := len(listMessages(t, api, staff, tenant, thread.Id)); n != 1 {
		t.Errorf("a forged message was recorded: %d messages", n)
	}

	// Staff reply; the worker sends it through Meta.
	rec = call(t, api, staff, http.MethodPost, threadPath(tenant, thread.Id)+"/messages", map[string]any{"text": "Yes, from 9 to 5."})
	requireStatus(t, rec, http.StatusAccepted)
	reply := decode[oapi.SocialMessage](t, rec)
	if reply.Direction != oapi.Out || reply.Status != oapi.SocialMessageStatusQueued || reply.SentBy == nil ||
		reply.SentBy.Id != staff.id || reply.SentBy.DisplayName != "Example staff" {
		t.Errorf("reply = %+v", reply)
	}
	waitFor(t, "the reply to be sent", func() bool {
		for _, m := range listMessages(t, api, staff, tenant, thread.Id) {
			if m.Id == reply.Id {
				return m.Status == oapi.SocialMessageStatusSent
			}
		}
		return false
	})
	sent := testMeta.sentTo(alex)
	if len(sent) != 1 || sent[0].text != "Yes, from 9 to 5." || sent[0].to.AccountID != page.ExternalId ||
		sent[0].to.Token == "" || sent[0].to.Platform != social.Facebook {
		t.Fatalf("sent = %+v", sent)
	}
	// Meta echoes the reply back: it is the same message.
	echo := metaMessage{from: page.ExternalId, to: alex, mid: sent[0].id, text: sent[0].text, echo: true}
	requireStatus(t, postWebhook(t, api, "page", page.ExternalId, metaSecret, echo), http.StatusOK)
	// A reply someone sent from Meta's own tools is added.
	suite := metaMessage{from: page.ExternalId, to: alex, mid: "m_" + uuid.NewString(), text: "Sent from Business Suite.", echo: true}
	requireStatus(t, postWebhook(t, api, "page", page.ExternalId, metaSecret, suite), http.StatusOK)
	messages = listMessages(t, api, staff, tenant, thread.Id)
	if len(messages) != 3 || messages[0].Text == nil || *messages[0].Text != suite.text || messages[0].SentBy != nil ||
		messages[0].Status != oapi.SocialMessageStatusSent || messages[1].Id != reply.Id {
		t.Errorf("after the echoes, messages = %+v", messages)
	}
	if th := getThread(t, api, staff, tenant, thread.Id); th.Unread {
		t.Error("replying should mark the conversation read")
	}
	if n := unreadCount(t, api, staff, tenant); n != 0 {
		t.Errorf("unread count after replying = %d, want 0", n)
	}
	if n := len(listThreads(t, api, staff, tenant, "?unread=false")); n != 1 {
		t.Errorf("read conversations after replying = %d, want 1", n)
	}
	// Meta refuses a reply: it is marked so.
	rec = call(t, api, staff, http.MethodPost, threadPath(tenant, thread.Id)+"/messages", map[string]any{"text": "rejected"})
	requireStatus(t, rec, http.StatusAccepted)
	rejected := decode[oapi.SocialMessage](t, rec)
	waitFor(t, "the refused reply", func() bool {
		for _, m := range listMessages(t, api, staff, tenant, thread.Id) {
			if m.Id == rejected.Id {
				return m.Status == oapi.SocialMessageStatusFailed && m.Failure != nil && *m.Failure == oapi.SocialMessageFailureRejected
			}
		}
		return false
	})
	for _, text := range []any{"", " ", string(bytes.Repeat([]byte("a"), 1001)), 12} {
		rec := call(t, api, staff, http.MethodPost, threadPath(tenant, thread.Id)+"/messages", map[string]any{"text": text})
		if rec.Code != http.StatusUnprocessableEntity && rec.Code != http.StatusBadRequest {
			t.Errorf("reply %v = %d", text, rec.Code)
		}
	}

	// Linking the conversation to one of the tenant's people.
	alexRecord := addPerson(t, api, staff, tenant, map[string]any{"first_name": "Alex", "last_name": "Example"})
	rec = call(t, api, staff, http.MethodPatch, threadPath(tenant, thread.Id), map[string]any{"person_id": alexRecord.Id, "status": "done"})
	requireStatus(t, rec, http.StatusOK)
	if th := decode[oapi.SocialThread](t, rec); th.Person == nil || th.Person.Id != alexRecord.Id || th.Person.FirstName != "Alex" ||
		th.Person.Deleted || th.Status != oapi.SocialThreadStatusDone {
		t.Errorf("linked = %+v", th)
	}
	requireError(t, call(t, api, staff, http.MethodPatch, threadPath(tenant, thread.Id), map[string]any{"person_id": uuid.New()}),
		http.StatusUnprocessableEntity, apierror.ValidationFailed)
	requireError(t, call(t, api, staff, http.MethodPatch, threadPath(tenant, thread.Id), map[string]any{"status": "archived"}),
		http.StatusUnprocessableEntity, apierror.ValidationFailed)
	if byPerson := listThreads(t, api, staff, tenant, "?person_id="+alexRecord.Id.String()); len(byPerson) != 1 {
		t.Errorf("conversations of the person = %d", len(byPerson))
	}
	if done := listThreads(t, api, staff, tenant, "?status=done"); len(done) != 1 {
		t.Errorf("done conversations = %d", len(done))
	}
	// A new message opens it again, unread; a photo has no text, so the
	// preview is still the last message with some (the refused reply).
	photo := metaMessage{from: alex, to: page.ExternalId, mid: "m_" + uuid.NewString(), images: 2}
	requireStatus(t, postWebhook(t, api, "page", page.ExternalId, metaSecret, photo), http.StatusOK)
	th := getThread(t, api, staff, tenant, thread.Id)
	if th.Status != oapi.SocialThreadStatusOpen || !th.Unread || th.Preview == nil || *th.Preview != "rejected" {
		t.Errorf("after a new message = %+v", th)
	}
	if m := listMessages(t, api, staff, tenant, thread.Id)[0]; m.Text != nil || !slices.Equal(m.Attachments, []string{"image", "image"}) {
		t.Errorf("the photo = %+v", m)
	}

	// Merging the person into another moves the link.
	dup := addPerson(t, api, staff, tenant, map[string]any{"first_name": "Alexandra", "last_name": "Example"})
	requireStatus(t, call(t, api, staff, http.MethodPost, personPath(tenant, dup.Id)+"/merge", map[string]any{"duplicate_id": alexRecord.Id}), http.StatusOK)
	if th := getThread(t, api, staff, tenant, thread.Id); th.Person == nil || th.Person.Id != dup.Id {
		t.Errorf("after merging, person = %+v", th.Person)
	}
	rec = call(t, api, staff, http.MethodPatch, threadPath(tenant, thread.Id), map[string]any{"clear": []string{"person_id"}, "unread": false})
	requireStatus(t, rec, http.StatusOK)
	if th := decode[oapi.SocialThread](t, rec); th.Person != nil || th.Unread {
		t.Errorf("unlinked = %+v", th)
	}

	// Someone whose last message is more than a day old cannot be
	// replied to.
	sam := participantID()
	old := metaMessage{from: sam, to: page.ExternalId, mid: "m_" + uuid.NewString(), text: "Hello", at: time.Now().Add(-25 * time.Hour)}
	requireStatus(t, postWebhook(t, api, "page", page.ExternalId, metaSecret, old), http.StatusOK)
	waitFor(t, "Sam's conversation", func() bool {
		for _, th := range listThreads(t, api, staff, tenant, "?limit=100") {
			if th.ParticipantName != nil && *th.ParticipantName == nameOf(sam) {
				return true
			}
		}
		return false
	})
	samThread := threadWith(t, api, staff, tenant, nameOf(sam))
	requireError(t, call(t, api, staff, http.MethodPost, threadPath(tenant, samThread.Id)+"/messages", map[string]any{"text": "Sorry for the wait."}),
		http.StatusConflict, apierror.ReplyWindowClosed)
	// The inbox is in order of the latest message.
	if inbox := listThreads(t, api, staff, tenant, ""); len(inbox) != 2 || inbox[0].Id != thread.Id || inbox[1].Id != samThread.Id {
		t.Errorf("inbox order = %v", inbox)
	}
	if page1 := listThreads(t, api, staff, tenant, "?limit=1"); len(page1) != 1 {
		t.Errorf("a page of one = %d", len(page1))
	}

	// On Instagram, someone takes a message back.
	robin := participantID()
	said := metaMessage{from: robin, to: insta.ExternalId, mid: "m_" + uuid.NewString(), text: "Oops, wrong account"}
	requireStatus(t, postWebhook(t, api, "instagram", insta.ExternalId, metaSecret, said), http.StatusOK)
	unsent := said
	unsent.deleted, unsent.text = true, ""
	requireStatus(t, postWebhook(t, api, "instagram", insta.ExternalId, metaSecret, unsent), http.StatusOK)
	igThreads := listThreads(t, api, staff, tenant, "?account_id="+insta.Id.String())
	if len(igThreads) != 1 || igThreads[0].Platform != oapi.Instagram {
		t.Fatalf("Instagram conversations = %+v", igThreads)
	}
	if m := listMessages(t, api, staff, tenant, igThreads[0].Id); len(m) != 1 || m[0].Text != nil {
		t.Errorf("the message taken back = %+v", m)
	}

	// Other tenants see none of it.
	requireError(t, call(t, api, outsider, http.MethodGet, threadPath(tenant, thread.Id), nil), http.StatusNotFound, apierror.NotFound)
	requireError(t, call(t, api, outsider, http.MethodGet, "/v1/tenants/"+tenant.String()+"/inbox-summary", nil),
		http.StatusNotFound, apierror.NotFound)
	// The office has unread conversations (Sam's, Robin's), so a zero for
	// the campaign means its count does not see them.
	if n := unreadCount(t, api, staff, tenant); n < 1 {
		t.Fatalf("the office's unread count = %d, want at least 1", n)
	}
	if n := unreadCount(t, api, outsider, campaign); n != 0 {
		t.Errorf("the campaign's unread count = %d, want 0", n)
	}
	requireError(t, call(t, api, outsider, http.MethodGet, threadPath(campaign, thread.Id), nil), http.StatusNotFound, apierror.NotFound)
	requireError(t, call(t, api, outsider, http.MethodGet, threadPath(campaign, thread.Id)+"/messages", nil), http.StatusNotFound, apierror.NotFound)
	requireError(t, call(t, api, outsider, http.MethodPost, threadPath(campaign, thread.Id)+"/messages", map[string]any{"text": "Hi"}),
		http.StatusNotFound, apierror.NotFound)
	requireError(t, call(t, api, outsider, http.MethodDelete, socialAccountsPath(campaign)+"/"+page.Id.String(), nil),
		http.StatusNotFound, apierror.NotFound)
	if n := len(listThreads(t, api, outsider, campaign, "")); n != 0 {
		t.Errorf("the other tenant sees %d conversations", n)
	}

	// Disconnecting: no more replies, and no more messages taken.
	requireError(t, call(t, api, staff, http.MethodDelete, socialAccountsPath(tenant)+"/"+page.Id.String(), nil), http.StatusForbidden, apierror.PermissionDenied)
	requireStatus(t, call(t, api, admin, http.MethodDelete, socialAccountsPath(tenant)+"/"+page.Id.String(), nil), http.StatusNoContent)
	requireStatus(t, call(t, api, admin, http.MethodDelete, socialAccountsPath(tenant)+"/"+page.Id.String(), nil), http.StatusNoContent)
	requireError(t, call(t, api, staff, http.MethodPost, threadPath(tenant, thread.Id)+"/messages", map[string]any{"text": "Still there?"}),
		http.StatusConflict, apierror.Conflict)
	late := metaMessage{from: alex, to: page.ExternalId, mid: "m_" + uuid.NewString(), text: "Hello again"}
	requireStatus(t, postWebhook(t, api, "page", page.ExternalId, metaSecret, late), http.StatusOK)
	if n := len(listMessages(t, api, staff, tenant, thread.Id)); n != 5 {
		t.Errorf("after disconnecting, %d messages, want 5", n)
	}
	// Now the other tenant may connect it, and starts with no conversations.
	if moved := connectSocial(t, api, outsider, campaign, code); len(moved.Connected) != 1 || len(moved.Taken) != 1 {
		t.Errorf("connecting after the first tenant let go = %+v", moved)
	}
	if n := len(listThreads(t, api, outsider, campaign, "")); n != 0 {
		t.Errorf("the other tenant inherited %d conversations", n)
	}

	// Deleting a conversation.
	requireError(t, call(t, api, staff, http.MethodDelete, threadPath(tenant, samThread.Id), nil), http.StatusForbidden, apierror.PermissionDenied)
	requireStatus(t, call(t, api, admin, http.MethodDelete, threadPath(tenant, samThread.Id), nil), http.StatusNoContent)
	requireError(t, call(t, api, staff, http.MethodGet, threadPath(tenant, samThread.Id), nil), http.StatusNotFound, apierror.NotFound)
	requireError(t, call(t, api, admin, http.MethodDelete, threadPath(tenant, samThread.Id), nil), http.StatusNotFound, apierror.NotFound)

	actions := auditActions(t, tenant, admin)
	for _, want := range []string{"social_account.connected", "social_account.disconnected", "social_thread.replied",
		"social_thread.linked", "social_thread.unlinked", "social_thread.deleted"} {
		if !slices.ContainsFunc(actions, func(a string) bool { return a == want || strings.HasPrefix(a, want+" ") }) {
			t.Errorf("audit log %v has no %s", actions, want)
		}
	}
}

func getThread(t *testing.T, api http.Handler, as person, tenantID, threadID uuid.UUID) oapi.SocialThread {
	t.Helper()
	rec := call(t, api, as, http.MethodGet, threadPath(tenantID, threadID), nil)
	requireStatus(t, rec, http.StatusOK)
	return decode[oapi.SocialThread](t, rec)
}

func TestMetaWebhookCheck(t *testing.T) {
	api := newAPI(t, auth.Options{})
	check := func(token string) *httptest.ResponseRecorder {
		q := url.Values{"hub.mode": {"subscribe"}, "hub.verify_token": {token}, "hub.challenge": {"1158201444"}}
		return call(t, api, person{}, http.MethodGet, "/v1/webhooks/meta?"+q.Encode(), nil)
	}
	rec := check(metaVerifyToken)
	requireStatus(t, rec, http.StatusOK)
	if rec.Body.String() != "1158201444" || rec.Header().Get("Content-Type") != "text/plain" {
		t.Errorf("the check answered %q (%s)", rec.Body.String(), rec.Header().Get("Content-Type"))
	}
	requireError(t, check("wrong-token"), http.StatusForbidden, apierror.PermissionDenied)
	requireStatus(t, call(t, api, person{}, http.MethodGet, "/v1/webhooks/meta", nil), http.StatusBadRequest)
	// A body that is not JSON is refused before anything is read.
	rec = call(t, api, person{}, http.MethodPost, "/v1/webhooks/meta", "not json")
	requireStatus(t, rec, http.StatusBadRequest)
	// A message for a Page no tenant has is taken, and dropped.
	nobody := metaMessage{from: participantID(), to: "100", mid: "m_" + uuid.NewString(), text: "Hello"}
	requireStatus(t, postWebhook(t, api, "page", "100", metaSecret, nobody), http.StatusOK)
}

// threadsPage reads one page of the inbox: the conversations' ids and the
// next cursor ("" on the last page).
func threadsPage(t *testing.T, api http.Handler, as person, tenantID uuid.UUID, query, cursor string) ([]uuid.UUID, string) {
	t.Helper()
	q := "?" + query
	if cursor != "" {
		q += "&cursor=" + cursor
	}
	rec := call(t, api, as, http.MethodGet, threadsPath(tenantID)+q, nil)
	requireStatus(t, rec, http.StatusOK)
	p := decode[oapi.SocialThreadPage](t, rec)
	ids := make([]uuid.UUID, len(p.Data))
	for i, th := range p.Data {
		ids[i] = th.Id
	}
	next := ""
	if p.Page.NextCursor != nil {
		next = *p.Page.NextCursor
	}
	return ids, next
}

// allThreads reads every page of the inbox, limit at a time.
func allThreads(t *testing.T, api http.Handler, as person, tenantID uuid.UUID, query string, limit int) []uuid.UUID {
	t.Helper()
	var all []uuid.UUID
	cursor := ""
	for range 20 {
		ids, next := threadsPage(t, api, as, tenantID, query+"&limit="+strconv.Itoa(limit), cursor)
		all = append(all, ids...)
		if next == "" {
			return all
		}
		cursor = next
	}
	t.Fatalf("%s: more than 20 pages", query)
	return nil
}

// idCursor is a cursor of the id-only kind, for id.
func idCursor(id uuid.UUID) string {
	return base64.RawURLEncoding.EncodeToString(id[:])
}

// TestInboxPaging pages through the inbox while new messages move
// conversations to the top, refuses cursors that are not the tenant's,
// and counts unread conversations only on connected accounts.
func TestInboxPaging(t *testing.T) {
	api := newAPI(t, auth.Options{})
	tm := newTeam(t, api)
	admin, staff := tm.people["admin"], tm.people["staff"]
	tenant := tm.tenant.Id
	accounts := connectSocial(t, api, admin, tenant, "code-"+uuid.NewString()).Connected
	page, insta := accounts[0], accounts[1]
	same := func(what string, got, want []uuid.UUID) {
		t.Helper()
		if fmt.Sprint(got) != fmt.Sprint(want) {
			t.Errorf("%s = %v, want %v", what, got, want)
		}
	}

	// write sends a message from someone and returns the conversation it
	// started (uuid.Nil if it went into one there was).
	write := func(object string, to oapi.SocialAccount, from string, at time.Time) uuid.UUID {
		t.Helper()
		before := listThreads(t, api, staff, tenant, "?limit=100")
		msg := metaMessage{from: from, to: to.ExternalId, mid: "m_" + uuid.NewString(), text: "Hello", at: at}
		requireStatus(t, postWebhook(t, api, object, to.ExternalId, metaSecret, msg), http.StatusOK)
		for _, th := range listThreads(t, api, staff, tenant, "?limit=100") {
			if !slices.ContainsFunc(before, func(b oapi.SocialThread) bool { return b.Id == th.Id }) {
				return th.Id
			}
		}
		return uuid.Nil
	}
	// Five people write to the Page, a minute apart, two of them at the
	// same moment.
	start := time.Now().Add(-time.Hour).Truncate(time.Second)
	people := make([]string, 5)
	threads := make([]uuid.UUID, 5)
	for i, minute := range []int{0, 1, 2, 2, 3} {
		people[i] = participantID()
		threads[i] = write("page", page, people[i], start.Add(time.Duration(minute)*time.Minute))
		if threads[i] == uuid.Nil {
			t.Fatalf("no conversation with person %d", i)
		}
	}
	// Latest first; the two at the same time by id, the later id first.
	for _, limit := range []int{1, 2, 3, 5, 10} {
		same("inbox, "+strconv.Itoa(limit)+" a page", allThreads(t, api, staff, tenant, "account_id="+page.Id.String(), limit),
			[]uuid.UUID{threads[4], threads[3], threads[2], threads[1], threads[0]})
	}

	// The last conversation on a page has a new message before the next
	// page is read: it moves to the top, and the next page still starts
	// where the first ended, repeating nothing and skipping nothing.
	got, cursor := threadsPage(t, api, staff, tenant, "limit=2", "")
	same("page 1", got, []uuid.UUID{threads[4], threads[3]})
	if again := write("page", page, people[3], time.Now()); again != uuid.Nil {
		t.Fatalf("a second conversation with person 3")
	}
	got, _ = threadsPage(t, api, staff, tenant, "limit=10", cursor)
	same("after a new message on the last one", got, []uuid.UUID{threads[2], threads[1], threads[0]})

	// Deleted, its cursor still works.
	got, cursor = threadsPage(t, api, staff, tenant, "limit=3", "")
	same("page 1", got, []uuid.UUID{threads[3], threads[4], threads[2]})
	requireStatus(t, call(t, api, admin, http.MethodDelete, threadPath(tenant, threads[2]), nil), http.StatusNoContent)
	got, _ = threadsPage(t, api, staff, tenant, "limit=10", cursor)
	same("after deleting the last one", got, []uuid.UUID{threads[1], threads[0]})

	// Cursors naming no conversation of this tenant are refused, the same
	// way whether the conversation is another tenant's or none at all; so
	// is an id-only cursor, as the inbox gave before it carried times.
	badCursor := func(as person, tenantID uuid.UUID, cursor string) oapi.Error {
		t.Helper()
		return requireError(t, call(t, api, as, http.MethodGet, threadsPath(tenantID)+"?cursor="+cursor, nil),
			http.StatusBadRequest, apierror.InvalidCursor)
	}
	unknown := badCursor(staff, tenant, forgeCursor(t, cursor, uuid.New()))
	badCursor(staff, tenant, idCursor(threads[0]))
	badCursor(staff, tenant, "not-a-cursor")
	outsider := newPlatformAdmin(t, api)
	campaign := createTenantOfKind(t, api, outsider, "Example Campaign", oapi.TenantKindCampaign).Id
	theirPage := connectSocial(t, api, outsider, campaign, "code-"+uuid.NewString()).Connected[0]
	for range 2 {
		msg := metaMessage{from: participantID(), to: theirPage.ExternalId, mid: "m_" + uuid.NewString(), text: "Hello"}
		requireStatus(t, postWebhook(t, api, "page", theirPage.ExternalId, metaSecret, msg), http.StatusOK)
	}
	theirs, theirCursor := threadsPage(t, api, outsider, campaign, "limit=1", "")
	if theirCursor == "" || len(theirs) != 1 {
		t.Fatalf("the campaign's inbox = %v, %q", theirs, theirCursor)
	}
	if asJSON(t, badCursor(staff, tenant, theirCursor)) != asJSON(t, unknown) {
		t.Errorf("another tenant's cursor is told apart from one naming no conversation")
	}
	badCursor(outsider, campaign, cursor)
	for _, id := range allThreads(t, api, staff, tenant, "status=open", 2) {
		if id == theirs[0] {
			t.Errorf("the office sees the campaign's conversation")
		}
	}

	// Messages: a cursor works within its own conversation only.
	rec := call(t, api, staff, http.MethodGet, threadPath(tenant, threads[3])+"/messages?limit=1", nil)
	requireStatus(t, rec, http.StatusOK)
	msgs := decode[oapi.SocialMessagePage](t, rec)
	if len(msgs.Data) != 1 || msgs.Page.NextCursor == nil {
		t.Fatalf("person 3's messages = %+v", msgs)
	}
	rec = call(t, api, staff, http.MethodGet, threadPath(tenant, threads[3])+"/messages?cursor="+*msgs.Page.NextCursor, nil)
	requireStatus(t, rec, http.StatusOK)
	if rest := decode[oapi.SocialMessagePage](t, rec).Data; len(rest) != 1 || rest[0].Id == msgs.Data[0].Id {
		t.Errorf("person 3's second page = %+v", rest)
	}
	requireError(t, call(t, api, staff, http.MethodGet, threadPath(tenant, threads[0])+"/messages?cursor="+*msgs.Page.NextCursor, nil),
		http.StatusBadRequest, apierror.InvalidCursor)
	requireError(t, call(t, api, staff, http.MethodGet, threadPath(tenant, threads[0])+"/messages?cursor="+idCursor(uuid.New()), nil),
		http.StatusBadRequest, apierror.InvalidCursor)

	// The count beside Inbox: open, unread conversations on connected
	// accounts. Disconnecting the Page takes its conversations out of the
	// count, not out of the inbox.
	write("instagram", insta, participantID(), time.Now())
	if n := unreadCount(t, api, staff, tenant); n != 5 {
		t.Errorf("unread = %d, want 5 (4 on the Page, 1 on Instagram)", n)
	}
	requireStatus(t, call(t, api, admin, http.MethodDelete, socialAccountsPath(tenant)+"/"+page.Id.String(), nil), http.StatusNoContent)
	if n := unreadCount(t, api, staff, tenant); n != 1 {
		t.Errorf("unread after disconnecting the Page = %d, want 1", n)
	}
	if n := len(allThreads(t, api, staff, tenant, "unread=true", 2)); n != 5 {
		t.Errorf("after disconnecting, %d unread conversations listed, want 5", n)
	}
	if n := unreadCount(t, api, outsider, campaign); n != 2 {
		t.Errorf("the campaign's unread = %d, want 2", n)
	}
}

// getAccount reads one account from the list.
func getAccount(t *testing.T, api http.Handler, as person, tenantID, accountID uuid.UUID) oapi.SocialAccount {
	t.Helper()
	rec := call(t, api, as, http.MethodGet, socialAccountsPath(tenantID), nil)
	requireStatus(t, rec, http.StatusOK)
	for _, a := range decode[oapi.SocialAccountPage](t, rec).Data {
		if a.Id == accountID {
			return a
		}
	}
	t.Fatalf("no account %s", accountID)
	return oapi.SocialAccount{}
}

func TestAccountsThatNeedConnectingAgain(t *testing.T) {
	api := newAPI(t, auth.Options{})
	startMailWorker(t)
	tm := newTeam(t, api)
	admin, staff := tm.people["admin"], tm.people["staff"]
	tenant := tm.tenant.Id
	code := "code-" + uuid.NewString()
	got := connectSocial(t, api, admin, tenant, code)
	page, insta := got.Connected[0], got.Connected[1]
	if page.Platform != oapi.Facebook || insta.Platform != oapi.Instagram {
		t.Fatalf("connected = %+v", got.Connected)
	}
	if page.NeedsReconnectSince != nil {
		t.Fatalf("a new account needs connecting again: %+v", page)
	}

	// A reply fails because Meta no longer accepts the Page's token.
	alex := participantID()
	requireStatus(t, postWebhook(t, api, "page", page.ExternalId, metaSecret,
		metaMessage{from: alex, to: page.ExternalId, mid: "m_" + uuid.NewString(), text: "Hello"}), http.StatusOK)
	waitFor(t, "the conversation", func() bool { return len(listThreads(t, api, staff, tenant, "")) == 1 })
	thread := listThreads(t, api, staff, tenant, "")[0]
	reply := func(text string) oapi.SocialMessage {
		t.Helper()
		rec := call(t, api, staff, http.MethodPost, threadPath(tenant, thread.Id)+"/messages", map[string]any{"text": text})
		requireStatus(t, rec, http.StatusAccepted)
		return decode[oapi.SocialMessage](t, rec)
	}
	waitForReply := func(id uuid.UUID, status oapi.SocialMessageStatus) {
		t.Helper()
		waitFor(t, "the reply", func() bool {
			for _, m := range listMessages(t, api, staff, tenant, thread.Id) {
				if m.Id == id {
					return m.Status == status
				}
			}
			return false
		})
	}
	refused := reply("token expired")
	waitForReply(refused.Id, oapi.SocialMessageStatusFailed)
	for _, m := range listMessages(t, api, staff, tenant, thread.Id) {
		if m.Id == refused.Id && (m.Failure == nil || *m.Failure != oapi.SocialMessageFailureRejected) {
			t.Errorf("the refused reply = %+v, want failed rejected", m)
		}
	}
	marked := getAccount(t, api, staff, tenant, page.Id)
	if marked.NeedsReconnectSince == nil || marked.Status != oapi.SocialAccountStatusConnected {
		t.Fatalf("after the refused token, the Page = %+v", marked)
	}
	// The Instagram account uses the Page's token, so it is marked too.
	if other := getAccount(t, api, staff, tenant, insta.Id); other.NeedsReconnectSince == nil ||
		!other.NeedsReconnectSince.Equal(*marked.NeedsReconnectSince) {
		t.Errorf("the Instagram account linked to the Page = %+v, want marked at %v", other, marked.NeedsReconnectSince)
	}

	// A post refused for the same reason keeps the first time.
	post := writePost(t, api, staff, tenant, map[string]any{"account_id": page.Id, "text": "token expired"})
	movePost(t, api, staff, tenant, post.Id, "submit", nil)
	movePost(t, api, admin, tenant, post.Id, "approve", nil)
	waitForPost(t, api, admin, tenant, post.Id, oapi.SocialPostStatusFailed)
	if again := getAccount(t, api, staff, tenant, page.Id); again.NeedsReconnectSince == nil || !again.NeedsReconnectSince.Equal(*marked.NeedsReconnectSince) {
		t.Errorf("after the refused post, since = %v, want %v", again.NeedsReconnectSince, marked.NeedsReconnectSince)
	}

	// It is audited once per account, as the system.
	marks := map[uuid.UUID]int{}
	for _, e := range eventsAbout(t, tenant, admin, "social_account") {
		if e.action == "social_account.needs_reconnect" {
			if e.actor != uuid.Nil {
				t.Errorf("needs_reconnect by %s, want the system", e.actor)
			}
			marks[e.entity]++
		}
	}
	if len(marks) != 2 || marks[page.Id] != 1 || marks[insta.Id] != 1 {
		t.Errorf("needs_reconnect events = %v, want one for the Page and one for its Instagram account", marks)
	}

	// Connecting again clears both.
	reconnected := connectSocial(t, api, admin, tenant, code)
	for _, a := range reconnected.Connected {
		if a.NeedsReconnectSince != nil {
			t.Errorf("connected again, %+v", a)
		}
	}
	for _, id := range []uuid.UUID{page.Id, insta.Id} {
		if a := getAccount(t, api, staff, tenant, id); a.NeedsReconnectSince != nil {
			t.Errorf("connected again, the listed account = %+v", a)
		}
	}

	// A reply that read the old token, and that Meta refuses after the
	// account was connected again, does not mark the new connection.
	stale := "token expired after connecting again " + uuid.NewString()
	reconnectedCode := make(chan int, 1)
	testMeta.whileRefusing(stale, func() {
		reconnectedCode <- call(t, api, admin, http.MethodPost, socialAccountsPath(tenant)+"/connect",
			map[string]any{"code": code, "redirect_uri": "https://app.example.test/en/settings/social"}).Code
	})
	late := reply(stale)
	waitForReply(late.Id, oapi.SocialMessageStatusFailed)
	if c := <-reconnectedCode; c != http.StatusOK {
		t.Fatalf("connecting again during the reply: %d", c)
	}
	for _, id := range []uuid.UUID{page.Id, insta.Id} {
		if a := getAccount(t, api, staff, tenant, id); a.NeedsReconnectSince != nil {
			t.Errorf("refused with the token from before connecting again, the account = %+v", a)
		}
	}

	// A reply that goes through clears a mark, on the Page and on the
	// Instagram account sharing its token.
	refused = reply("token expired")
	waitForReply(refused.Id, oapi.SocialMessageStatusFailed)
	if a := getAccount(t, api, staff, tenant, page.Id); a.NeedsReconnectSince == nil {
		t.Fatalf("after the refused token, the Page = %+v", a)
	}
	sent := reply("It works again")
	waitForReply(sent.Id, oapi.SocialMessageStatusSent)
	for _, id := range []uuid.UUID{page.Id, insta.Id} {
		if a := getAccount(t, api, staff, tenant, id); a.NeedsReconnectSince != nil {
			t.Errorf("after a reply went through, the account = %+v", a)
		}
	}

	// So does a post that is published.
	refused = reply("token expired")
	waitForReply(refused.Id, oapi.SocialMessageStatusFailed)
	if a := getAccount(t, api, staff, tenant, page.Id); a.NeedsReconnectSince == nil {
		t.Fatalf("after the refused token, the Page = %+v", a)
	}
	ok := writePost(t, api, staff, tenant, map[string]any{"account_id": page.Id, "text": "Office hours on Friday " + uuid.NewString()})
	movePost(t, api, admin, tenant, ok.Id, "approve", nil)
	waitForPost(t, api, admin, tenant, ok.Id, oapi.SocialPostStatusPublished)
	if a := getAccount(t, api, staff, tenant, page.Id); a.NeedsReconnectSince != nil {
		t.Errorf("after a post was published, the Page = %+v", a)
	}
}

// A name lookup that Meta refuses because the token no longer works marks
// the account too.
func TestNameLookupMarksAccount(t *testing.T) {
	api := newAPI(t, auth.Options{})
	startWorker(t)
	tm := newTeam(t, api)
	admin, staff := tm.people["admin"], tm.people["staff"]
	tenant := tm.tenant.Id
	got := connectSocial(t, api, admin, tenant, "code-"+uuid.NewString())
	page, insta := got.Connected[0], got.Connected[1]
	if insta.Platform != oapi.Instagram {
		t.Fatalf("connected = %+v", got.Connected)
	}

	// Someone writes to the Instagram account; Meta refuses to give their
	// name because the Page's token, which it uses, no longer works.
	sam := participantID()
	testMeta.refuseNameOf(sam)
	requireStatus(t, postWebhook(t, api, "instagram", insta.ExternalId, metaSecret,
		metaMessage{from: sam, to: insta.ExternalId, mid: "m_" + uuid.NewString(), text: "Hello"}), http.StatusOK)
	waitFor(t, "the account to be marked", func() bool {
		return getAccount(t, api, staff, tenant, insta.Id).NeedsReconnectSince != nil
	})
	if a := getAccount(t, api, staff, tenant, page.Id); a.NeedsReconnectSince == nil {
		t.Errorf("the Page whose token the Instagram account uses = %+v, want marked", a)
	}
	if th := listThreads(t, api, staff, tenant, ""); len(th) != 1 || th[0].ParticipantName != nil {
		t.Errorf("conversations = %+v, want one with no name", th)
	}
}
