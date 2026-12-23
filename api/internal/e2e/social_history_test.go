package e2e

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"

	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/oapi"
	"github.com/Writ-HQ/writ/api/internal/social"
)

// Importing a Page's earlier Messenger conversations (decision 0039),
// with the stand-in's made-up history (fictional people).

// historyPlan is what recordingMeta does when a Page's history is asked
// for. Pages without one have no history, so the other tests' inboxes are
// as they were.
type historyPlan struct {
	// gate, if not nil, holds the listing until it is closed.
	gate chan struct{}
	// failList is returned instead of the listing, once.
	failList error
	// throttleConversation is a conversation whose messages Meta refuses
	// to give, once, asking Writ to slow down.
	throttleConversation string
	// messageCalls counts the calls for each conversation's messages.
	messageCalls map[string]int
}

var (
	historyMu    sync.Mutex
	historyPlans = map[string]*historyPlan{}
)

// planHistory gives a Page (by the code that connects it) the stand-in's
// history, and returns the plan and the Page's id.
func planHistory(t *testing.T, code string, plan *historyPlan) string {
	t.Helper()
	grants, err := social.StandIn{}.Connect(t.Context(), code, "", false)
	if err != nil {
		t.Fatal(err)
	}
	pageID := grants[0].ExternalID
	plan.messageCalls = map[string]int{}
	historyMu.Lock()
	historyPlans[pageID] = plan
	historyMu.Unlock()
	t.Cleanup(func() {
		historyMu.Lock()
		delete(historyPlans, pageID)
		historyMu.Unlock()
	})
	return pageID
}

func historyPlanFor(pageID string) *historyPlan {
	historyMu.Lock()
	defer historyMu.Unlock()
	return historyPlans[pageID]
}

func (m *recordingMeta) Conversations(ctx context.Context, page social.PageAccess, limit int) ([]social.Conversation, error) {
	plan := historyPlanFor(page.PageID)
	if plan == nil {
		return nil, nil
	}
	if plan.gate != nil {
		select {
		case <-plan.gate:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	historyMu.Lock()
	failure := plan.failList
	plan.failList = nil
	historyMu.Unlock()
	if failure != nil {
		return nil, failure
	}
	return m.StandIn.Conversations(ctx, page, limit)
}

func (m *recordingMeta) ConversationMessages(ctx context.Context, page social.PageAccess, conversationID string, limit int) ([]social.HistoryMessage, error) {
	plan := historyPlanFor(page.PageID)
	if plan == nil {
		return nil, social.ErrRejected
	}
	historyMu.Lock()
	plan.messageCalls[conversationID]++
	throttle := plan.throttleConversation == conversationID
	if throttle {
		plan.throttleConversation = ""
	}
	historyMu.Unlock()
	if throttle {
		return nil, social.ErrThrottled
	}
	return m.StandIn.ConversationMessages(ctx, page, conversationID, limit)
}

func messageCallsFor(plan *historyPlan, conversationID string) int {
	historyMu.Lock()
	defer historyMu.Unlock()
	return plan.messageCalls[conversationID]
}

// standInHistory is the stand-in's history for a Page: its conversations,
// the latest first, and their messages, newest first.
func standInHistory(t *testing.T, pageID string) ([]social.Conversation, [][]social.HistoryMessage) {
	t.Helper()
	page := social.PageAccess{PageID: pageID, Token: "x"}
	convs, err := social.StandIn{}.Conversations(t.Context(), page, 100)
	if err != nil {
		t.Fatal(err)
	}
	msgs := make([][]social.HistoryMessage, len(convs))
	for i, c := range convs {
		if msgs[i], err = (social.StandIn{}).ConversationMessages(t.Context(), page, c.ID, 20); err != nil {
			t.Fatal(err)
		}
	}
	return convs, msgs
}

// waitForHistory reads the account until its import has left pending.
func waitForHistory(t *testing.T, api http.Handler, as person, tenantID, accountID uuid.UUID) oapi.SocialAccount {
	t.Helper()
	var a oapi.SocialAccount
	waitFor(t, "the import", func() bool {
		a = getAccount(t, api, as, tenantID, accountID)
		return a.HistoryImport != nil && *a.HistoryImport != oapi.SocialHistoryImportPending
	})
	return a
}

// threadOf finds the conversation with the stand-in's person, by the
// name Meta listed them with or the one recordingMeta's name lookup gives
// (a conversation the webhook started is named by the lookup, which may
// come first).
func threadOf(t *testing.T, api http.Handler, as person, tenantID uuid.UUID, name, participant string) oapi.SocialThread {
	t.Helper()
	for _, th := range listThreads(t, api, as, tenantID, "?limit=100") {
		if th.ParticipantName != nil && (*th.ParticipantName == name || *th.ParticipantName == nameOf(participant)) {
			return th
		}
	}
	t.Fatalf("no conversation with %s", name)
	return oapi.SocialThread{}
}

func externalIDs(t *testing.T, tenantID uuid.UUID, threadID uuid.UUID) []string {
	t.Helper()
	var ids []string
	err := database.WithSystem(t.Context(), db.App, tenantID, func(tx pgx.Tx) error {
		rows, err := tx.Query(t.Context(), "SELECT external_id FROM social_messages WHERE thread_id = $1 ORDER BY occurred_at", threadID)
		if err != nil {
			return err
		}
		ids, err = pgx.CollectRows(rows, pgx.RowTo[string])
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return ids
}

func TestFacebookHistoryImport(t *testing.T) {
	api := newAPI(t, auth.Options{})
	startMailWorker(t)
	tm := newTeam(t, api)
	admin, staff := tm.people["admin"], tm.people["staff"]
	tenant := tm.tenant.Id

	code := "code-" + uuid.NewString()
	gate := make(chan struct{})
	plan := &historyPlan{gate: gate}
	pageID := planHistory(t, code, plan)
	convs, msgs := standInHistory(t, pageID)
	riley, morgan, casey := convs[0].Participants[0].ID, convs[1].Participants[0].ID, convs[2].Participants[0].ID

	got := connectSocial(t, api, admin, tenant, code)
	page, insta := got.Connected[0], got.Connected[1]
	if page.HistoryImport == nil || *page.HistoryImport != oapi.SocialHistoryImportPending || insta.HistoryImport != nil {
		t.Fatalf("after connecting: page %v, instagram %v", page.HistoryImport, insta.HistoryImport)
	}

	// While the import waits for Meta, the webhook brings Riley's last
	// message, which the import will find too.
	rileyLast := msgs[0][0]
	requireStatus(t, postWebhook(t, api, "page", pageID, metaSecret,
		metaMessage{from: riley, to: pageID, mid: rileyLast.ID, text: rileyLast.Text, at: rileyLast.CreatedAt}), http.StatusOK)
	close(gate)

	done := waitForHistory(t, api, staff, tenant, page.Id)
	if *done.HistoryImport != oapi.SocialHistoryImportDone || done.HistoryImportedAt == nil ||
		done.HistoryConversations != 3 || done.HistoryMessages != 6 {
		t.Fatalf("after the import: %+v", done)
	}

	// Three conversations, each message once.
	if threads := listThreads(t, api, staff, tenant, "?kind=messages"); len(threads) != 3 {
		t.Fatalf("%d conversations", len(threads))
	}
	rileyThread := threadOf(t, api, staff, tenant, "Riley Example", riley)
	if got := externalIDs(t, tenant, rileyThread.Id); len(got) != 3 {
		t.Errorf("Riley's messages = %v", got)
	}
	// The webhook started Riley's conversation: as the team has it, open
	// and unread, and the import added the earlier messages to it.
	if rileyThread.Status != oapi.SocialThreadStatusOpen || !rileyThread.Unread || rileyThread.ReplyUntil == nil {
		t.Errorf("Riley's conversation = %+v", rileyThread)
	}
	rileyMessages := listMessages(t, api, staff, tenant, rileyThread.Id)
	if len(rileyMessages) != 3 || rileyMessages[1].Direction != oapi.Out ||
		rileyMessages[1].Status != oapi.SocialMessageStatusSent || rileyMessages[0].Direction != oapi.In {
		t.Errorf("Riley's messages = %+v", rileyMessages)
	}
	// Older conversations are history: done and read, with Meta's times.
	morganThread := threadOf(t, api, staff, tenant, "Morgan Sample", morgan)
	if morganThread.Status != oapi.SocialThreadStatusDone || morganThread.Unread ||
		morganThread.LastMessageAt.Sub(msgs[1][0].CreatedAt).Abs() > time.Minute {
		t.Errorf("Morgan's conversation = %+v", morganThread)
	}
	caseyThread := threadOf(t, api, staff, tenant, "Casey Placeholder", casey)
	caseyMessages := listMessages(t, api, staff, tenant, caseyThread.Id)
	if len(caseyMessages) != 2 || caseyMessages[1].Text != nil || !slices.Equal(caseyMessages[1].Attachments, []string{"image"}) ||
		caseyThread.Unread || caseyThread.Status != oapi.SocialThreadStatusDone {
		t.Errorf("Casey's conversation = %+v, %+v", caseyThread, caseyMessages)
	}
	// The badge counts Riley's, the one someone is waiting on.
	if n := unreadCount(t, api, staff, tenant); n != 1 {
		t.Errorf("unread = %d", n)
	}

	// Meta delivers an imported message again by webhook: kept once, and
	// the history stays read.
	morganFirst := msgs[1][1]
	requireStatus(t, postWebhook(t, api, "page", pageID, metaSecret,
		metaMessage{from: morgan, to: pageID, mid: morganFirst.ID, text: morganFirst.Text, at: morganFirst.CreatedAt}), http.StatusOK)
	if got := externalIDs(t, tenant, morganThread.Id); len(got) != 2 {
		t.Errorf("Morgan's messages after the webhook = %v", got)
	}
	if again := threadOf(t, api, staff, tenant, "Morgan Sample", morgan); again.Unread || again.Status != oapi.SocialThreadStatusDone {
		t.Errorf("Morgan's conversation after the webhook = %+v", again)
	}

	// Connecting again does not import again.
	connectSocial(t, api, admin, tenant, code)
	if a := getAccount(t, api, staff, tenant, page.Id); *a.HistoryImport != oapi.SocialHistoryImportDone {
		t.Errorf("after connecting again: %v", *a.HistoryImport)
	}

	// The import run again from the start adds nothing.
	err := database.WithSystem(t.Context(), db.App, tenant, func(tx pgx.Tx) error {
		_, err := tx.Exec(t.Context(),
			"UPDATE social_accounts SET history_import = 'pending', history_imported_at = NULL WHERE id = $1", page.Id)
		if err != nil {
			return err
		}
		_, err = tx.Exec(t.Context(), "UPDATE social_threads SET history_imported_at = NULL WHERE account_id = $1", page.Id)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	worker := &social.HistoryWorker{DB: db.App, Meta: testMeta, Sealer: testSealer(t)}
	job := &river.Job[social.HistoryArgs]{
		JobRow: &rivertype.JobRow{Attempt: 1, MaxAttempts: 8},
		Args:   social.HistoryArgs{TenantID: tenant, AccountID: page.Id},
	}
	if err := worker.Work(t.Context(), job); err != nil {
		t.Fatal(err)
	}
	if again := getAccount(t, api, staff, tenant, page.Id); again.HistoryConversations != 3 || again.HistoryMessages != 6 {
		t.Errorf("after importing again: %d conversations, %d messages (none new)", again.HistoryConversations, again.HistoryMessages)
	}
	for i, who := range []string{riley, morgan, casey} {
		th := threadOf(t, api, staff, tenant, convs[i].Participants[0].Name, who)
		if n := len(externalIDs(t, tenant, th.Id)); n != len(msgs[i]) {
			t.Errorf("%s has %d messages after importing again", convs[i].Participants[0].Name, n)
		}
	}
	if len(listThreads(t, api, staff, tenant, "?kind=messages")) != 3 {
		t.Error("importing again added conversations")
	}
}

func TestFacebookHistoryRetriesAndUnread(t *testing.T) {
	api := newAPI(t, auth.Options{})
	startMailWorker(t)
	tm := newTeam(t, api)
	admin, staff := tm.people["admin"], tm.people["staff"]
	tenant := tm.tenant.Id

	code := "code-" + uuid.NewString()
	plan := &historyPlan{}
	pageID := planHistory(t, code, plan)
	convs, _ := standInHistory(t, pageID)
	// Meta asks Writ to slow down on the second conversation: River tries
	// again, passing over the first.
	plan.throttleConversation = convs[1].ID

	page := connectSocial(t, api, admin, tenant, code).Connected[0]
	done := waitForHistory(t, api, staff, tenant, page.Id)
	if *done.HistoryImport != oapi.SocialHistoryImportDone || done.HistoryConversations != 3 || done.HistoryMessages != 7 {
		t.Fatalf("after the import: %+v", done)
	}
	if n := messageCallsFor(plan, convs[0].ID); n != 1 {
		t.Errorf("the first conversation was read %d times", n)
	}
	if n := messageCallsFor(plan, convs[1].ID); n != 2 {
		t.Errorf("the throttled conversation was read %d times", n)
	}
	// Riley wrote an hour ago and the import started the conversation:
	// open and unread, and a reply is still allowed.
	riley := threadOf(t, api, staff, tenant, "Riley Example", convs[0].Participants[0].ID)
	if riley.Status != oapi.SocialThreadStatusOpen || !riley.Unread || riley.ReplyUntil == nil ||
		!riley.ReplyUntil.After(time.Now()) {
		t.Errorf("Riley's conversation = %+v", riley)
	}
	if n := unreadCount(t, api, staff, tenant); n != 1 {
		t.Errorf("unread = %d", n)
	}
}

func TestFacebookHistoryFailsThenSkipsDeleted(t *testing.T) {
	api := newAPI(t, auth.Options{})
	startMailWorker(t)
	tm := newTeam(t, api)
	admin, staff := tm.people["admin"], tm.people["staff"]
	tenant := tm.tenant.Id

	code := "code-" + uuid.NewString()
	plan := &historyPlan{failList: metaTokenExpired}
	pageID := planHistory(t, code, plan)
	convs, _ := standInHistory(t, pageID)

	// Meta no longer accepts the token: the import fails, and the Page is
	// marked as needing to be connected again.
	page := connectSocial(t, api, admin, tenant, code).Connected[0]
	failed := waitForHistory(t, api, staff, tenant, page.Id)
	if *failed.HistoryImport != oapi.SocialHistoryImportFailed || failed.NeedsReconnectSince == nil {
		t.Fatalf("after Meta refused: %+v", failed)
	}

	// Morgan writes, and asks to be forgotten: the office deletes the
	// conversation.
	morgan := convs[1].Participants[0].ID
	requireStatus(t, postWebhook(t, api, "page", pageID, metaSecret,
		metaMessage{from: morgan, to: pageID, mid: "m_" + uuid.NewString(), text: "Please delete what I sent."}), http.StatusOK)
	var morganThread oapi.SocialThread
	waitFor(t, "Morgan's conversation", func() bool {
		threads := listThreads(t, api, staff, tenant, "")
		if len(threads) == 1 {
			morganThread = threads[0]
		}
		return len(threads) == 1
	})
	requireStatus(t, call(t, api, admin, http.MethodDelete, threadPath(tenant, morganThread.Id), nil), http.StatusNoContent)

	// Connecting again tries the import again, and it does not bring
	// Morgan back.
	again := connectSocial(t, api, admin, tenant, code).Connected[0]
	if *again.HistoryImport != oapi.SocialHistoryImportPending || again.NeedsReconnectSince != nil {
		t.Fatalf("after connecting again: %+v", again)
	}
	done := waitForHistory(t, api, staff, tenant, page.Id)
	if *done.HistoryImport != oapi.SocialHistoryImportDone || done.HistoryConversations != 2 {
		t.Fatalf("after the second import: %+v", done)
	}
	if n := messageCallsFor(plan, convs[1].ID); n != 0 {
		t.Errorf("Morgan's conversation was read %d times", n)
	}
	for _, th := range listThreads(t, api, staff, tenant, "?limit=100") {
		if th.ParticipantName != nil && *th.ParticipantName == "Morgan Sample" {
			t.Errorf("Morgan's conversation came back: %+v", th)
		}
	}
}

func TestFacebookHistoryStaysWithItsWorkspace(t *testing.T) {
	api := newAPI(t, auth.Options{})
	startMailWorker(t)
	tm := newTeam(t, api)
	admin, staff := tm.people["admin"], tm.people["staff"]
	office := tm.tenant.Id

	code := "code-" + uuid.NewString()
	planHistory(t, code, &historyPlan{})
	page := connectSocial(t, api, admin, office, code).Connected[0]
	if a := waitForHistory(t, api, staff, office, page.Id); *a.HistoryImport != oapi.SocialHistoryImportDone {
		t.Fatalf("the office's import: %+v", a)
	}
	requireStatus(t, call(t, api, admin, http.MethodDelete, socialAccountsPath(office)+"/"+page.Id.String(), nil), http.StatusNoContent)

	// A campaign connects the Page the office let go: the Page's history
	// was the office's, and is not imported.
	outsider := newPlatformAdmin(t, api)
	campaign := createTenantOfKind(t, api, outsider, "Example Campaign", oapi.TenantKindCampaign).Id
	theirs := connectSocial(t, api, outsider, campaign, code).Connected[0]
	skipped := waitForHistory(t, api, outsider, campaign, theirs.Id)
	if *skipped.HistoryImport != oapi.SocialHistoryImportSkipped || skipped.HistoryConversations != 0 {
		t.Fatalf("the campaign's import: %+v", skipped)
	}
	if threads := listThreads(t, api, outsider, campaign, ""); len(threads) != 0 {
		t.Errorf("the campaign sees %d conversations", len(threads))
	}
	// The office still has its own.
	if threads := listThreads(t, api, staff, office, ""); len(threads) != 3 {
		t.Errorf("the office has %d conversations", len(threads))
	}
	// The import's audit event holds ids and counts only.
	var meta string
	inTenantQuery(t, office, admin, "SELECT metadata::text FROM audit_log WHERE action = 'social_account.history_imported' AND entity_id = $1",
		[]any{page.Id}, &meta)
	for _, want := range []string{`"outcome": "done"`, `"conversations": 3`, `"messages": 7`} {
		if !strings.Contains(meta, want) {
			t.Errorf("audit metadata %s lacks %s", meta, want)
		}
	}
	if strings.Contains(meta, "Riley") || strings.Contains(meta, "passport") {
		t.Errorf("audit metadata holds personal data: %s", meta)
	}
}
