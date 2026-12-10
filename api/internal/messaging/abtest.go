package messaging

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/riverqueue/river"

	"github.com/Writ-HQ/writ/api/internal/audit"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/jobs"
	"github.com/Writ-HQ/writ/api/internal/messaging/messagingdb"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

// Subject tests (decision 0061). A mailing may test a second subject, B,
// against its own, A. When it is sent, two random groups of Share percent
// of its audience each get one, and the rest are held. When the wait
// ends, the higher click rate wins if clicks are counted (a tie goes to
// A); otherwise an owner or admin chooses, and A goes FallbackAfter the
// end if no one has. The rest then get the winner, each at most once.
//
// The groups are sent by a SendArgs job with Test set, which sends no one
// else and never finishes the mailing; the rest by an ordinary one,
// enqueued when the winner is chosen. A winner is chosen only once the
// groups are all sent, so the two never send at the same time.

// StatusTesting is a mailing whose test groups are sent, or being sent,
// while the rest wait for a winner.
const StatusTesting Status = "testing"

// Variants: A is the mailing's own subject, B the one tested against it.
const (
	VariantA = "a"
	VariantB = "b"
)

// How a winner was chosen.
const (
	WonByClicks   = "clicks"
	WonByChoice   = "chosen"
	WonByFallback = "fallback"
)

// Limits of a test.
const (
	// MinTestAudience is the fewest people a mailing with a test may go
	// to: fewer, and its groups are too small to tell anything.
	MinTestAudience = 1000
	MinTestWait     = 1
	MaxTestWait     = 24
	// FallbackAfter is how long after a test's end A goes to the rest,
	// when clicks are not counted and no one has chosen.
	FallbackAfter = 24 * time.Hour
	// testBusySnooze is how long the deciding job waits for groups still
	// being sent, and testBusyLimit how long after the end of the test it
	// keeps waiting. The groups' job gives up well before (marking whoever
	// it could not send failed), so past the limit something is wrong: the
	// job fails, and its last failure is reported.
	testBusySnooze = 10 * time.Minute
	testBusyLimit  = 2 * FallbackAfter
)

// TestShares are the shares of the audience a test group may have, in
// percent.
var TestShares = []int{10, 15, 20, 25}

// Errors of subject tests.
var (
	// ErrAudienceTooSmall means a mailing with a test would go to fewer
	// than MinTestAudience people.
	ErrAudienceTooSmall = errors.New("messaging: the audience is too small for a subject test")
	// ErrNotTesting means the mailing is not waiting for a winner.
	ErrNotTesting = errors.New("messaging: the mailing is not waiting for a winner")
	// ErrTestBusy means the test groups are still being sent.
	ErrTestBusy = errors.New("messaging: the test groups are still being sent")
)

// SubjectTest is a test of subject B. SubjectEN and SubjectFR are nil for
// a language the mailing is not written in.
type SubjectTest struct {
	SubjectEN, SubjectFR *string
	Share, WaitHours     int
}

// Winner is the subject the rest of a tested mailing get.
type Winner struct {
	Variant string
	How     string
	// ChosenBy is uuid.Nil unless How is WonByChoice.
	ChosenBy uuid.UUID
	ChosenAt time.Time
}

// validTest checks a test against the mailing's versions, which
// validDraft has already tidied, and tidies its subjects. A test is
// written in exactly the mailing's languages, and B differs from A.
func validTest(t *SubjectTest, en, fr *Content) error {
	if t == nil {
		return nil
	}
	if en == nil && fr == nil {
		return invalid("ab_test", "Write the mailing before adding a subject test.")
	}
	for _, l := range []struct {
		field   string
		subject **string
		version *Content
		name    string
	}{{"ab_test.subject_en", &t.SubjectEN, en, "English"}, {"ab_test.subject_fr", &t.SubjectFR, fr, "French"}} {
		if *l.subject == nil {
			if l.version != nil {
				return invalid(l.field, l.field+" is needed: the mailing is written in "+l.name+".")
			}
			continue
		}
		if l.version == nil {
			return invalid(l.field, l.field+" must be null: the mailing is not written in "+l.name+".")
		}
		s := strings.TrimSpace(**l.subject)
		if s == "" || utf8.RuneCountInString(s) > MaxSubjectRunes || hasControl(s) {
			return invalid(l.field, l.field+" must be 1 to 200 characters on one line.")
		}
		if s == l.version.Subject {
			return invalid(l.field, l.field+" must differ from the mailing's own subject.")
		}
		*l.subject = &s
	}
	shareOK := false
	for _, s := range TestShares {
		shareOK = shareOK || t.Share == s
	}
	if !shareOK {
		return invalid("ab_test.share", "ab_test.share must be 10, 15, 20 or 25.")
	}
	if t.WaitHours < MinTestWait || t.WaitHours > MaxTestWait {
		return invalid("ab_test.wait_hours", "ab_test.wait_hours must be 1 to 24.")
	}
	return nil
}

// testArgs returns a test's columns, all NULL for none.
func testArgs(t *SubjectTest) (en, fr *string, share, wait pgtype.Int2) {
	if t == nil {
		return nil, nil, pgtype.Int2{}, pgtype.Int2{}
	}
	return t.SubjectEN, t.SubjectFR, pgtype.Int2{Int16: int16(t.Share), Valid: true}, //nolint:gosec // 10 to 25
		pgtype.Int2{Int16: int16(t.WaitHours), Valid: true} //nolint:gosec // 1 to 24
}

// testGroupSize is how many people are in each of a test's groups.
func testGroupSize(count, share int) int { return count * share / 100 }

// startTest draws the groups of a mailing being sent with a test, and
// says when the test ends.
func startTest(ctx context.Context, tx pgx.Tx, mailing Mailing, count int) (time.Time, error) {
	if count < MinTestAudience {
		return time.Time{}, ErrAudienceTooSmall
	}
	group := testGroupSize(count, mailing.Test.Share)
	if err := messagingdb.New(tx).AssignTestGroups(ctx, messagingdb.AssignTestGroupsParams{
		MailingID: mailing.ID, GroupSize: int32(group), //nolint:gosec // bounded by the tenant's people
	}); err != nil {
		return time.Time{}, err
	}
	return time.Now().Add(time.Duration(mailing.Test.WaitHours) * time.Hour).UTC().Truncate(time.Microsecond), nil
}

// versionsFor returns the versions a recipient in a variant reads: A's
// are the mailing's own; B's have subject B.
func versionsFor(m Mailing, variant string) map[string]Content {
	out := versionsOf(m)
	if variant != VariantB || m.Test == nil {
		return out
	}
	for lang, subject := range map[string]*string{"en": m.Test.SubjectEN, "fr": m.Test.SubjectFR} {
		if v, ok := out[lang]; ok && subject != nil {
			v.Subject = *subject
			out[lang] = v
		}
	}
	return out
}

// ChooseWinner ends a mailing's subject test with the variant an owner or
// admin chose: the rest get it now.
func (s *Service) ChooseWinner(ctx context.Context, user auth.User, m tenants.Membership, id uuid.UUID, variant string) (Mailing, error) {
	if err := allowed(m, tenants.MailingSend); err != nil {
		return Mailing{}, err
	}
	if variant != VariantA && variant != VariantB {
		return Mailing{}, invalid("variant", "variant must be a or b.")
	}
	var out Mailing
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		row, err := messagingdb.New(tx).GetMailingForUpdate(ctx, id)
		if err != nil {
			return notFoundIfNoRows(err)
		}
		if row, err = chooseWinner(ctx, tx, s.inserter, m.Tenant.ID, row, variant, WonByChoice, user.ID); err != nil {
			return err
		}
		withStats, err := attachStats(ctx, tx, []messagingdb.Mailing{row})
		out = withStats[0]
		return err
	})
	return out, wrap("choosing a subject test's winner", err)
}

// chooseWinner sets a testing mailing's winner, queues the rest and
// enqueues the job that sends to them, as the person who sent the
// mailing. row is locked. chosenBy is uuid.Nil unless a person chose.
func chooseWinner(ctx context.Context, tx pgx.Tx, inserter jobs.Inserter, tenantID uuid.UUID, row messagingdb.Mailing,
	variant, how string, chosenBy uuid.UUID) (messagingdb.Mailing, error) {
	q := messagingdb.New(tx)
	if Status(row.Status) != StatusTesting || row.Winner != nil {
		return row, ErrNotTesting
	}
	busy, err := q.TestGroupsBusy(ctx, row.ID)
	if err != nil {
		return row, err
	}
	if busy {
		return row, ErrTestBusy
	}
	if row, err = q.ChooseWinner(ctx, messagingdb.ChooseWinnerParams{
		ID: row.ID, Winner: &variant, How: &how, ChosenBy: nullUUID(chosenBy),
	}); err != nil {
		return row, err
	}
	rest, err := q.ReleaseHeld(ctx, row.ID)
	if err != nil {
		return row, err
	}
	if err := audit.Record(ctx, tx, audit.Event{
		TenantID: tenantID, ActorUserID: chosenBy, Action: "mailing.winner_chosen", EntityType: "mailing",
		EntityID: row.ID, Metadata: map[string]any{"variant": variant, "how": how, "rest": rest},
	}); err != nil {
		return row, err
	}
	args := SendArgs{TenantID: tenantID, MailingID: row.ID, UserID: row.SentBy.UUID}
	if _, err := inserter.InsertTx(ctx, tx, args, nil); err != nil {
		return row, fmt.Errorf("enqueueing the rest of the mailing: %w", err)
	}
	return row, nil
}

// TestDecideArgs is the job that ends a subject test: at the test's end,
// and with Fallback, FallbackAfter it. It names the tenant, the mailing
// and the person who sent it.
type TestDecideArgs struct {
	TenantID  uuid.UUID `json:"tenant_id"`
	MailingID uuid.UUID `json:"mailing_id"`
	UserID    uuid.UUID `json:"user_id"`
	Fallback  bool      `json:"fallback,omitempty"`
}

// Kind is the job's name.
func (TestDecideArgs) Kind() string { return "mailing.test_decide" }

// InsertOpts allows several attempts, for a database that is briefly
// away; each checks the mailing again.
func (TestDecideArgs) InsertOpts() river.InsertOpts { return river.InsertOpts{MaxAttempts: 10} }

// TestDecideWorker ends subject tests.
type TestDecideWorker struct {
	river.WorkerDefaults[TestDecideArgs]
	DB DB
	// TrackClicks says whether clicks are counted (MAIL_TRACK_CLICKS,
	// decision 0044). Without them, the team chooses.
	TrackClicks bool
	// Inserter enqueues jobs. Nil uses the worker's own River client.
	Inserter jobs.Inserter
}

// Work chooses the winner by clicks, when they are counted, or leaves it
// to the team until the fallback, when A wins. A test whose groups are
// still being sent waits for them; one already decided, or cancelled, is
// left alone.
func (w *TestDecideWorker) Work(ctx context.Context, job *river.Job[TestDecideArgs]) error {
	a := job.Args
	inserter, err := jobInserter(ctx, w.Inserter)
	if err != nil {
		return err
	}
	var ends time.Time
	err = database.WithTenant(ctx, w.DB, a.TenantID, a.UserID, func(tx pgx.Tx) error {
		q := messagingdb.New(tx)
		row, err := q.GetMailingForUpdate(ctx, a.MailingID)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if Status(row.Status) != StatusTesting || row.Winner != nil || row.TestEndsAt == nil {
			return nil
		}
		ends = *row.TestEndsAt
		if a.Fallback {
			_, err := chooseWinner(ctx, tx, inserter, a.TenantID, row, VariantA, WonByFallback, uuid.Nil)
			return err
		}
		if !w.TrackClicks {
			next := a
			next.Fallback = true
			_, err := inserter.InsertTx(ctx, tx, next, &river.InsertOpts{ScheduledAt: row.TestEndsAt.Add(FallbackAfter)})
			return err
		}
		busy, err := q.TestGroupsBusy(ctx, row.ID)
		if err != nil || busy {
			return errors.Join(err, testBusy(busy))
		}
		stats, err := q.VariantStats(ctx, []uuid.UUID{row.ID})
		if err != nil {
			return err
		}
		_, err = chooseWinner(ctx, tx, inserter, a.TenantID, row, byClicks(stats), WonByClicks, uuid.Nil)
		return err
	})
	if errors.Is(err, ErrTestBusy) {
		if time.Since(ends) > testBusyLimit {
			return errTestStuck
		}
		return river.JobSnooze(testBusySnooze)
	}
	return err
}

// errTestStuck is the deciding job's error when a test's groups are still
// unsent testBusyLimit after its end.
var errTestStuck = errors.New("messaging: a subject test's groups are still unsent long after the test's end")

func testBusy(busy bool) error {
	if busy {
		return ErrTestBusy
	}
	return nil
}

// byClicks is the variant with the higher click rate among those sent
// it; a tie, including no clicks at all, goes to A.
func byClicks(stats []messagingdb.VariantStatsRow) string {
	var clicks, sent [2]int64
	for _, s := range stats {
		i := 0
		if s.Variant == VariantB {
			i = 1
		}
		clicks[i], sent[i] = int64(s.Clicked), int64(s.Sent)
	}
	if clicks[1]*sent[0] > clicks[0]*sent[1] {
		return VariantB
	}
	return VariantA
}

// jobInserter is inserter, or the River client running the job when it is
// nil.
func jobInserter(ctx context.Context, inserter jobs.Inserter) (jobs.Inserter, error) {
	if inserter != nil {
		return inserter, nil
	}
	client, err := river.ClientFromContextSafely[pgx.Tx](ctx)
	if err != nil {
		return nil, fmt.Errorf("messaging: no job client to enqueue with: %w", err)
	}
	return client, nil
}

// toSubjectTest and toWinner read a mailing's test from its row.
func toSubjectTest(row messagingdb.Mailing) *SubjectTest {
	if !row.TestShare.Valid || !row.TestWaitHours.Valid {
		return nil
	}
	return &SubjectTest{SubjectEN: row.TestSubjectEn, SubjectFR: row.TestSubjectFr,
		Share: int(row.TestShare.Int16), WaitHours: int(row.TestWaitHours.Int16)}
}

func toWinner(row messagingdb.Mailing) *Winner {
	if row.Winner == nil || row.WinnerHow == nil || row.WinnerChosenAt == nil {
		return nil
	}
	return &Winner{Variant: *row.Winner, How: *row.WinnerHow, ChosenBy: row.WinnerChosenBy.UUID, ChosenAt: *row.WinnerChosenAt}
}
