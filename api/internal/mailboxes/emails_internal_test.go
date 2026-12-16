package mailboxes

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"

	"github.com/Writ-HQ/writ/api/internal/tenants"
)

// person adds a live person with the addresses, and returns their id.
func (w world) person(t *testing.T, addresses ...string) uuid.UUID {
	t.Helper()
	id := uuid.Must(uuid.NewV7())
	w.exec(t, "INSERT INTO people (id, tenant_id, first_name, last_name) VALUES ($1, $2, 'Riley', 'Example')", id, w.tenant)
	for i, a := range addresses {
		w.exec(t, "INSERT INTO person_emails (tenant_id, person_id, email, ordinal) VALUES ($1, $2, $3, $4)", w.tenant, id, a, i)
	}
	return id
}

// caseOf opens a case for the person, and returns its id.
func (w world) caseOf(t *testing.T, personID uuid.UUID) uuid.UUID {
	t.Helper()
	id := uuid.Must(uuid.NewV7())
	w.exec(t, `INSERT INTO cases (id, tenant_id, number, person_id, summary)
		VALUES ($1, $2, (SELECT coalesce(max(number), 0) + 1 FROM cases WHERE tenant_id = $2), $3, 'A pothole on the street')`, id, w.tenant, personID)
	return id
}

// emailJob is the last email job queued.
func (w world) emailJob(t *testing.T) EmailArgs {
	t.Helper()
	jobs := w.inserter.queued()
	for i := len(jobs) - 1; i >= 0; i-- {
		if a, ok := jobs[i].(EmailArgs); ok {
			return a
		}
	}
	t.Fatal("no email job queued")
	return EmailArgs{}
}

func (w world) emailRow(t *testing.T, id uuid.UUID) (status, failure, to, subject string, activity *uuid.UUID) {
	t.Helper()
	var f *string
	if err := db.Superuser.QueryRow(t.Context(),
		"SELECT status, failure, to_address, subject, activity_id FROM mailbox_emails WHERE id = $1", id,
	).Scan(&status, &f, &to, &subject, &activity); err != nil {
		t.Fatal(err)
	}
	if f != nil {
		failure = *f
	}
	return status, failure, to, subject, activity
}

func (w world) count(t *testing.T, sql string, args ...any) int {
	t.Helper()
	var n int
	if err := db.Superuser.QueryRow(t.Context(), sql, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

var hello = Write{To: "riley@example.test", Subject: "About your pothole", Text: "Hello Riley,\n\nThe city has it on its list."}

func TestSendEmailFromOwnMailbox(t *testing.T) {
	w := newWorld(t, tenants.RoleStaff)
	ctx := t.Context()
	w.connect(t)
	riley := w.person(t, "Riley@Example.test")
	caseID := w.caseOf(t, riley)

	in := hello
	in.CaseID = caseID
	e, err := w.service.SendEmail(ctx, w.user, w.member, riley, in)
	if err != nil {
		t.Fatalf("SendEmail: %v", err)
	}
	if e.Status != StatusQueued || e.To != "Riley@Example.test" || e.CaseID == nil || *e.CaseID != caseID {
		t.Fatalf("queued: %+v", e)
	}
	job := w.emailJob(t)
	if job.EmailID != e.ID || job.UserID != w.user.ID || job.TenantID != w.tenant {
		t.Fatalf("job: %+v", job)
	}
	before := len(w.server.received())
	if err := w.service.sendEmail(ctx, job, 1); err != nil {
		t.Fatalf("sending: %v", err)
	}
	got := w.server.received()
	if len(got) != before+1 {
		t.Fatalf("%d messages sent, want 1", len(got)-before)
	}
	last := got[len(got)-1]
	if last.from != "pat@example.test" || last.to != "Riley@Example.test" || !strings.Contains(last.data, "The city has it on its list.") {
		t.Errorf("the message: from %q to %q", last.from, last.to)
	}

	status, _, to, subject, activity := w.emailRow(t, e.ID)
	if status != StatusSent || to != "" || subject != "" || activity == nil {
		t.Fatalf("after sending: %s %q %q %v", status, to, subject, activity)
	}
	if n := w.count(t, `SELECT count(*) FROM activities WHERE id = $1 AND person_id = $2 AND kind = 'email'
		AND summary = 'About your pothole' AND details LIKE 'Hello Riley,%' AND recorded_by = $3`, *activity, riley, w.user.ID); n != 1 {
		t.Error("no email activity on the person's timeline")
	}
	if n := w.count(t, `SELECT count(*) FROM case_events WHERE case_id = $1 AND action = 'email_sent'
		AND changes->'activity_id'->>'to' = $2::text`, caseID, activity.String()); n != 1 {
		t.Error("no email_sent entry in the case's history")
	}
	if w.audited(t, "email.sent") != 1 {
		t.Error("email.sent not audited")
	}

	// Sent emails are on the timeline, not in the list of those not sent.
	pending, err := w.service.PendingEmails(ctx, w.user, w.member, riley)
	if err != nil || len(pending) != 0 {
		t.Errorf("pending after sending: %+v, %v", pending, err)
	}
	// A second try of the same job sends nothing.
	if err := w.service.sendEmail(ctx, job, 2); err != nil || len(w.server.received()) != before+1 {
		t.Errorf("a second try: %v, %d sent", err, len(w.server.received())-before)
	}
}

func TestSendEmailChecks(t *testing.T) {
	w := newWorld(t, tenants.RoleStaff)
	ctx := t.Context()
	riley := w.person(t, "riley@example.test")

	// No mailbox: never from Writ instead.
	if _, err := w.service.SendEmail(ctx, w.user, w.member, riley, hello); !errors.Is(err, ErrMailboxRequired) {
		t.Errorf("without a mailbox: %v", err)
	}
	mb := w.connect(t)

	var inv *InvalidError
	other := hello
	other.To = "someone.else@example.test"
	if _, err := w.service.SendEmail(ctx, w.user, w.member, riley, other); !errors.As(err, &inv) || inv.Field != "to" {
		t.Errorf("an address not theirs: %v", err)
	}
	sam := w.person(t, "sam@example.test")
	notTheirs := hello
	notTheirs.CaseID = w.caseOf(t, sam)
	if _, err := w.service.SendEmail(ctx, w.user, w.member, riley, notTheirs); !errors.As(err, &inv) || inv.Field != "case_id" {
		t.Errorf("someone else's case: %v", err)
	}
	for _, bad := range []Write{
		{To: hello.To, Subject: "", Text: "x"},
		{To: hello.To, Subject: "two\nlines", Text: "x"},
		{To: hello.To, Subject: strings.Repeat("s", MaxSubject+1), Text: "x"},
		{To: hello.To, Subject: "s", Text: "  "},
		{To: hello.To, Subject: "s", Text: strings.Repeat("t", MaxText+1)},
	} {
		if _, err := w.service.SendEmail(ctx, w.user, w.member, riley, bad); !errors.As(err, &inv) {
			t.Errorf("%q / %d characters: %v", bad.Subject, len(bad.Text), err)
		}
	}
	if _, err := w.service.SendEmail(ctx, w.user, w.member, uuid.Must(uuid.NewV7()), hello); !errors.Is(err, ErrNotFound) {
		t.Errorf("an unknown person: %v", err)
	}

	w.exec(t, "UPDATE mailboxes SET needs_reconnect_since = now() WHERE id = $1", mb.ID)
	if _, err := w.service.SendEmail(ctx, w.user, w.member, riley, hello); !errors.Is(err, ErrNeedsReconnect) {
		t.Errorf("a mailbox needing reconnecting: %v", err)
	}
	if n := w.count(t, "SELECT count(*) FROM mailbox_emails WHERE tenant_id = $1", w.tenant); n != 0 {
		t.Errorf("%d emails saved by refused requests", n)
	}
}

func TestWhoMaySendEmail(t *testing.T) {
	for _, tc := range []struct {
		role     tenants.Role
		may      bool
		mayCases bool
	}{
		{tenants.RoleOwner, true, true},
		{tenants.RoleAdmin, true, true},
		{tenants.RoleStaff, true, true},
		{tenants.RoleVolunteer, false, false},
	} {
		w := newWorld(t, tc.role)
		riley := w.person(t, "riley@example.test")
		_, err := w.service.SendEmail(t.Context(), w.user, w.member, riley, hello)
		if got := !errors.Is(err, ErrForbidden); got != tc.may {
			t.Errorf("%s: err = %v", tc.role, err)
		}
		_, err = w.service.PendingEmails(t.Context(), w.user, w.member, riley)
		if got := !errors.Is(err, ErrForbidden); got != tc.may {
			t.Errorf("%s reading: err = %v", tc.role, err)
		}
		in := hello
		in.CaseID = w.caseOf(t, riley)
		_, err = w.service.SendEmail(t.Context(), w.user, w.member, riley, in)
		if got := !errors.Is(err, ErrForbidden); got != tc.mayCases {
			t.Errorf("%s about a case: err = %v", tc.role, err)
		}
	}
}

func TestSendEmailDailyLimit(t *testing.T) {
	w := newWorld(t, tenants.RoleStaff)
	ctx := t.Context()
	mb := w.connect(t)
	riley := w.person(t, "riley@example.test")
	toronto := tenants.Tenant{TimeZone: "America/Toronto"}.Location()
	today := time.Now().In(toronto)
	tomorrow := time.Date(today.Year(), today.Month(), today.Day()+1, 0, 0, 0, 0, toronto)

	// Queued while under the limit, then the day fills before it goes.
	queued, err := w.service.SendEmail(ctx, w.user, w.member, riley, hello)
	if err != nil {
		t.Fatal(err)
	}
	job := w.emailJob(t)
	w.exec(t, "UPDATE mailboxes SET sent_day = $2, sent_count = $3 WHERE id = $1", mb.ID, today.Format(time.DateOnly), DailyLimit)
	before := len(w.server.received())
	err = w.service.sendEmail(ctx, job, 1)
	var snooze *river.JobSnoozeError
	if !errors.As(err, &snooze) {
		t.Fatalf("past the limit: err = %v, want a snooze", err)
	}
	if status, _, _, _, _ := w.emailRow(t, queued.ID); status != StatusWaiting {
		t.Errorf("status %s, want waiting", status)
	}
	if len(w.server.received()) != before {
		t.Error("sent past the day's limit")
	}

	// Written once the day is full: it waits from the start.
	e, err := w.service.SendEmail(ctx, w.user, w.member, riley, hello)
	if err != nil {
		t.Fatal(err)
	}
	if e.Status != StatusWaiting || e.SendAfter == nil || !e.SendAfter.Equal(tomorrow) {
		t.Errorf("written past the limit: %s, %v; want waiting until %v", e.Status, e.SendAfter, tomorrow)
	}
	pending, err := w.service.PendingEmails(ctx, w.user, w.member, riley)
	if err != nil || len(pending) != 2 {
		t.Errorf("pending: %d, %v", len(pending), err)
	}

	// The next day it goes.
	w.exec(t, "UPDATE mailboxes SET sent_day = $2::date - 1 WHERE id = $1", mb.ID, today.Format(time.DateOnly))
	if err := w.service.sendEmail(ctx, job, 2); err != nil {
		t.Fatalf("the next day: %v", err)
	}
	if status, _, _, _, _ := w.emailRow(t, queued.ID); status != StatusSent {
		t.Errorf("status %s, want sent", status)
	}
}

func TestSendEmailFailures(t *testing.T) {
	ctx := t.Context()

	t.Run("password refused: never from Writ", func(t *testing.T) {
		w := newWorld(t, tenants.RoleStaff)
		mb := w.connect(t)
		riley := w.person(t, "riley@example.test")
		e, err := w.service.SendEmail(ctx, w.user, w.member, riley, hello)
		if err != nil {
			t.Fatal(err)
		}
		w.server.set(func(s *standIn) { s.password = "changed" })
		if err := w.service.sendEmail(ctx, w.emailJob(t), 1); err != nil {
			t.Fatal(err)
		}
		if status, failure, _, _, _ := w.emailRow(t, e.ID); status != StatusFailed || failure != FailureNeedsReconnect {
			t.Errorf("%s %s, want failed mailbox_needs_reconnect", status, failure)
		}
		if n := w.count(t, "SELECT count(*) FROM mailboxes WHERE id = $1 AND needs_reconnect_since IS NOT NULL", mb.ID); n != 1 {
			t.Error("the mailbox is not marked as needing reconnecting")
		}
		if n := w.count(t, "SELECT count(*) FROM activities WHERE person_id = $1", riley); n != 0 {
			t.Error("a failed email is on the timeline")
		}
		var notice bool
		for _, j := range w.inserter.queued() {
			notice = notice || j.Kind() == "mailbox.reconnect_notice"
		}
		if !notice {
			t.Error("no notice queued to the mailbox's owner")
		}
	})

	t.Run("recipient refused", func(t *testing.T) {
		w := newWorld(t, tenants.RoleStaff)
		w.connect(t)
		riley := w.person(t, "riley@example.test")
		e, err := w.service.SendEmail(ctx, w.user, w.member, riley, hello)
		if err != nil {
			t.Fatal(err)
		}
		w.server.set(func(s *standIn) { s.refuseRcpt = true })
		if err := w.service.sendEmail(ctx, w.emailJob(t), 1); err != nil {
			t.Fatal(err)
		}
		if status, failure, to, _, _ := w.emailRow(t, e.ID); status != StatusFailed || failure != FailureRecipient || to == "" {
			t.Errorf("%s %s, want failed recipient_refused and the text kept", status, failure)
		}
		pending, err := w.service.PendingEmails(ctx, w.user, w.member, riley)
		if err != nil || len(pending) != 1 || pending[0].Failure == nil || *pending[0].Failure != FailureRecipient {
			t.Errorf("pending: %+v, %v", pending, err)
		}
	})

	t.Run("a failure that may pass is tried again, then fails", func(t *testing.T) {
		w := newWorld(t, tenants.RoleStaff)
		w.connect(t)
		riley := w.person(t, "riley@example.test")
		e, err := w.service.SendEmail(ctx, w.user, w.member, riley, hello)
		if err != nil {
			t.Fatal(err)
		}
		job := w.emailJob(t)
		w.server.set(func(s *standIn) { s.temporaryLogin = true })
		if err := w.service.sendEmail(ctx, job, 1); err == nil {
			t.Fatal("a temporary failure was not returned to be tried again")
		}
		if status, _, _, _, _ := w.emailRow(t, e.ID); status != StatusQueued {
			t.Errorf("after a try: %s, want queued", status)
		}
		if err := w.service.sendEmail(ctx, job, emailTries); err != nil {
			t.Fatal(err)
		}
		if status, failure, _, _, _ := w.emailRow(t, e.ID); status != StatusFailed || failure != FailureOther {
			t.Errorf("after the last try: %s %s", status, failure)
		}
	})

	t.Run("stopped while sending: never sent twice", func(t *testing.T) {
		w := newWorld(t, tenants.RoleStaff)
		w.connect(t)
		riley := w.person(t, "riley@example.test")
		e, err := w.service.SendEmail(ctx, w.user, w.member, riley, hello)
		if err != nil {
			t.Fatal(err)
		}
		w.exec(t, "UPDATE mailbox_emails SET status = 'sending' WHERE id = $1", e.ID)
		before := len(w.server.received())
		if err := w.service.sendEmail(ctx, w.emailJob(t), 2); err != nil {
			t.Fatal(err)
		}
		if status, failure, _, _, _ := w.emailRow(t, e.ID); status != StatusFailed || failure != FailureUncertain {
			t.Errorf("%s %s, want failed uncertain", status, failure)
		}
		if len(w.server.received()) != before {
			t.Error("sent again")
		}
	})

	t.Run("gone before it is sent", func(t *testing.T) {
		w := newWorld(t, tenants.RoleStaff)
		w.connect(t)
		riley := w.person(t, "riley@example.test")
		cases := []struct {
			name, failure string
			change        func(id uuid.UUID)
		}{
			{"address removed", FailureAddressGone, func(uuid.UUID) {
				w.exec(t, "UPDATE person_emails SET deleted_at = now() WHERE person_id = $1", riley)
			}},
			{"mailbox disconnected", FailureDisconnected, func(uuid.UUID) {
				if err := w.service.Disconnect(ctx, w.user, w.member); err != nil {
					t.Fatal(err)
				}
			}},
		}
		for _, c := range cases {
			w.exec(t, "UPDATE person_emails SET deleted_at = NULL WHERE person_id = $1", riley)
			e, err := w.service.SendEmail(ctx, w.user, w.member, riley, hello)
			if err != nil {
				t.Fatalf("%s: %v", c.name, err)
			}
			c.change(e.ID)
			if err := w.service.sendEmail(ctx, w.emailJob(t), 1); err != nil {
				t.Fatal(err)
			}
			if status, failure, _, _, _ := w.emailRow(t, e.ID); status != StatusFailed || failure != c.failure {
				t.Errorf("%s: %s %s", c.name, status, failure)
			}
		}
	})

	t.Run("read-only workspace", func(t *testing.T) {
		w := newWorld(t, tenants.RoleStaff)
		w.connect(t)
		riley := w.person(t, "riley@example.test")
		e, err := w.service.SendEmail(ctx, w.user, w.member, riley, hello)
		if err != nil {
			t.Fatal(err)
		}
		w.exec(t, "UPDATE tenants SET billing_status = 'trial', trial_ends_at = now() - interval '1 day' WHERE id = $1", w.tenant)
		before := len(w.server.received())
		if err := w.service.sendEmail(ctx, w.emailJob(t), 1); err != nil {
			t.Fatal(err)
		}
		if status, failure, _, _, _ := w.emailRow(t, e.ID); status != StatusFailed || failure != FailureReadOnly {
			t.Errorf("%s %s", status, failure)
		}
		if len(w.server.received()) != before {
			t.Error("a read-only workspace sent an email")
		}
	})
}

func TestEmailsMergedAndPurged(t *testing.T) {
	w := newWorld(t, tenants.RoleStaff)
	ctx := t.Context()
	w.connect(t)
	riley := w.person(t, "riley@example.test")
	e, err := w.service.SendEmail(ctx, w.user, w.member, riley, hello)
	if err != nil {
		t.Fatal(err)
	}
	other := w.person(t, "riley.two@example.test")
	inTx := func(fn func(tx pgx.Tx)) {
		t.Helper()
		tx, err := db.Superuser.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		fn(tx)
		if err := tx.Commit(ctx); err != nil {
			t.Fatal(err)
		}
	}
	inTx(func(tx pgx.Tx) {
		if err := MovePersonEmails(ctx, tx, uuid.Nil, riley, other); err != nil {
			t.Fatal(err)
		}
	})
	if n := w.count(t, "SELECT count(*) FROM mailbox_emails WHERE id = $1 AND person_id = $2", e.ID, other); n != 1 {
		t.Error("the email did not move with the merge")
	}
	// Kept while it has not gone, then purged 30 days after it failed.
	inTx(func(tx pgx.Tx) {
		if n, err := PurgeFinishedEmails(ctx, tx, time.Now()); err != nil || n != 0 {
			t.Errorf("the retention purge took an email not finished: %d, %v", n, err)
		}
	})
	w.exec(t, "UPDATE mailbox_emails SET status = 'failed', failure = 'failed', finished_at = now() - interval '31 days' WHERE id = $1", e.ID)
	inTx(func(tx pgx.Tx) {
		if n, err := PurgeFinishedEmails(ctx, tx, time.Now()); err != nil || n != 1 {
			t.Errorf("the retention purge: %d, %v", n, err)
		}
	})
	// Erasing a person takes their emails.
	e2, err := w.service.SendEmail(ctx, w.user, w.member, riley, hello)
	if err != nil {
		t.Fatal(err)
	}
	inTx(func(tx pgx.Tx) {
		if n, err := PurgeEmailsOf(ctx, tx, []uuid.UUID{riley}); err != nil || n != 1 {
			t.Errorf("erasing: %d, %v", n, err)
		}
	})
	if n := w.count(t, "SELECT count(*) FROM mailbox_emails WHERE id = $1", e2.ID); n != 0 {
		t.Error("the erased person's email is kept")
	}
}
