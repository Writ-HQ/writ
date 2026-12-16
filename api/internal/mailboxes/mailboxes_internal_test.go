package mailboxes

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"flag"
	"io"
	"log/slog"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"

	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/auth/authdb"
	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/database/dbtest"
	"github.com/Writ-HQ/writ/api/internal/messaging"
	"github.com/Writ-HQ/writ/api/internal/tenants"
	"github.com/Writ-HQ/writ/api/internal/tenants/tenantsdb"
)

var db *dbtest.DB

// TestMain starts PostgreSQL for the tests that need it; with -short they
// skip, and the tests of the SMTP client still run.
func TestMain(m *testing.M) {
	flag.Parse()
	if testing.Short() {
		os.Exit(m.Run())
	}
	os.Exit(dbtest.Run(m, &db))
}

func needDB(t *testing.T) {
	t.Helper()
	if db == nil {
		t.Skip("needs the database (not in -short mode)")
	}
}

// inserter records the jobs queued.
type inserter struct {
	mu   sync.Mutex
	jobs []river.JobArgs
}

func (i *inserter) InsertTx(_ context.Context, _ pgx.Tx, args river.JobArgs, _ *river.InsertOpts) (*rivertype.JobInsertResult, error) {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.jobs = append(i.jobs, args)
	return &rivertype.JobInsertResult{}, nil
}

func (i *inserter) queued() []river.JobArgs {
	i.mu.Lock()
	defer i.mu.Unlock()
	return append([]river.JobArgs(nil), i.jobs...)
}

type world struct {
	tenant   uuid.UUID
	user     auth.User
	member   tenants.Membership
	service  *Service
	inserter *inserter
	server   *standIn
}

func suffix() string {
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// newWorld makes a workspace with one member of role, a stand-in mail
// server on STARTTLS and a Service that sends through it.
func newWorld(t *testing.T, role tenants.Role) world {
	t.Helper()
	needDB(t)
	ctx := t.Context()
	s := suffix()
	row, err := authdb.New(db.App).ProvisionUser(ctx, authdb.ProvisionUserParams{
		ExternalAuthID: "idp|" + s, Email: new(s + "@example.test"), DisplayName: "Test Person " + s, Locale: "en",
	})
	if err != nil {
		t.Fatal(err)
	}
	tenantID := uuid.Must(uuid.NewV7())
	var memberID uuid.UUID
	err = database.WithTenant(ctx, db.App, tenantID, row.ID, func(tx pgx.Tx) error {
		q := tenantsdb.New(tx)
		if _, err := q.CreateTenant(ctx, tenantsdb.CreateTenantParams{
			ID: tenantID, Name: "Example Office " + s, Slug: "example-" + s, Kind: "office", DefaultLocale: "en",
			BillingStatus: "comped", TimeZone: "America/Toronto",
		}); err != nil {
			return err
		}
		m, err := q.CreateMembership(ctx, tenantsdb.CreateMembershipParams{TenantID: tenantID, UserID: row.ID, Role: string(role), Status: "active"})
		memberID = m.ID
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	server, dialer := startStandIn(t, false, nil)
	sealer, err := NewSealer(make([]byte, KeySize))
	if err != nil {
		t.Fatal(err)
	}
	ins := &inserter{}
	svc := NewService(db.App, ins, sealer, true, slog.New(slog.NewTextHandler(io.Discard, nil)))
	svc.dialer = dialer
	return world{
		tenant: tenantID, user: auth.User{ID: row.ID}, member: tenants.Membership{Tenant: tenants.Tenant{ID: tenantID}, MemberID: memberID, Role: role},
		service: svc, inserter: ins, server: server,
	}
}

func (w world) connect(t *testing.T) Mailbox {
	t.Helper()
	mb, err := w.service.Connect(t.Context(), w.user, w.member, Connect{
		Address: "pat@example.test", DisplayName: "Pat Example", Host: testHost, Port: PortStartTLS,
		Username: w.server.config().username, Password: w.server.config().password,
	})
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}
	return mb
}

func (w world) exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	if _, err := db.Superuser.Exec(t.Context(), sql, args...); err != nil {
		t.Fatal(err)
	}
}

func (w world) audited(t *testing.T, action string) int {
	t.Helper()
	var n int
	if err := db.Superuser.QueryRow(t.Context(), "SELECT count(*) FROM audit_log WHERE tenant_id = $1 AND action = $2", w.tenant, action).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

var invitation = messaging.Email{
	From: "writ@example.test", FromName: "Writ", ReplyTo: "office@example.test", To: "sam@example.test",
	Subject: "Join Example Office on Writ", Text: "Hello.", HTML: "<p>Hello.</p>",
	Tags: map[string]string{"tenant": "x"},
}

func TestConnectTestsThenSaves(t *testing.T) {
	w := newWorld(t, tenants.RoleStaff)
	ctx := t.Context()

	// A failed test saves nothing and names the step.
	_, err := w.service.Connect(ctx, w.user, w.member, Connect{
		Address: "pat@example.test", DisplayName: "Pat", Host: testHost, Port: PortStartTLS, Username: w.server.config().username, Password: "wrong",
	})
	var se *SendError
	if !errors.As(err, &se) || se.Step != StepSignIn {
		t.Fatalf("the wrong password: err = %v, want sign_in_refused", err)
	}
	if mb, err := w.service.Get(ctx, w.user, w.member); err != nil || mb != nil {
		t.Fatalf("after a failed test: %+v, %v", mb, err)
	}

	mb := w.connect(t)
	if got := w.server.received(); len(got) != 1 || got[0].to != "pat@example.test" || !strings.Contains(got[0].data, "Writ signed in to this mailbox") {
		t.Errorf("the test email: %+v", got)
	}
	got, err := w.service.Get(ctx, w.user, w.member)
	if err != nil || got == nil || got.ID != mb.ID || got.Host != testHost || got.Port != PortStartTLS || got.NeedsReconnectSince != nil {
		t.Errorf("Get = %+v, %v", got, err)
	}
	var sealed []byte
	if err := db.Superuser.QueryRow(ctx, "SELECT password_sealed FROM mailboxes WHERE id = $1", mb.ID).Scan(&sealed); err != nil {
		t.Fatal(err)
	}
	if len(sealed) == 0 || strings.Contains(string(sealed), w.server.config().password) {
		t.Error("the password is not sealed")
	}

	// Connecting again replaces it.
	again := w.connect(t)
	if again.ID == mb.ID {
		t.Error("connecting again kept the same mailbox")
	}
	var live, blanked int
	if err := db.Superuser.QueryRow(ctx,
		"SELECT count(*) FILTER (WHERE deleted_at IS NULL), count(*) FILTER (WHERE deleted_at IS NOT NULL AND password_sealed IS NULL) FROM mailboxes WHERE tenant_id = $1",
		w.tenant).Scan(&live, &blanked); err != nil {
		t.Fatal(err)
	}
	if live != 1 || blanked != 1 {
		t.Errorf("after replacing: %d live, %d disconnected without a password; want 1 and 1", live, blanked)
	}
	if n := w.audited(t, "mailbox.connected"); n != 2 {
		t.Errorf("%d mailbox.connected events, want 2", n)
	}

	if err := w.service.Disconnect(ctx, w.user, w.member); err != nil {
		t.Fatal(err)
	}
	if mb, err := w.service.Get(ctx, w.user, w.member); err != nil || mb != nil {
		t.Errorf("after disconnecting: %+v, %v", mb, err)
	}
	if err := w.service.Disconnect(ctx, w.user, w.member); err != nil {
		t.Errorf("disconnecting with none: %v", err)
	}
	if n := w.audited(t, "mailbox.disconnected"); n != 1 {
		t.Errorf("%d mailbox.disconnected events, want 1", n)
	}
}

func TestWhoMayConnect(t *testing.T) {
	w := newWorld(t, tenants.RoleVolunteer)
	ctx := t.Context()
	if _, err := w.service.Get(ctx, w.user, w.member); !errors.Is(err, ErrForbidden) {
		t.Errorf("a volunteer reading: %v", err)
	}
	if _, err := w.service.Connect(ctx, w.user, w.member, Connect{}); !errors.Is(err, ErrForbidden) {
		t.Errorf("a volunteer connecting: %v", err)
	}
	if err := w.service.Disconnect(ctx, w.user, w.member); !errors.Is(err, ErrForbidden) {
		t.Errorf("a volunteer disconnecting: %v", err)
	}
	staff := newWorld(t, tenants.RoleStaff)
	staff.service.sealer = nil
	if staff.service.Available() {
		t.Error("available without a key")
	}
	if _, err := staff.service.Connect(ctx, staff.user, staff.member, Connect{}); !errors.Is(err, ErrNotConfigured) {
		t.Errorf("connecting without a key: %v", err)
	}
	if sent, err := staff.service.SendAs(ctx, staff.tenant, staff.user.ID, invitation); sent || err != nil {
		t.Errorf("sending without a key: %v, %v", sent, err)
	}
}

func TestSendAs(t *testing.T) {
	w := newWorld(t, tenants.RoleStaff)
	ctx := t.Context()
	if sent, err := w.service.SendAs(ctx, w.tenant, w.user.ID, invitation); sent || err != nil {
		t.Fatalf("with no mailbox: %v, %v", sent, err)
	}
	mb := w.connect(t)
	before := len(w.server.received())
	sent, err := w.service.SendAs(ctx, w.tenant, w.user.ID, invitation)
	if !sent || err != nil {
		t.Fatalf("SendAs = %v, %v", sent, err)
	}
	got := w.server.received()[before:]
	if len(got) != 1 || got[0].from != "pat@example.test" || got[0].to != "sam@example.test" ||
		!strings.Contains(got[0].data, `From: "Pat Example" <pat@example.test>`) || strings.Contains(got[0].data, "Reply-To") ||
		strings.Contains(got[0].data, "writ@example.test") {
		t.Errorf("the server received %+v", got)
	}
	var count int
	var lastUsed *time.Time
	if err := db.Superuser.QueryRow(ctx, "SELECT sent_count, last_used_at FROM mailboxes WHERE id = $1", mb.ID).Scan(&count, &lastUsed); err != nil {
		t.Fatal(err)
	}
	if count != 1 || lastUsed == nil {
		t.Errorf("sent_count = %d, last_used_at = %v", count, lastUsed)
	}

	// Another person's mailbox is never used for someone else.
	if sent, err := w.service.SendAs(ctx, w.tenant, uuid.New(), invitation); sent || err != nil {
		t.Errorf("sending as someone with no mailbox: %v, %v", sent, err)
	}

	// A failure that may pass is returned, and the send is given back.
	w.server.set(func(s *standIn) { s.hang = true })
	w.service.dialer.Timeout = 300 * time.Millisecond
	if sent, err := w.service.SendAs(ctx, w.tenant, w.user.ID, invitation); sent || err == nil {
		t.Errorf("a server not answering: %v, %v", sent, err)
	}
	if err := db.Superuser.QueryRow(ctx, "SELECT sent_count FROM mailboxes WHERE id = $1", mb.ID).Scan(&count); err != nil || count != 1 {
		t.Errorf("after a failure, sent_count = %d (%v), want 1", count, err)
	}
	w.server.set(func(s *standIn) { s.hang = false })

	// A recipient refused goes from Writ instead.
	w.server.set(func(s *standIn) { s.refuseRcpt = true })
	if sent, err := w.service.SendAs(ctx, w.tenant, w.user.ID, invitation); sent || err != nil {
		t.Errorf("a recipient refused: %v, %v", sent, err)
	}
	w.server.set(func(s *standIn) { s.refuseRcpt = false })
}

func TestSendAsDailyLimit(t *testing.T) {
	w := newWorld(t, tenants.RoleStaff)
	ctx := t.Context()
	mb := w.connect(t)
	today := time.Now().In(tenants.Tenant{TimeZone: "America/Toronto"}.Location()).Format(time.DateOnly)
	w.exec(t, "UPDATE mailboxes SET sent_day = $2, sent_count = $3 WHERE id = $1", mb.ID, today, DailyLimit)
	before := len(w.server.received())
	if sent, err := w.service.SendAs(ctx, w.tenant, w.user.ID, invitation); sent || err != nil {
		t.Errorf("past the day's limit: %v, %v", sent, err)
	}
	// A count from another day does not hold it back.
	w.exec(t, "UPDATE mailboxes SET sent_day = $2::date - 1 WHERE id = $1", mb.ID, today)
	if sent, err := w.service.SendAs(ctx, w.tenant, w.user.ID, invitation); !sent || err != nil {
		t.Errorf("a new day: %v, %v", sent, err)
	}
	if n := len(w.server.received()) - before; n != 1 {
		t.Errorf("%d messages sent, want 1", n)
	}
}

func TestSendAsReadOnlyWorkspace(t *testing.T) {
	w := newWorld(t, tenants.RoleStaff)
	w.connect(t)
	w.exec(t, "UPDATE tenants SET billing_status = 'trial', trial_ends_at = now() - interval '1 day' WHERE id = $1", w.tenant)
	before := len(w.server.received())
	if sent, err := w.service.SendAs(t.Context(), w.tenant, w.user.ID, invitation); sent || err != nil {
		t.Errorf("in a read-only workspace: %v, %v", sent, err)
	}
	if len(w.server.received()) != before {
		t.Error("a read-only workspace sent from a mailbox")
	}
}

func TestSendAsPasswordRefused(t *testing.T) {
	w := newWorld(t, tenants.RoleStaff)
	ctx := t.Context()
	mb := w.connect(t)
	w.server.set(func(s *standIn) { s.password = "changed-at-the-provider" })
	if sent, err := w.service.SendAs(ctx, w.tenant, w.user.ID, invitation); sent || err != nil {
		t.Fatalf("a refused password: %v, %v; want Writ to send instead", sent, err)
	}
	got, err := w.service.Get(ctx, w.user, w.member)
	if err != nil || got == nil || got.NeedsReconnectSince == nil {
		t.Fatalf("after a refused password: %+v, %v", got, err)
	}
	jobs := w.inserter.queued()
	if len(jobs) != 1 {
		t.Fatalf("queued %v, want the notice", jobs)
	}
	if n, ok := jobs[0].(messaging.MailboxNoticeArgs); !ok || n.MailboxID != mb.ID || n.UserID != w.user.ID || n.TenantID != w.tenant {
		t.Errorf("queued %+v", jobs[0])
	}
	if n := w.audited(t, "mailbox.needs_reconnect"); n != 1 {
		t.Errorf("%d mailbox.needs_reconnect events, want 1", n)
	}
	// Until it is connected again, nothing more is tried.
	before := len(w.server.received())
	if sent, err := w.service.SendAs(ctx, w.tenant, w.user.ID, invitation); sent || err != nil {
		t.Errorf("a mailbox needing reconnecting: %v, %v", sent, err)
	}
	if len(w.inserter.queued()) != 1 || len(w.server.received()) != before {
		t.Error("a mailbox needing reconnecting was tried again")
	}
	// Connecting again makes it work.
	w.connect(t)
	if sent, err := w.service.SendAs(ctx, w.tenant, w.user.ID, invitation); !sent || err != nil {
		t.Errorf("after connecting again: %v, %v", sent, err)
	}
}

func TestDisconnectMemberAndPurge(t *testing.T) {
	w := newWorld(t, tenants.RoleStaff)
	ctx := t.Context()
	mb := w.connect(t)
	err := database.WithTenant(ctx, db.App, w.tenant, w.user.ID, func(tx pgx.Tx) error {
		return DisconnectMember(ctx, tx, w.user.ID)
	})
	if err != nil {
		t.Fatal(err)
	}
	if got, err := w.service.Get(ctx, w.user, w.member); err != nil || got != nil {
		t.Errorf("after leaving: %+v, %v", got, err)
	}
	var reason string
	if err := db.Superuser.QueryRow(ctx, "SELECT metadata->>'reason' FROM audit_log WHERE tenant_id = $1 AND action = 'mailbox.disconnected'", w.tenant).Scan(&reason); err != nil || reason != "left_workspace" {
		t.Errorf("audited reason = %q (%v)", reason, err)
	}

	purge := func() int64 {
		var n int64
		if err := database.WithPurge(ctx, db.Owner, w.tenant, func(tx pgx.Tx) error {
			var err error
			n, err = Purge(ctx, tx, time.Now())
			return err
		}); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if n := purge(); n != 0 {
		t.Errorf("purged %d mailboxes disconnected just now", n)
	}
	w.exec(t, "UPDATE mailboxes SET deleted_at = now() - interval '31 days' WHERE id = $1", mb.ID)
	if n := purge(); n != 1 {
		t.Errorf("purged %d, want the one disconnected 31 days ago", n)
	}
}
