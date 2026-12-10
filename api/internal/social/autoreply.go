package social

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/Writ-HQ/writ/api/internal/audit"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/social/socialdb"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

// AutoReplyKind is which auto-reply a message is (decision 0041).
type AutoReplyKind string

const (
	// InstantReply is sent once, when someone first writes.
	InstantReply AutoReplyKind = "instant"
	// AwayReply is sent when someone writes outside the office's hours.
	AwayReply AutoReplyKind = "away"
)

const (
	// MaxAutoReplyRunes is the longest auto-reply in one language; both
	// languages together stay under Meta's 2,000 characters.
	MaxAutoReplyRunes = 900
	// AutoReplyEvery is how often one conversation may get an auto-reply.
	AutoReplyEvery = 24 * time.Hour
	// autoReplyStale is how old a message may be and still be answered:
	// Meta sends again messages it was unsure Writ took, sometimes late.
	autoReplyStale = time.Hour
)

// Texts is an auto-reply in English, French or both; an empty string is
// not written.
type Texts struct {
	EN string
	FR string
}

// Message is what is sent: both languages, English first, when both are
// written.
func (t Texts) Message() string {
	en, fr := strings.TrimSpace(t.EN), strings.TrimSpace(t.FR)
	switch {
	case en != "" && fr != "":
		return en + "\n\n" + fr
	case en != "":
		return en
	default:
		return fr
	}
}

// AutoReplies are an account's auto-replies. Days are ISO weekdays (1 is
// Monday); Opens and Closes are minutes after midnight on the tenant's
// clock.
type AutoReplies struct {
	AccountID uuid.UUID
	InstantOn bool
	Instant   Texts
	AwayOn    bool
	Away      Texts
	Days      []int
	Opens     int
	Closes    int
	UpdatedBy *Teammate
	UpdatedAt *time.Time
}

// DefaultAutoReplies are an account's settings before anyone saves them:
// both off, weekdays nine to five.
func DefaultAutoReplies(accountID uuid.UUID) AutoReplies {
	return AutoReplies{AccountID: accountID, Days: []int{1, 2, 3, 4, 5}, Opens: 9 * 60, Closes: 17 * 60}
}

// Open reports whether at falls in the office's hours, on loc's clock.
func (a AutoReplies) Open(at time.Time, loc *time.Location) bool {
	local := at.In(loc)
	day := int(local.Weekday())
	if day == 0 {
		day = 7
	}
	if !slices.Contains(a.Days, day) {
		return false
	}
	minute := local.Hour()*60 + local.Minute()
	return minute >= a.Opens && minute < a.Closes
}

// ChooseAutoReply decides whether a message from someone gets an
// auto-reply, and which: the away message when the office is closed,
// otherwise the instant reply when the conversation has just started.
// Never more than one in AutoReplyEvery in a conversation, and never for
// a message more than an hour old.
func ChooseAutoReply(a AutoReplies, started bool, lastAuto *time.Time, at, now time.Time, loc *time.Location) (AutoReplyKind, string, bool) {
	if now.Sub(at) > autoReplyStale {
		return "", "", false
	}
	if lastAuto != nil && at.Sub(*lastAuto) < AutoReplyEvery {
		return "", "", false
	}
	if a.AwayOn && !a.Open(at, loc) {
		if text := a.Away.Message(); text != "" {
			return AwayReply, text, true
		}
	}
	if a.InstantOn && started {
		if text := a.Instant.Message(); text != "" {
			return InstantReply, text, true
		}
	}
	return "", "", false
}

// checkAutoReplies validates settings an owner or admin saves.
func checkAutoReplies(a AutoReplies) error {
	for _, f := range []struct {
		field string
		text  string
	}{
		{"instant.en", a.Instant.EN}, {"instant.fr", a.Instant.FR}, {"away.en", a.Away.EN}, {"away.fr", a.Away.FR},
	} {
		switch {
		case !utf8.ValidString(f.text) || strings.ContainsRune(f.text, 0):
			return invalid(f.field, f.field+" must be plain text.")
		case utf8.RuneCountInString(strings.TrimSpace(f.text)) > MaxAutoReplyRunes:
			return invalid(f.field, fmt.Sprintf("%s must be at most %d characters.", f.field, MaxAutoReplyRunes))
		}
	}
	if a.InstantOn && a.Instant.Message() == "" {
		return invalid("instant", "an instant reply that is on needs text in English, French or both.")
	}
	if a.AwayOn && a.Away.Message() == "" {
		return invalid("away", "an away message that is on needs text in English, French or both.")
	}
	seen := map[int]bool{}
	for _, d := range a.Days {
		if d < 1 || d > 7 || seen[d] {
			return invalid("days", "days must be different weekdays from 1 (Monday) to 7 (Sunday).")
		}
		seen[d] = true
	}
	if a.Opens < 0 || a.Closes > 24*60-1 || a.Opens >= a.Closes {
		return invalid("opens", "opens must be before closes, on the same day.")
	}
	return nil
}

// GetAutoReplies returns an account's auto-replies, or the defaults when
// none were saved.
func (s *Service) GetAutoReplies(ctx context.Context, user auth.User, m tenants.Membership, accountID uuid.UUID) (AutoReplies, error) {
	if err := allowed(m, tenants.InboxRead); err != nil {
		return AutoReplies{}, err
	}
	var out AutoReplies
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := socialdb.New(tx)
		if _, err := q.GetAccount(ctx, accountID); err != nil {
			return notFoundIfNoRows(err)
		}
		row, err := q.GetAutoReplies(ctx, accountID)
		if errors.Is(err, pgx.ErrNoRows) {
			out = DefaultAutoReplies(accountID)
			return nil
		}
		if err != nil {
			return err
		}
		out, err = toAutoReplies(ctx, tx, row)
		return err
	})
	return out, wrap("reading auto-replies", err)
}

// SetAutoReplies saves an account's auto-replies. Owners and admins
// (social.manage); recorded in the audit log without the texts.
func (s *Service) SetAutoReplies(ctx context.Context, user auth.User, m tenants.Membership, a AutoReplies) (AutoReplies, error) {
	if err := allowed(m, tenants.SocialManage); err != nil {
		return AutoReplies{}, err
	}
	a.Instant = Texts{EN: strings.TrimSpace(a.Instant.EN), FR: strings.TrimSpace(a.Instant.FR)}
	a.Away = Texts{EN: strings.TrimSpace(a.Away.EN), FR: strings.TrimSpace(a.Away.FR)}
	if err := checkAutoReplies(a); err != nil {
		return AutoReplies{}, err
	}
	days := make([]int16, len(a.Days))
	sorted := slices.Clone(a.Days)
	slices.Sort(sorted)
	for i, d := range sorted {
		days[i] = int16(d) // #nosec G115 -- checkAutoReplies keeps d between 1 and 7
	}
	var out AutoReplies
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := socialdb.New(tx)
		account, err := q.GetAccount(ctx, a.AccountID)
		if err != nil {
			return notFoundIfNoRows(err)
		}
		row, err := q.SetAutoReplies(ctx, socialdb.SetAutoRepliesParams{
			AccountID: a.AccountID, InstantOn: a.InstantOn, InstantEn: optional(a.Instant.EN), InstantFr: optional(a.Instant.FR),
			AwayOn: a.AwayOn, AwayEn: optional(a.Away.EN), AwayFr: optional(a.Away.FR), Days: days,
			Opens: clock(a.Opens), Closes: clock(a.Closes), UpdatedBy: user.ID,
		})
		if err != nil {
			return err
		}
		if out, err = toAutoReplies(ctx, tx, row); err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.Event{
			TenantID: m.Tenant.ID, ActorUserID: user.ID, Action: "social_account.auto_replies_changed",
			EntityType: "social_account", EntityID: a.AccountID,
			Metadata: map[string]any{"platform": account.Platform, "instant_on": a.InstantOn, "away_on": a.AwayOn},
		})
	})
	return out, wrap("saving auto-replies", err)
}

// autoReply queues an auto-reply to a message just received, if the
// account's settings call for one, inside the webhook's transaction.
func (s *Service) autoReply(ctx context.Context, tx pgx.Tx, account socialdb.FindAccountRow, threadID uuid.UUID,
	started bool, at time.Time) error {
	if !s.metaOn() {
		return nil
	}
	q := socialdb.New(tx)
	row, err := q.GetAutoReplies(ctx, account.AccountID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	settings := fromAutoReplyRow(row)
	if !settings.InstantOn && !settings.AwayOn {
		return nil
	}
	// Messages still arrive in a read-only workspace, but Writ answers
	// none for it (decision 0064).
	if readOnly, err := tenants.ReadOnlyNow(ctx, tx, time.Now()); err != nil || readOnly {
		return err
	}
	thread, err := q.GetThreadForUpdate(ctx, threadID)
	if err != nil {
		return err
	}
	loc, err := tenants.LocationOf(ctx, tx)
	if err != nil {
		return err
	}
	kind, text, ok := ChooseAutoReply(settings, started, thread.AutoRepliedAt, at, time.Now(), loc)
	if !ok {
		return nil
	}
	k := string(kind)
	msg, err := q.AddAutoReply(ctx, socialdb.AddAutoReplyParams{
		ThreadID: threadID, AccountID: account.AccountID, Text: &text, AutoReply: &k,
	})
	if err != nil {
		return err
	}
	if err := q.NoteAutoReplied(ctx, socialdb.NoteAutoRepliedParams{ID: threadID, At: &msg.OccurredAt}); err != nil {
		return err
	}
	if _, err := s.inserter.InsertTx(ctx, tx, ReplyArgs{TenantID: account.TenantID, MessageID: msg.ID}, nil); err != nil {
		return err
	}
	return audit.Record(ctx, tx, audit.Event{
		TenantID: account.TenantID, Action: "social_thread.auto_replied", EntityType: "social_thread", EntityID: threadID,
		Metadata: map[string]any{"message_id": msg.ID, "kind": k},
	})
}

func fromAutoReplyRow(r socialdb.SocialAutoReply) AutoReplies {
	days := make([]int, len(r.Days))
	for i, d := range r.Days {
		days[i] = int(d)
	}
	return AutoReplies{
		AccountID: r.AccountID, InstantOn: r.InstantOn, Instant: Texts{EN: deref(r.InstantEn), FR: deref(r.InstantFr)},
		AwayOn: r.AwayOn, Away: Texts{EN: deref(r.AwayEn), FR: deref(r.AwayFr)}, Days: days,
		Opens: minutes(r.Opens), Closes: minutes(r.Closes),
	}
}

func toAutoReplies(ctx context.Context, tx pgx.Tx, r socialdb.SocialAutoReply) (AutoReplies, error) {
	out := fromAutoReplyRow(r)
	team, err := auth.People(ctx, tx, []uuid.UUID{r.UpdatedBy})
	if err != nil {
		return AutoReplies{}, err
	}
	out.UpdatedBy = &Teammate{ID: r.UpdatedBy, DisplayName: team[r.UpdatedBy].DisplayName}
	at := r.UpdatedAt
	out.UpdatedAt = &at
	return out, nil
}

func optional(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func clock(minute int) pgtype.Time {
	return pgtype.Time{Microseconds: int64(minute) * int64(time.Minute/time.Microsecond), Valid: true}
}

func minutes(t pgtype.Time) int {
	return int(t.Microseconds / int64(time.Minute/time.Microsecond))
}
