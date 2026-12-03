package e2e

import (
	"context"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/oapi"
)

// Webhook bodies shaped as Meta sends them (Messenger Platform and
// Instagram messaging webhooks, decision 0029): several kinds of event in
// one body, text with its non-ASCII characters escaped as Meta escapes
// them (the signature is of those bytes), events Writ does not keep, and
// conversations another app is answering (standby). Everyone is
// fictional.
const pageWebhookFixture = `{"object":"page","entry":[{"id":"{PAGE}","time":{NOW},"messaging":[
{"sender":{"id":"{PSID}"},"recipient":{"id":"{PAGE}"},"timestamp":{T1},"message":{"mid":"m_{RUN}_fb1","text":"Bonjour, j’ai une question sur mon passeport à renouveler."}},
{"sender":{"id":"{PSID}"},"recipient":{"id":"{PAGE}"},"timestamp":{T2},"message":{"mid":"m_{RUN}_fb2","attachments":[{"type":"image","payload":{"url":"https://scontent.example.test/v/photo.jpg?stp=dst"}}]}},
{"sender":{"id":"{PSID}"},"recipient":{"id":"{PAGE}"},"timestamp":{T2},"message":{"mid":"m_{RUN}_fb3","text":"Oui","quick_reply":{"payload":"YES"}}},
{"sender":{"id":"{PSID}"},"recipient":{"id":"{PAGE}"},"timestamp":{T3},"delivery":{"mids":["m_{RUN}_fb1"],"watermark":{T3}}},
{"sender":{"id":"{PSID}"},"recipient":{"id":"{PAGE}"},"timestamp":{T3},"read":{"watermark":{T3}}},
{"sender":{"id":"{PSID}"},"recipient":{"id":"{PAGE}"},"timestamp":{T3},"reaction":{"mid":"m_{RUN}_fb1","action":"react","reaction":"love","emoji":"❤"}},
{"sender":{"id":"{PAGE}"},"recipient":{"id":"{PSID}"},"timestamp":{T3},"message":{"is_echo":true,"app_id":263902037430900,"metadata":"inbox","mid":"m_{RUN}_fb4","text":"Merci, nous regardons."}}
]},{"id":"{PAGE}","time":{NOW},"standby":[
{"sender":{"id":"{PSID2}"},"recipient":{"id":"{PAGE}"},"timestamp":{T1},"message":{"mid":"m_{RUN}_fb5","text":"Is the office open Saturday?"}}
]},{"id":"100000000000009","time":{NOW},"messaging":[
{"sender":{"id":"{PSID}"},"recipient":{"id":"100000000000009"},"timestamp":{T1},"message":{"mid":"m_{RUN}_other","text":"For a Page no one connected"}}
]}]}`

const instagramWebhookFixture = `{"object":"instagram","entry":[{"time":{NOW},"id":"{IG}","messaging":[
{"sender":{"id":"{IGSID}"},"recipient":{"id":"{IG}"},"timestamp":{T1},"message":{"mid":"aWdfZAG1faXRlbToxOklHTWVzc2FnZAUlEOjE3ODQxNDAwMDAwMDAwMDAxOjM0MDI4MjM2Njg0MTcxMDMwMTI0NDI1OTQ{RUN}1","text":"Can I get help with a passport? 🙏"}},
{"sender":{"id":"{IGSID}"},"recipient":{"id":"{IG}"},"timestamp":{T2},"message":{"mid":"aWdf{RUN}2","attachments":[{"type":"story_mention","payload":{"url":"https://lookaside.example.test/story"}}]}},
{"sender":{"id":"{IGSID}"},"recipient":{"id":"{IG}"},"timestamp":{T2},"message":{"mid":"aWdf{RUN}3","is_unsupported":true}},
{"sender":{"id":"{IG}"},"recipient":{"id":"{IGSID}"},"timestamp":{T3},"message":{"mid":"aWdf{RUN}4","text":"Yes, come by Tuesday.","is_echo":true}},
{"sender":{"id":"{IGSID}"},"recipient":{"id":"{IG}"},"timestamp":{T3},"read":{"mid":"aWdf{RUN}4"}},
{"sender":{"id":"{IGSID}"},"recipient":{"id":"{IG}"},"timestamp":{T3},"reaction":{"mid":"aWdf{RUN}4","action":"react","reaction":"like","emoji":"❤"}}
]}]}`

func TestMetaWebhookPayloads(t *testing.T) {
	api := newAPI(t, auth.Options{})
	tm := newTeam(t, api)
	admin, staff := tm.people["admin"], tm.people["staff"]
	tenant := tm.tenant.Id
	got := connectSocial(t, api, admin, tenant, "code-"+uuid.NewString())
	var page, ig oapi.SocialAccount
	for _, a := range got.Connected {
		switch a.Platform {
		case oapi.Facebook:
			page = a
		case oapi.Instagram:
			ig = a
		}
	}
	now := time.Now()
	ms := func(d time.Duration) string { return strconv.FormatInt(now.Add(d).UnixMilli(), 10) }
	// Three different people: ids made one apart from one another.
	base, _ := strconv.ParseInt(participantID(), 10, 64)
	person := func(n int64) string { return strconv.FormatInt(base+n, 10) }
	r := strings.NewReplacer("{PAGE}", page.ExternalId, "{IG}", ig.ExternalId, "{PSID}", person(0),
		"{PSID2}", person(1), "{IGSID}", person(2), "{RUN}", strings.ReplaceAll(uuid.NewString(), "-", ""),
		"{NOW}", ms(0), "{T1}", ms(-3*time.Minute), "{T2}", ms(-2*time.Minute), "{T3}", ms(-time.Minute))
	pageBody := []byte(r.Replace(pageWebhookFixture))
	igBody := []byte(r.Replace(instagramWebhookFixture))

	for _, body := range [][]byte{pageBody, igBody} {
		requireStatus(t, postRawWebhook(t, api, body, metaSecret), http.StatusOK)
		// Meta sends again when unsure: nothing changes.
		requireStatus(t, postRawWebhook(t, api, body, metaSecret), http.StatusOK)
		// Signed with another secret: refused.
		requireStatus(t, postRawWebhook(t, api, body, "another-secret"), http.StatusForbidden)
	}

	// The Page: one conversation from messaging, one from standby.
	threads := listThreads(t, api, staff, tenant, "?limit=100&account_id="+page.Id.String())
	if len(threads) != 2 {
		t.Fatalf("Page conversations = %d, want 2", len(threads))
	}
	var counts []int
	var texts []string
	for _, th := range threads {
		msgs := listMessages(t, api, staff, tenant, th.Id)
		counts = append(counts, len(msgs))
		for _, m := range msgs {
			text := ""
			if m.Text != nil {
				text = *m.Text
			}
			texts = append(texts, string(m.Direction)+":"+text+":"+strings.Join(m.Attachments, ","))
		}
	}
	slices.Sort(counts)
	if !slices.Equal(counts, []int{1, 4}) {
		t.Errorf("messages per Page conversation = %v, want [1 4]", counts)
	}
	for _, want := range []string{
		"in:Bonjour, j’ai une question sur mon passeport à renouveler.:", "in::image", "in:Oui:",
		"out:Merci, nous regardons.:", "in:Is the office open Saturday?:",
	} {
		if !slices.Contains(texts, want) {
			t.Errorf("Page messages %q have no %q", texts, want)
		}
	}

	// The Instagram account: one conversation.
	threads = listThreads(t, api, staff, tenant, "?limit=100&account_id="+ig.Id.String())
	if len(threads) != 1 {
		t.Fatalf("Instagram conversations = %d, want 1", len(threads))
	}
	texts = nil
	for _, m := range listMessages(t, api, staff, tenant, threads[0].Id) {
		text := ""
		if m.Text != nil {
			text = *m.Text
		}
		texts = append(texts, string(m.Direction)+":"+text+":"+strings.Join(m.Attachments, ","))
	}
	slices.Sort(texts)
	want := []string{"in:Can I get help with a passport? 🙏:", "in::story_mention", "in::unsupported", "out:Yes, come by Tuesday.:"}
	slices.Sort(want)
	if !slices.Equal(texts, want) {
		t.Errorf("Instagram messages = %q, want %q", texts, want)
	}
}

// Disconnecting unsubscribes the Page from Meta's webhook, but only once
// neither it nor the Instagram account that comes through it is connected.
func TestMetaUnsubscribeOnDisconnect(t *testing.T) {
	api := newAPI(t, auth.Options{})
	startWorker(t)
	tm := newTeam(t, api)
	admin := tm.people["admin"]
	tenant := tm.tenant.Id
	got := connectSocial(t, api, admin, tenant, "code-"+uuid.NewString())
	var page, ig oapi.SocialAccount
	for _, a := range got.Connected {
		switch a.Platform {
		case oapi.Facebook:
			page = a
		case oapi.Instagram:
			ig = a
		}
	}

	requireStatus(t, call(t, api, admin, http.MethodDelete, socialAccountsPath(tenant)+"/"+page.Id.String(), nil), http.StatusNoContent)
	waitForJob(t, "social.unsubscribe", page.Id)
	if n := testMeta.unsubscribedFrom(page.ExternalId); n != 0 {
		t.Errorf("the Page was unsubscribed %d times while its Instagram account is connected", n)
	}

	requireStatus(t, call(t, api, admin, http.MethodDelete, socialAccountsPath(tenant)+"/"+ig.Id.String(), nil), http.StatusNoContent)
	waitForJob(t, "social.unsubscribe", ig.Id)
	if n := testMeta.unsubscribedFrom(page.ExternalId); n != 1 {
		t.Errorf("the Page was unsubscribed %d times once nothing used it, want 1", n)
	}
}

// waitForJob waits until River has finished the job of kind for an account.
func waitForJob(t *testing.T, kind string, accountID uuid.UUID) {
	t.Helper()
	waitFor(t, kind+" to finish", func() bool {
		var state string
		err := db.Superuser.QueryRow(context.Background(), `
			SELECT state FROM river.river_job WHERE kind = $1 AND args->>'account_id' = $2
			ORDER BY id DESC LIMIT 1`, kind, accountID.String()).Scan(&state)
		return err == nil && state == "completed"
	})
}

// The workers treat Meta's answers as they treat the stand-in's: a reply
// after the 24 hours is window_closed, and when Meta asks Writ to slow
// down, the reply or post is put back and goes out on a later try.
func TestMetaAnswersInWorkers(t *testing.T) {
	api := newAPI(t, auth.Options{})
	startWorker(t)
	tm := newTeam(t, api)
	admin, staff := tm.people["admin"], tm.people["staff"]
	tenant := tm.tenant.Id
	got := connectSocial(t, api, admin, tenant, "code-"+uuid.NewString())
	page := got.Connected[0]
	if page.Platform != oapi.Facebook {
		t.Fatalf("connected = %+v", got)
	}
	hello := metaMessage{from: participantID(), to: page.ExternalId, mid: "m_" + uuid.NewString(), text: "Hello"}
	requireStatus(t, postWebhook(t, api, "page", page.ExternalId, metaSecret, hello), http.StatusOK)
	threads := listThreads(t, api, staff, tenant, "?account_id="+page.Id.String())
	if len(threads) != 1 {
		t.Fatalf("conversations = %d", len(threads))
	}
	thread := threads[0]

	reply := func(text string) oapi.SocialMessage {
		rec := call(t, api, staff, http.MethodPost, threadPath(tenant, thread.Id)+"/messages", map[string]any{"text": text})
		requireStatus(t, rec, http.StatusAccepted)
		return decode[oapi.SocialMessage](t, rec)
	}
	waitForReply := func(id uuid.UUID, ok func(m oapi.SocialMessage) bool) {
		waitFor(t, "a reply", func() bool {
			for _, m := range listMessages(t, api, staff, tenant, thread.Id) {
				if m.Id == id {
					return ok(m)
				}
			}
			return false
		})
	}
	late := reply("outside the window")
	waitForReply(late.Id, func(m oapi.SocialMessage) bool {
		return m.Status == oapi.SocialMessageStatusFailed && m.Failure != nil && *m.Failure == oapi.SocialMessageFailureWindowClosed
	})
	slow := reply("throttled once " + uuid.NewString())
	waitForReply(slow.Id, func(m oapi.SocialMessage) bool { return m.Status == oapi.SocialMessageStatusSent })
	if n := len(testMeta.sentTo(hello.from)); n != 1 {
		t.Errorf("sent %d replies, want the throttled one once", n)
	}
	// Being asked to slow down says nothing about the token.
	if a := getAccount(t, api, staff, tenant, page.Id); a.NeedsReconnectSince != nil {
		t.Errorf("after a throttled reply, the Page = %+v", a)
	}

	post := writePost(t, api, staff, tenant, map[string]any{"account_id": page.Id, "text": "throttled once " + uuid.NewString()})
	movePost(t, api, admin, tenant, post.Id, "approve", nil)
	waitForPost(t, api, staff, tenant, post.Id, oapi.SocialPostStatusPublished)
	if n := len(testMeta.publishedOn(page.ExternalId)); n != 1 {
		t.Errorf("published %d posts, want 1", n)
	}
	if a := getAccount(t, api, staff, tenant, page.Id); a.NeedsReconnectSince != nil {
		t.Errorf("after a throttled post, the Page = %+v", a)
	}
	// Nor was it marked in between (a reply or post that went through
	// would have cleared the mark, but not its audit event).
	for _, e := range eventsAbout(t, tenant, admin, "social_account") {
		if e.action == "social_account.needs_reconnect" {
			t.Errorf("a throttled reply or post marked an account: %+v", e)
		}
	}
}
