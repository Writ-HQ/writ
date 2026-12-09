package social

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/Writ-HQ/writ/api/internal/audit"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/contacts"
	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/social/socialdb"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

// ListThreads returns one page of the inbox, the latest message first.
func (s *Service) ListThreads(ctx context.Context, user auth.User, m tenants.Membership, f ThreadFilter, cursor string, limit int) ([]Thread, string, error) {
	if err := allowed(m, tenants.InboxRead); err != nil {
		return nil, "", err
	}
	if f.Status != nil && *f.Status != Open && *f.Status != Done {
		return nil, "", invalid("status", "status must be open or done.")
	}
	if f.Kind != nil && *f.Kind != Messages && *f.Kind != Comments {
		return nil, "", invalid("kind", "kind must be messages or comments.")
	}
	// The cursor carries the last conversation's last_message_at with its
	// id (cursor.go): a new message moves a conversation to the top.
	after, err := decodeKeyedCursor(cursor)
	if err != nil {
		return nil, "", err
	}
	if after.ID.Valid && after.At == nil {
		return nil, "", ErrInvalidCursor // every conversation has a time
	}
	limit = pageSize(limit)
	p := socialdb.ListThreadsParams{AfterID: after.ID, PageSize: int32(limit + 1)} //nolint:gosec // at most MaxPageSize+1
	if after.At != nil {
		p.AfterAt = *after.At
	}
	if f.Status != nil {
		st := string(*f.Status)
		p.Status = &st
	}
	if f.AccountID != nil {
		p.AccountID = uuid.NullUUID{UUID: *f.AccountID, Valid: true}
	}
	if f.PersonID != nil {
		p.PersonID = uuid.NullUUID{UUID: *f.PersonID, Valid: true}
	}
	if f.Unread != nil {
		p.Unread = pgtype.Bool{Bool: *f.Unread, Valid: true}
	}
	if f.Kind != nil {
		kind := string(*f.Kind)
		p.Kind = &kind
	}
	var out []Thread
	err = database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := socialdb.New(tx)
		// A cursor names one of the tenant's conversations, deleted since
		// or not; anything else is refused the same way.
		if after.ID.Valid {
			ok, err := q.ThreadEverExisted(ctx, after.ID.UUID)
			if err != nil {
				return err
			}
			if !ok {
				return ErrInvalidCursor
			}
		}
		rows, err := q.ListThreads(ctx, p)
		if err != nil {
			return err
		}
		out, err = toThreads(ctx, tx, rows)
		return err
	})
	if err != nil {
		return nil, "", wrap("listing conversations", err)
	}
	next := ""
	if len(out) > limit {
		out = out[:limit]
		last := out[limit-1]
		next = encodeKeyedCursor(last.ID, &last.LastMessageAt)
	}
	return out, next, nil
}

// UnreadCount counts the open conversations and comment threads that are
// unread, on accounts still connected: the others cannot be replied to
// (decisions 0024 and 0035).
func (s *Service) UnreadCount(ctx context.Context, user auth.User, m tenants.Membership) (InboxSummary, error) {
	if err := allowed(m, tenants.InboxRead); err != nil {
		return InboxSummary{}, err
	}
	var out InboxSummary
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		rows, err := socialdb.New(tx).CountUnreadOpen(ctx)
		for _, r := range rows {
			switch ThreadKind(r.Kind) {
			case Messages:
				out.Messages = int(r.Unread)
			case Comments:
				out.Comments = int(r.Unread)
			}
		}
		return err
	})
	return out, wrap("counting unread conversations", err)
}

// requireKind returns ErrNotFound unless the thread is there and of the
// kind: a conversation has no comments, and comments no messages.
func requireKind(ctx context.Context, q *socialdb.Queries, threadID uuid.UUID, want ThreadKind) error {
	kind, err := q.ThreadKind(ctx, threadID)
	if err != nil {
		return notFoundIfNoRows(err)
	}
	if ThreadKind(kind) != want {
		return ErrNotFound
	}
	return nil
}

// GetThread returns one conversation.
func (s *Service) GetThread(ctx context.Context, user auth.User, m tenants.Membership, id uuid.UUID) (Thread, error) {
	if err := allowed(m, tenants.InboxRead); err != nil {
		return Thread{}, err
	}
	var out Thread
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		var err error
		out, err = getThread(ctx, tx, id)
		return err
	})
	return out, wrap("reading a conversation", err)
}

func getThread(ctx context.Context, tx pgx.Tx, id uuid.UUID) (Thread, error) {
	row, err := socialdb.New(tx).GetThread(ctx, id)
	if err != nil {
		return Thread{}, notFoundIfNoRows(err)
	}
	all, err := toThreads(ctx, tx, []socialdb.ListThreadsRow{socialdb.ListThreadsRow(row)})
	if err != nil {
		return Thread{}, err
	}
	return all[0], nil
}

// UpdateThread marks a conversation done or open, read or unread, or links
// it to a person.
func (s *Service) UpdateThread(ctx context.Context, user auth.User, m tenants.Membership, id uuid.UUID, p ThreadPatch) (Thread, error) {
	if err := allowed(m, tenants.InboxReply); err != nil {
		return Thread{}, err
	}
	if p.Status != nil && *p.Status != Open && *p.Status != Done {
		return Thread{}, invalid("status", "status must be open or done.")
	}
	if p.PersonID != nil && p.ClearPerson {
		return Thread{}, invalid("person_id", "person_id cannot be given and cleared at once.")
	}
	var out Thread
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := socialdb.New(tx)
		row, err := q.GetThreadForUpdate(ctx, id)
		if err != nil {
			return notFoundIfNoRows(err)
		}
		next := socialdb.UpdateThreadParams{ID: id, Status: row.Status, Unread: row.Unread, PersonID: row.PersonID}
		if p.Status != nil {
			next.Status = string(*p.Status)
		}
		if p.Unread != nil {
			next.Unread = *p.Unread
		}
		if p.ClearPerson {
			next.PersonID = uuid.NullUUID{}
		}
		if p.PersonID != nil {
			found, err := contacts.Names(ctx, tx, []uuid.UUID{*p.PersonID})
			if err != nil {
				return err
			}
			if _, ok := found[*p.PersonID]; !ok {
				return invalid("person_id", "person_id is not one of the tenant's people.")
			}
			next.PersonID = uuid.NullUUID{UUID: *p.PersonID, Valid: true}
		}
		if err := q.UpdateThread(ctx, next); err != nil {
			return err
		}
		if next.PersonID != row.PersonID {
			action, person := "social_thread.linked", next.PersonID
			if !next.PersonID.Valid {
				action, person = "social_thread.unlinked", row.PersonID
			}
			if err := audit.Record(ctx, tx, audit.Event{
				TenantID: m.Tenant.ID, ActorUserID: user.ID, Action: action, EntityType: "social_thread",
				EntityID: id, Metadata: map[string]any{"person_id": person.UUID},
			}); err != nil {
				return err
			}
		}
		out, err = getThread(ctx, tx, id)
		return err
	})
	return out, wrap("changing a conversation", err)
}

// DeleteThread deletes a conversation, for good at the next retention run.
func (s *Service) DeleteThread(ctx context.Context, user auth.User, m tenants.Membership, id uuid.UUID) error {
	if err := allowed(m, tenants.SocialManage); err != nil {
		return err
	}
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		n, err := socialdb.New(tx).DeleteThread(ctx, id)
		if err != nil {
			return err
		}
		if n == 0 {
			return ErrNotFound
		}
		return audit.Record(ctx, tx, audit.Event{
			TenantID: m.Tenant.ID, ActorUserID: user.ID, Action: "social_thread.deleted", EntityType: "social_thread", EntityID: id,
		})
	})
	return wrap("deleting a conversation", err)
}

// ListMessages returns one page of a conversation's messages, newest
// first.
func (s *Service) ListMessages(ctx context.Context, user auth.User, m tenants.Membership, threadID uuid.UUID, cursor string, limit int) ([]Message, string, error) {
	if err := allowed(m, tenants.InboxRead); err != nil {
		return nil, "", err
	}
	after, err := decodeCursor(cursor)
	if err != nil {
		return nil, "", err
	}
	limit = pageSize(limit)
	var out []Message
	err = database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := socialdb.New(tx)
		if err := requireKind(ctx, q, threadID, Messages); err != nil {
			return err
		}
		// A message's place never changes, so its id is enough; but it
		// must be one of this conversation's.
		if after.Valid {
			ok, err := q.MessageInThread(ctx, socialdb.MessageInThreadParams{ID: after.UUID, ThreadID: threadID})
			if err != nil {
				return err
			}
			if !ok {
				return ErrInvalidCursor
			}
		}
		rows, err := q.ListMessages(ctx, socialdb.ListMessagesParams{
			ThreadID: threadID, After: after, PageSize: int32(limit + 1), //nolint:gosec // at most MaxPageSize+1
		})
		if err != nil {
			return err
		}
		out, err = toMessages(ctx, tx, rows)
		return err
	})
	if err != nil {
		return nil, "", wrap("listing messages", err)
	}
	next := ""
	if len(out) > limit {
		out = out[:limit]
		next = encodeCursor(out[limit-1].ID)
	}
	return out, next, nil
}

// Reply queues a reply, sent in the background (ReplyWorker).
func (s *Service) Reply(ctx context.Context, user auth.User, m tenants.Membership, threadID uuid.UUID, text string) (Message, error) {
	if err := allowed(m, tenants.InboxReply); err != nil {
		return Message{}, err
	}
	if !s.metaOn() {
		return Message{}, ErrOff
	}
	if err := checkReply(text); err != nil {
		return Message{}, err
	}
	var out Message
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := socialdb.New(tx)
		thread, err := q.GetThreadForUpdate(ctx, threadID)
		if err != nil {
			return notFoundIfNoRows(err)
		}
		if ThreadKind(thread.Kind) != Messages {
			return ErrNotFound
		}
		account, err := q.GetAccount(ctx, thread.AccountID)
		if err != nil {
			return err
		}
		if AccountStatus(account.Status) != Connected {
			return ErrDisconnected
		}
		if !windowOpen(thread.LastInboundAt, time.Now()) {
			return ErrWindowClosed
		}
		row, err := q.AddReply(ctx, socialdb.AddReplyParams{
			ThreadID: threadID, AccountID: account.ID, Text: &text, SentBy: uuid.NullUUID{UUID: user.ID, Valid: true},
		})
		if err != nil {
			return err
		}
		if err := q.NoteReply(ctx, socialdb.NoteReplyParams{ID: threadID, At: row.OccurredAt}); err != nil {
			return err
		}
		if _, err := s.inserter.InsertTx(ctx, tx, ReplyArgs{TenantID: m.Tenant.ID, MessageID: row.ID}, nil); err != nil {
			return err
		}
		all, err := toMessages(ctx, tx, []socialdb.SocialMessage{row})
		if err != nil {
			return err
		}
		out = all[0]
		return audit.Record(ctx, tx, audit.Event{
			TenantID: m.Tenant.ID, ActorUserID: user.ID, Action: "social_thread.replied", EntityType: "social_thread",
			EntityID: threadID, Metadata: map[string]any{"message_id": row.ID, "platform": account.Platform},
		})
	})
	return out, wrap("replying", err)
}

func checkReply(text string) error {
	switch {
	case strings.TrimSpace(text) == "":
		return &InvalidError{Field: "text", Required: true, Message: "text is required."}
	case !utf8.ValidString(text) || strings.ContainsRune(text, 0):
		return invalid("text", "text must be plain text.")
	case utf8.RuneCountInString(text) > MaxReplyRunes:
		return invalid("text", "text must be at most 1000 characters.")
	}
	return nil
}

// windowOpen reports whether Meta still allows replies at now.
func windowOpen(lastInbound *time.Time, now time.Time) bool {
	return lastInbound != nil && now.Before(lastInbound.Add(ReplyWindow))
}

func toThreads(ctx context.Context, tx pgx.Tx, rows []socialdb.ListThreadsRow) ([]Thread, error) {
	var ids []uuid.UUID
	for _, r := range rows {
		if r.PersonID.Valid {
			ids = append(ids, r.PersonID.UUID)
		}
	}
	names, err := contacts.Names(ctx, tx, ids)
	if err != nil {
		return nil, err
	}
	out := make([]Thread, len(rows))
	for i, r := range rows {
		t := Thread{
			ID: r.ID, AccountID: r.AccountID, AccountName: r.AccountName, Platform: Platform(r.Platform), Kind: ThreadKind(r.Kind),
			PostID: r.PostExternalID, PostURL: r.PostUrl, ParticipantName: r.ParticipantName,
			Status: ThreadStatus(r.Status), Unread: r.Unread, LastMessageAt: r.LastMessageAt,
			ReplyUntil: replyUntil(r.LastInboundAt), CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
		}
		if r.Preview != "" {
			preview := r.Preview
			t.Preview = &preview
		}
		if r.PersonID.Valid {
			p := LinkedPerson{ID: r.PersonID.UUID, Deleted: true}
			if n, ok := names[r.PersonID.UUID]; ok {
				p = LinkedPerson{ID: n.ID, FirstName: n.FirstName, LastName: n.LastName}
			}
			t.Person = &p
		}
		out[i] = t
	}
	return out, nil
}

func toMessages(ctx context.Context, tx pgx.Tx, rows []socialdb.SocialMessage) ([]Message, error) {
	var ids []uuid.UUID
	for _, r := range rows {
		if r.SentBy.Valid {
			ids = append(ids, r.SentBy.UUID)
		}
	}
	team, err := auth.People(ctx, tx, ids)
	if err != nil {
		return nil, err
	}
	out := make([]Message, len(rows))
	for i, r := range rows {
		msg := Message{
			ID: r.ID, ThreadID: r.ThreadID, Direction: Direction(r.Direction), Text: r.Text, Attachments: r.Attachments,
			Status: MessageStatus(r.Status), OccurredAt: r.OccurredAt, CreatedAt: r.CreatedAt,
		}
		if msg.Attachments == nil {
			msg.Attachments = []string{}
		}
		if r.Failure != nil {
			f := Failure(*r.Failure)
			msg.Failure = &f
		}
		if r.SentBy.Valid {
			msg.SentBy = &Teammate{ID: r.SentBy.UUID, DisplayName: team[r.SentBy.UUID].DisplayName}
		}
		if r.AutoReply != nil {
			k := AutoReplyKind(*r.AutoReply)
			msg.AutoReply = &k
		}
		out[i] = msg
	}
	return out, nil
}

var errNoMeta = errors.New("social: this worker has no Meta client (SOCIAL_DIR, SOCIAL_TOKEN_KEY)")
