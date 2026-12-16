package e2e

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"

	"github.com/Writ-HQ/writ/api/internal/messaging"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

// ownMailbox stands in for package mailboxes: it answers each SendAs with
// the next of its answers and records who it was asked to send as.
type ownMailbox struct {
	mu      sync.Mutex
	answers []mailboxAnswer
	asked   []uuid.UUID
}

type mailboxAnswer struct {
	sent bool
	err  error
}

func (o *ownMailbox) SendAs(_ context.Context, _, userID uuid.UUID, _ messaging.Email) (bool, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.asked = append(o.asked, userID)
	a := o.answers[0]
	o.answers = o.answers[1:]
	return a.sent, a.err
}

// TestInvitationsFromTheInvitersMailbox: an invitation goes from the
// inviter's own mailbox when it takes it, and from Writ's address when it
// says to, or once it has failed ownMailboxTries times (decision 0086).
func TestInvitationsFromTheInvitersMailbox(t *testing.T) {
	api, tm := emailTeam(t)
	admin := tm.people["admin"]
	work := func(t *testing.T, id uuid.UUID, mailbox *ownMailbox, writ *outbox, attempt int) error {
		t.Helper()
		w := &messaging.InvitationWorker{DB: db.App, Mailboxes: mailbox, Mailer: messaging.Mailer{
			Sender: writ, From: "mail@example.test", APIURL: "https://api.example.test", WebURL: "https://app.example.test",
		}}
		return w.Work(t.Context(), &river.Job[tenants.InvitationEmailArgs]{
			JobRow: jobRow(attempt), Args: tenants.InvitationEmailArgs{TenantID: tm.tenant.Id, InvitationID: id},
		})
	}

	t.Run("sent from the mailbox", func(t *testing.T) {
		id := invite(t, api, admin, tm.tenant.Id, "from.mailbox@example.test", "staff").Invitation.Id
		mailbox, writ := &ownMailbox{answers: []mailboxAnswer{{sent: true}}}, &outbox{}
		if err := work(t, id, mailbox, writ, 1); err != nil {
			t.Fatal(err)
		}
		if len(mailbox.asked) != 1 || mailbox.asked[0] != admin.id {
			t.Errorf("asked to send as %v, want the inviter", mailbox.asked)
		}
		if len(writ.sent) != 0 {
			t.Error("Writ sent it too")
		}
		// Emailed: the job does nothing a second time.
		if err := work(t, id, &ownMailbox{}, writ, 2); err != nil || len(writ.sent) != 0 {
			t.Errorf("a second run: %v, %d sent", err, len(writ.sent))
		}
	})

	t.Run("from Writ when the mailbox says so", func(t *testing.T) {
		id := invite(t, api, admin, tm.tenant.Id, "from.writ@example.test", "staff").Invitation.Id
		mailbox, writ := &ownMailbox{answers: []mailboxAnswer{{sent: false}}}, &outbox{}
		if err := work(t, id, mailbox, writ, 1); err != nil {
			t.Fatal(err)
		}
		if got := writ.only(t, "from.writ@example.test"); got.From != "mail@example.test" {
			t.Errorf("From = %q, want Writ's address", got.From)
		}
	})

	t.Run("tried again, then from Writ", func(t *testing.T) {
		id := invite(t, api, admin, tm.tenant.Id, "unreachable@example.test", "staff").Invitation.Id
		failure := errors.New("the mail server did not answer")
		writ := &outbox{}
		for attempt := 1; attempt < 3; attempt++ {
			mailbox := &ownMailbox{answers: []mailboxAnswer{{err: failure}}}
			if err := work(t, id, mailbox, writ, attempt); !errors.Is(err, failure) {
				t.Fatalf("attempt %d: err = %v, want the mailbox's failure", attempt, err)
			}
			if len(writ.sent) != 0 {
				t.Fatalf("attempt %d: Writ sent it", attempt)
			}
		}
		mailbox := &ownMailbox{answers: []mailboxAnswer{{err: failure}}}
		if err := work(t, id, mailbox, writ, 3); err != nil {
			t.Fatalf("attempt 3: %v", err)
		}
		writ.only(t, "unreachable@example.test")
	})
}

// jobRow is a job on its attempt-th try.
func jobRow(attempt int) *rivertype.JobRow { return &rivertype.JobRow{Attempt: attempt} }
