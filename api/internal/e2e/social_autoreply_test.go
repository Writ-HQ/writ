package e2e

import (
	"net/http"
	"testing"

	"github.com/google/uuid"

	"github.com/Writ-HQ/writ/api/internal/apierror"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/oapi"
)

func autoRepliesPath(tenantID, accountID uuid.UUID) string {
	return socialAccountsPath(tenantID) + "/" + accountID.String() + "/auto-replies"
}

// TestAutoReplies: owners and admins set a Page's auto-replies; someone
// who writes gets the away message outside the hours, or the instant
// reply when they first write, at most once a day, sent by the reply job
// and leaving the conversation unread (decision 0041).
func TestAutoReplies(t *testing.T) {
	api := newAPI(t, auth.Options{})
	startMailWorker(t)
	tm := newTeam(t, api)
	admin, staff, volunteer := tm.people["admin"], tm.people["staff"], tm.people["volunteer"]
	tenant := tm.tenant.Id
	page := connectSocial(t, api, admin, tenant, "code-"+uuid.NewString()).Connected[0]
	path := autoRepliesPath(tenant, page.Id)

	// Before anyone saves them: off, weekdays nine to five.
	rec := call(t, api, staff, http.MethodGet, path, nil)
	requireStatus(t, rec, http.StatusOK)
	if got := decode[oapi.AutoReplies](t, rec); got.InstantOn || got.AwayOn || got.UpdatedBy != nil ||
		len(got.Hours.Days) != 5 || got.Hours.Opens != "09:00" || got.Hours.Closes != "17:00" {
		t.Errorf("defaults = %+v", got)
	}

	// Never open: the away message answers every time.
	away := map[string]any{
		"instant_on": false, "instant": map[string]any{"en": "", "fr": ""},
		"away_on": true, "away": map[string]any{"en": "The office is closed.", "fr": "Le bureau est fermé."},
		"hours": map[string]any{"days": []int{}, "opens": "09:00", "closes": "17:00"},
	}
	requireError(t, call(t, api, volunteer, http.MethodGet, path, nil), http.StatusForbidden, apierror.PermissionDenied)
	requireError(t, call(t, api, staff, http.MethodPut, path, away), http.StatusForbidden, apierror.PermissionDenied)
	requireError(t, call(t, api, admin, http.MethodPut, autoRepliesPath(tenant, uuid.New()), away), http.StatusNotFound, apierror.NotFound)
	for name, change := range map[string]func(map[string]any){
		"away without text": func(b map[string]any) { b["away"] = map[string]any{"en": " ", "fr": ""} },
		"hours backwards": func(b map[string]any) {
			b["hours"] = map[string]any{"days": []int{1}, "opens": "17:00", "closes": "09:00"}
		},
		"not a time": func(b map[string]any) {
			b["hours"] = map[string]any{"days": []int{1}, "opens": "9am", "closes": "17:00"}
		},
		"day 8": func(b map[string]any) {
			b["hours"] = map[string]any{"days": []int{8}, "opens": "09:00", "closes": "17:00"}
		},
	} {
		bad := map[string]any{}
		for k, v := range away {
			bad[k] = v
		}
		change(bad)
		rec := call(t, api, admin, http.MethodPut, path, bad)
		if rec.Code != http.StatusUnprocessableEntity && rec.Code != http.StatusBadRequest {
			t.Errorf("%s: status %d, want 422 or 400", name, rec.Code)
		}
	}
	rec = call(t, api, admin, http.MethodPut, path, away)
	requireStatus(t, rec, http.StatusOK)
	if got := decode[oapi.AutoReplies](t, rec); !got.AwayOn || got.UpdatedBy == nil || got.UpdatedBy.Id != admin.id ||
		got.Away.Fr != "Le bureau est fermé." || len(got.Hours.Days) != 0 {
		t.Errorf("saved = %+v", got)
	}

	// Someone writes: the away message goes out, through the reply job.
	sam := participantID()
	requireStatus(t, postWebhook(t, api, "page", page.ExternalId, metaSecret,
		metaMessage{from: sam, to: page.ExternalId, mid: "m_" + uuid.NewString(), text: "Are you open tomorrow?"}), http.StatusOK)
	waitFor(t, "the away message to be sent", func() bool { return len(testMeta.sentTo(sam)) == 1 })
	waitFor(t, "the participant's name", func() bool {
		for _, th := range listThreads(t, api, staff, tenant, "?limit=100") {
			if th.ParticipantName != nil && *th.ParticipantName == nameOf(sam) {
				return true
			}
		}
		return false
	})
	if sent := testMeta.sentTo(sam); sent[0].text != "The office is closed.\n\nLe bureau est fermé." {
		t.Errorf("sent = %q", sent[0].text)
	}
	thread := threadWith(t, api, staff, tenant, nameOf(sam))
	if !thread.Unread {
		t.Error("the auto-reply marked the conversation read; someone still has to answer")
	}
	messages := listMessages(t, api, staff, tenant, thread.Id)
	if len(messages) != 2 || messages[0].AutoReply == nil || *messages[0].AutoReply != oapi.Away || messages[0].SentBy != nil ||
		messages[1].AutoReply != nil {
		t.Errorf("messages = %+v", messages)
	}

	// Writing again the same day gets nothing more.
	requireStatus(t, postWebhook(t, api, "page", page.ExternalId, metaSecret,
		metaMessage{from: sam, to: page.ExternalId, mid: "m_" + uuid.NewString(), text: "Hello?"}), http.StatusOK)
	if n := len(listMessages(t, api, staff, tenant, thread.Id)); n != 3 {
		t.Errorf("after a second message, %d messages, want 3 (no second auto-reply)", n)
	}

	// Always open, with an instant reply: someone new gets it once.
	instant := map[string]any{
		"instant_on": true, "instant": map[string]any{"en": "Thanks for writing.", "fr": ""},
		"away_on": true, "away": map[string]any{"en": "The office is closed.", "fr": ""},
		"hours": map[string]any{"days": []int{1, 2, 3, 4, 5, 6, 7}, "opens": "00:00", "closes": "23:59"},
	}
	requireStatus(t, call(t, api, admin, http.MethodPut, path, instant), http.StatusOK)
	kim := participantID()
	for range 2 {
		requireStatus(t, postWebhook(t, api, "page", page.ExternalId, metaSecret,
			metaMessage{from: kim, to: page.ExternalId, mid: "m_" + uuid.NewString(), text: "Hi"}), http.StatusOK)
	}
	waitFor(t, "the instant reply to be sent", func() bool { return len(testMeta.sentTo(kim)) == 1 })
	if sent := testMeta.sentTo(kim); sent[0].text != "Thanks for writing." {
		t.Errorf("sent = %q", sent[0].text)
	}

	// Another workspace sees none of it.
	outsider := newPlatformAdmin(t, api)
	other := createTenantOfKind(t, api, outsider, "Example Advocacy", oapi.TenantKindAdvocacy).Id
	requireError(t, call(t, api, outsider, http.MethodGet, autoRepliesPath(other, page.Id), nil), http.StatusNotFound, apierror.NotFound)
}
