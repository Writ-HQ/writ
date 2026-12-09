package social

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"

	"github.com/Writ-HQ/writ/api/internal/audit"
	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/social/socialdb"
)

// Importing a Facebook Page's earlier Messenger conversations when it is
// connected (decision 0039). Instagram's come later: Meta lets only apps
// of a verified business read them.

// The import's limits.
const (
	// HistoryConversations is how many of a Page's conversations are
	// imported: the most recently active.
	HistoryConversations = 100
	// HistoryMessages is how many of each conversation's messages are
	// imported: its most recent, as many as Meta gives the details of.
	HistoryMessages = MaxHistoryMessages
	// historyTimeout bounds one run of the job.
	historyTimeout = 15 * time.Minute
)

// HistoryState is where a Page's import is.
type HistoryState string

// The import's states. An account with none was never asked to import:
// an Instagram account, or a Page connected before imports existed.
const (
	HistoryPending HistoryState = "pending"
	HistoryDone    HistoryState = "done"
	HistoryFailed  HistoryState = "failed"
	// HistorySkipped: another workspace had the Page before, and what was
	// written to it then is not this one's.
	HistorySkipped HistoryState = "skipped"
)

// HistoryArgs is the job that imports a Page's earlier conversations. It
// names the tenant and the account, and nothing else.
type HistoryArgs struct {
	TenantID  uuid.UUID `json:"tenant_id"`
	AccountID uuid.UUID `json:"account_id"`
}

// Kind is the job's name.
func (HistoryArgs) Kind() string { return "social.history" }

// InsertOpts allows several attempts: Meta asking Writ to slow down, or
// not answering, makes River try again later, and each try passes over
// the conversations already imported.
func (HistoryArgs) InsertOpts() river.InsertOpts { return river.InsertOpts{MaxAttempts: 8} }

// HistoryWorker imports a Page's most recent conversations, each with its
// most recent messages, as the webhook would have recorded them.
type HistoryWorker struct {
	river.WorkerDefaults[HistoryArgs]
	DB     DB
	Meta   Meta
	Sealer *Sealer
}

// Timeout gives the import time for its hundred conversations.
func (w *HistoryWorker) Timeout(*river.Job[HistoryArgs]) time.Duration { return historyTimeout }

// errHistoryStopped: the account was disconnected during the import.
var errHistoryStopped = errors.New("social: the account was disconnected during the import")

// historyAccount is what the import knows of the account.
type historyAccount struct {
	id     uuid.UUID
	page   PageAccess
	use    tokenUse
	tenant uuid.UUID
}

// Work imports the conversations.
func (w *HistoryWorker) Work(ctx context.Context, job *river.Job[HistoryArgs]) error {
	if w.Meta == nil || w.Sealer == nil {
		return errNoMeta
	}
	a := job.Args
	acc := historyAccount{id: a.AccountID, tenant: a.TenantID}
	run := false
	err := database.WithSystem(ctx, w.DB, a.TenantID, func(tx pgx.Tx) error {
		q := socialdb.New(tx)
		account, err := q.GetAccount(ctx, a.AccountID)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if account.HistoryImport == nil || HistoryState(*account.HistoryImport) != HistoryPending {
			return nil
		}
		if AccountStatus(account.Status) != Connected || Platform(account.Platform) != Facebook {
			return finishHistory(ctx, tx, a.TenantID, a.AccountID, HistoryFailed)
		}
		elsewhere, err := q.AccountHeldElsewhere(ctx, socialdb.AccountHeldElsewhereParams{
			Platform: account.Platform, ExternalID: account.ExternalID, TenantID: a.TenantID,
		})
		if err != nil {
			return err
		}
		if elsewhere {
			return finishHistory(ctx, tx, a.TenantID, a.AccountID, HistorySkipped)
		}
		token, err := w.Sealer.Open(account.AccessToken, a.TenantID, Platform(account.Platform), account.ExternalID)
		if err != nil {
			return err
		}
		acc.page = PageAccess{PageID: account.ExternalID, Token: token}
		acc.use = tokenUse{accountID: account.ID, connectedAt: account.ConnectedAt}
		run = true
		return nil
	})
	if err != nil || !run {
		return err
	}

	callCtx, cancel := context.WithTimeout(ctx, sendTimeout)
	conversations, err := w.Meta.Conversations(callCtx, acc.page, HistoryConversations)
	cancel()
	if err != nil {
		return w.stop(ctx, job, acc, err)
	}
	for _, c := range conversations {
		if err := w.importOne(ctx, acc, c); err != nil {
			return w.stop(ctx, job, acc, err)
		}
	}
	return database.WithSystem(context.WithoutCancel(ctx), w.DB, a.TenantID, func(tx pgx.Tx) error {
		return finishHistory(ctx, tx, a.TenantID, a.AccountID, HistoryDone)
	})
}

// importOne imports one conversation, unless it was imported before (by
// an earlier try) or its person's conversation was deleted in Writ.
func (w *HistoryWorker) importOne(ctx context.Context, acc historyAccount, c Conversation) error {
	participant, name := participantOf(c, acc.page.PageID)
	if participant != "" {
		var skip bool
		err := database.WithSystem(ctx, w.DB, acc.tenant, func(tx pgx.Tx) error {
			var err error
			skip, err = leaveAlone(ctx, socialdb.New(tx), acc.id, participant)
			return err
		})
		if err != nil || skip {
			return err
		}
	}
	callCtx, cancel := context.WithTimeout(ctx, sendTimeout)
	messages, err := w.Meta.ConversationMessages(callCtx, acc.page, c.ID, HistoryMessages)
	cancel()
	if err != nil {
		return err
	}
	if participant == "" {
		participant = participantFromMessages(messages, acc.page.PageID)
	}
	if participant == "" {
		return nil
	}
	return database.WithSystem(ctx, w.DB, acc.tenant, func(tx pgx.Tx) error {
		return importConversation(ctx, tx, acc, participant, name, messages, time.Now())
	})
}

// participantOf is the person in a conversation (not the Page), and their
// name if Meta gave it.
func participantOf(c Conversation, pageID string) (string, string) {
	for _, p := range c.Participants {
		if p.ID != pageID && validMetaID(p.ID) {
			return p.ID, cleanName(p.Name)
		}
	}
	return "", ""
}

// participantFromMessages finds the person from the messages, when Meta
// listed no participants.
func participantFromMessages(messages []HistoryMessage, pageID string) string {
	for _, m := range messages {
		if m.FromID != pageID && validMetaID(m.FromID) {
			return m.FromID
		}
		for _, to := range m.ToIDs {
			if to != pageID && validMetaID(to) {
				return to
			}
		}
	}
	return ""
}

// leaveAlone reports whether the import passes over a person: their
// conversation was imported already, or deleted in Writ (for someone who
// asked to be forgotten), which the import must not bring back.
func leaveAlone(ctx context.Context, q *socialdb.Queries, accountID uuid.UUID, participant string) (bool, error) {
	found, err := q.FindThreadForImport(ctx, socialdb.FindThreadForImportParams{AccountID: accountID, ParticipantID: participant})
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return found.DeletedAt != nil || found.HistoryImportedAt != nil, nil
}

// importConversation records one conversation's messages as the webhook
// would have: the person's as received, the Page's as sent, each once
// (unique on Meta's id, so a message the webhook brought is not repeated,
// nor is one the webhook brings later). A conversation the import starts
// is open and unread only if the person wrote last and Meta still allows a
// reply; otherwise it is history, done and read. One the webhook started
// is left as the team has it.
func importConversation(ctx context.Context, tx pgx.Tx, acc historyAccount, participant, name string,
	messages []HistoryMessage, now time.Time) error {
	q := socialdb.New(tx)
	account, err := q.GetAccount(ctx, acc.id)
	if err != nil {
		return err
	}
	if AccountStatus(account.Status) != Connected {
		return errHistoryStopped
	}
	if skip, err := leaveAlone(ctx, q, acc.id, participant); err != nil || skip {
		return err
	}
	var theirs []HistoryMessage
	for _, m := range messages {
		switch {
		case !validMessageID(m.ID):
		case m.FromID == participant:
			theirs = append(theirs, m)
		case m.FromID == acc.page.PageID && slices.Contains(m.ToIDs, participant):
			theirs = append(theirs, m)
		}
	}
	if len(theirs) == 0 {
		return nil
	}
	// Oldest first, as they happened.
	slices.SortStableFunc(theirs, func(a, b HistoryMessage) int { return a.CreatedAt.Compare(b.CreatedAt) })
	newest := theirs[len(theirs)-1]
	threadID, started, err := startThread(ctx, q, acc.id, participant, newest.CreatedAt)
	if err != nil {
		return err
	}
	added := 0
	var lastInbound *time.Time
	for _, m := range theirs {
		text := cleanText(m.Text)
		kinds := attachmentKinds(len(m.Attachments), func(i int) string { return m.Attachments[i] })
		if text == nil && len(kinds) == 0 {
			kinds = []string{"unsupported"}
		}
		if m.FromID == participant {
			at := m.CreatedAt
			lastInbound = &at
			ok, err := addReceived(ctx, q, threadID, acc.id, In, Received, m.ID, text, kinds, m.CreatedAt)
			if err != nil {
				return err
			}
			if ok {
				added++
			}
			continue
		}
		if text != nil {
			// A reply sent through Writ whose id the worker has not yet
			// recorded, as with echoes.
			_, err := q.MatchEcho(ctx, socialdb.MatchEchoParams{
				ExternalID: m.ID, ThreadID: threadID, Text: *text, AccountID: acc.id,
			})
			if err == nil {
				continue
			}
			if !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
		}
		ok, err := addReceived(ctx, q, threadID, acc.id, Out, Sent, m.ID, text, kinds, m.CreatedAt)
		if err != nil {
			return err
		}
		if ok {
			added++
		}
	}
	if err := q.NoteImported(ctx, socialdb.NoteImportedParams{ID: threadID, LastAt: newest.CreatedAt, LastInboundAt: lastInbound}); err != nil {
		return err
	}
	if started {
		status, unread := importedTriage(newest, participant, now)
		if err := q.TriageImported(ctx, socialdb.TriageImportedParams{ID: threadID, Status: string(status), Unread: unread}); err != nil {
			return err
		}
		if name != "" {
			if err := q.SetParticipantName(ctx, socialdb.SetParticipantNameParams{ID: threadID, Name: &name}); err != nil {
				return err
			}
		} else {
			client, err := river.ClientFromContextSafely[pgx.Tx](ctx)
			if err != nil {
				return fmt.Errorf("social: no job client to ask for a name: %w", err)
			}
			if _, err := client.InsertTx(ctx, tx, ProfileArgs{TenantID: acc.tenant, ThreadID: threadID}, nil); err != nil {
				return err
			}
		}
	}
	if !started && name != "" {
		// Meta's name, where the webhook's conversation has none yet.
		if err := q.SetParticipantName(ctx, socialdb.SetParticipantNameParams{ID: threadID, Name: &name}); err != nil {
			return err
		}
	}
	if added == 0 {
		return nil
	}
	return q.NoteHistoryProgress(ctx, socialdb.NoteHistoryProgressParams{ID: acc.id, Conversations: 1, Messages: int32(added)}) //nolint:gosec // at most MaxHistoryMessages
}

// importedTriage is where a conversation the import started goes in the
// team's work: open and unread if the person wrote last and Meta still
// allows a reply (someone may be waiting, and can still be answered);
// done and read otherwise (history, which nobody can answer through Writ
// anyway, or which the Page answered).
func importedTriage(newest HistoryMessage, participant string, now time.Time) (ThreadStatus, bool) {
	if newest.FromID == participant && windowOpen(&newest.CreatedAt, now) {
		return Open, true
	}
	return Done, false
}

// stop ends an import that Meta's answer interrupted. Meta asking Writ to
// slow down, or not answering, leaves it pending and returns the error,
// for River to try again later (the conversations done are passed over
// then), until the last attempt, which fails it. A token Meta no longer
// accepts marks the account (decision 0029) and fails the import; any
// other refusal fails it too. Connecting the Page again tries a failed
// import again.
func (w *HistoryWorker) stop(ctx context.Context, job *river.Job[HistoryArgs], acc historyAccount, cause error) error {
	done := context.WithoutCancel(ctx)
	retry := !errors.Is(cause, ErrRejected) && !errors.Is(cause, errHistoryStopped) && job.Attempt < job.MaxAttempts
	if retry {
		slog.WarnContext(done, "social: importing conversations will be tried again", "account_id", acc.id, "error", cause.Error())
		return cause
	}
	slog.WarnContext(done, "social: importing conversations failed", "account_id", acc.id, "error", cause.Error())
	return database.WithSystem(done, w.DB, acc.tenant, func(tx pgx.Tx) error {
		if errors.Is(cause, ErrNeedsReconnect) {
			if err := acc.use.refused(done, tx, acc.tenant); err != nil {
				return err
			}
		}
		return finishHistory(done, tx, acc.tenant, acc.id, HistoryFailed)
	})
}

// finishHistory records how an import ended, and audits it with the
// account's id and the counts only.
func finishHistory(ctx context.Context, tx pgx.Tx, tenantID, accountID uuid.UUID, outcome HistoryState) error {
	counts, err := socialdb.New(tx).FinishHistoryImport(ctx, socialdb.FinishHistoryImportParams{ID: accountID, Outcome: string(outcome)})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	return audit.Record(ctx, tx, audit.Event{
		TenantID: tenantID, Action: "social_account.history_imported", EntityType: "social_account", EntityID: accountID,
		Metadata: map[string]any{
			"outcome": string(outcome), "conversations": counts.HistoryConversations, "messages": counts.HistoryMessages,
		},
	})
}
