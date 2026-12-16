// Package mailboxes lets each owner, admin and staff member connect the
// mailbox they already use, with any provider, and have Writ send their
// invitations from it (decision 0086). Writ signs in to the mailbox's
// SMTP server with the password, which is sealed with MAILBOX_SECRET_KEY
// and never returned, shown again or logged.
//
// Nobody connects, sees or sends from another person's mailbox, owners
// included, and a mailbox belongs to one workspace: a person in two
// connects in each.
package mailboxes

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/mail"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/audit"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/jobs"
	"github.com/Writ-HQ/writ/api/internal/mailboxes/mailboxesdb"
	"github.com/Writ-HQ/writ/api/internal/messaging"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

const (
	// DailyLimit is how many emails a mailbox sends a day, on the
	// workspace's clock: well under providers' own limits.
	DailyLimit = 200
	// Kept is how long a disconnected mailbox's row is kept, without its
	// password, before the purge removes it.
	Kept = 30 * 24 * time.Hour

	maxAddress  = 254
	maxName     = 100
	maxHost     = 253
	maxUsername = 254
	maxPassword = 1000
)

var (
	// ErrForbidden means the caller's role may not have a mailbox.
	ErrForbidden = errors.New("mailboxes: not allowed")
	// ErrNotConfigured means this server has no MAILBOX_SECRET_KEY.
	ErrNotConfigured = errors.New("mailboxes: MAILBOX_SECRET_KEY is not set")
)

// InvalidError is a field the request got wrong.
type InvalidError struct {
	Field    string
	Required bool
	Message  string
}

func (e *InvalidError) Error() string { return "mailboxes: " + e.Message }

// Mailbox is a connected mailbox, never with its password.
type Mailbox struct {
	ID                  uuid.UUID
	Address             string
	DisplayName         string
	Host                string
	Port                int
	Username            string
	NeedsReconnectSince *time.Time
	VerifiedAt          time.Time
	LastUsedAt          *time.Time
	CreatedAt           time.Time
	UpdatedAt           time.Time
}

// Connect is what a mailbox is connected with.
type Connect struct {
	Address     string
	DisplayName string
	Host        string
	Port        int
	Username    string
	Password    string
}

// DB is the application pool.
type DB interface {
	database.Beginner
}

// Service connects mailboxes and sends from them.
type Service struct {
	db       DB
	inserter jobs.Inserter
	sealer   *Sealer
	dialer   Dialer
	logger   *slog.Logger
	now      func() time.Time
}

// NewService returns a Service. sealer may be nil: then mailboxes cannot
// be connected (ErrNotConfigured) and nothing is sent from them.
// allowPrivate lets mail servers on private networks be used, for local
// development only.
func NewService(db DB, inserter jobs.Inserter, sealer *Sealer, allowPrivate bool, logger *slog.Logger) *Service {
	return &Service{db: db, inserter: inserter, sealer: sealer, dialer: Dialer{AllowPrivate: allowPrivate}, logger: logger, now: time.Now}
}

// Available reports whether mailboxes can be connected on this server.
func (s *Service) Available() bool { return s.sealer != nil }

// Get returns the caller's live mailbox in the workspace, or nil.
func (s *Service) Get(ctx context.Context, user auth.User, m tenants.Membership) (*Mailbox, error) {
	if !m.Role.Can(tenants.MailboxManageOwn) {
		return nil, ErrForbidden
	}
	var out *Mailbox
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		row, err := mailboxesdb.New(tx).GetMailbox(ctx, user.ID)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		mb := fromRow(row)
		out = &mb
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("mailboxes: reading a mailbox: %w", err)
	}
	return out, nil
}

// Connect tests the mailbox by signing in and sending a test email to its
// own address, and only if that works saves it, replacing any the caller
// had. A failed test is a *SendError naming the step.
func (s *Service) Connect(ctx context.Context, user auth.User, m tenants.Membership, in Connect) (Mailbox, error) {
	if !m.Role.Can(tenants.MailboxManageOwn) {
		return Mailbox{}, ErrForbidden
	}
	if s.sealer == nil {
		return Mailbox{}, ErrNotConfigured
	}
	in, err := valid(in)
	if err != nil {
		return Mailbox{}, err
	}
	test := testEmail(in)
	raw, err := test.Bytes(s.now())
	if err != nil {
		return Mailbox{}, &InvalidError{Field: "address", Message: "address must be an email address."}
	}
	if err := s.dialer.Send(ctx, Server{Host: in.Host, Port: in.Port, Username: in.Username, Password: in.Password}, in.Address, in.Address, raw); err != nil {
		var se *SendError
		if errors.As(err, &se) {
			s.logger.InfoContext(ctx, "a mailbox's test failed", "step", string(se.Step))
		}
		return Mailbox{}, err
	}
	id, err := uuid.NewV7()
	if err != nil {
		return Mailbox{}, err
	}
	sealed, err := s.sealer.Seal(in.Password, m.Tenant.ID, id)
	if err != nil {
		return Mailbox{}, err
	}
	var out Mailbox
	err = database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := mailboxesdb.New(tx)
		if err := q.LockMailbox(ctx, user.ID); err != nil {
			return err
		}
		replaced := true
		if _, err := q.DisconnectMailbox(ctx, user.ID); errors.Is(err, pgx.ErrNoRows) {
			replaced = false
		} else if err != nil {
			return err
		}
		row, err := q.CreateMailbox(ctx, mailboxesdb.CreateMailboxParams{
			ID: id, UserID: user.ID, Address: in.Address, DisplayName: in.DisplayName, Host: in.Host,
			Port: int32(in.Port), Username: in.Username, PasswordSealed: sealed, VerifiedAt: s.now().UTC(), //nolint:gosec // 465 or 587
		})
		if err != nil {
			return err
		}
		if err := audit.Record(ctx, tx, audit.Event{
			TenantID: m.Tenant.ID, ActorUserID: user.ID, Action: "mailbox.connected", EntityType: "mailbox", EntityID: id,
			Metadata: map[string]any{"replaced": replaced, "port": in.Port},
		}); err != nil {
			return err
		}
		out = fromRow(row)
		return nil
	})
	if err != nil {
		return Mailbox{}, fmt.Errorf("mailboxes: saving a mailbox: %w", err)
	}
	return out, nil
}

// Disconnect forgets the caller's mailbox in the workspace, if they have
// one.
func (s *Service) Disconnect(ctx context.Context, user auth.User, m tenants.Membership) error {
	if !m.Role.Can(tenants.MailboxManageOwn) {
		return ErrForbidden
	}
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		return disconnect(ctx, tx, m.Tenant.ID, user.ID, user.ID, "disconnected")
	})
	if err != nil {
		return fmt.Errorf("mailboxes: disconnecting a mailbox: %w", err)
	}
	return nil
}

// DisconnectMember disconnects the mailbox of a member who leaves or is
// removed, or whose account is closed, inside that change's transaction
// (a tenants.OnMemberRemoved hook).
func DisconnectMember(ctx context.Context, tx pgx.Tx, userID uuid.UUID) error {
	tenantID, err := mailboxesdb.New(tx).CurrentTenant(ctx)
	if err != nil {
		return err
	}
	return disconnect(ctx, tx, tenantID, uuid.Nil, userID, "left_workspace")
}

func disconnect(ctx context.Context, tx pgx.Tx, tenantID, actor, userID uuid.UUID, reason string) error {
	id, err := mailboxesdb.New(tx).DisconnectMailbox(ctx, userID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	return audit.Record(ctx, tx, audit.Event{
		TenantID: tenantID, ActorUserID: actor, Action: "mailbox.disconnected", EntityType: "mailbox", EntityID: id,
		Metadata: map[string]any{"reason": reason},
	})
}

// SendAs sends e from userID's mailbox in tenantID (messaging.OwnMailboxes).
// It does nothing, and says to send from Writ instead, when there is no
// key, no working mailbox, the day's DailyLimit is reached, or the
// workspace is read-only. A password the provider refuses marks the
// mailbox as needing reconnecting, records it, queues the notice to its
// owner, and says to send from Writ. A recipient or sender refused also
// says to send from Writ: the message may still reach them that way.
// Anything else is returned, to be tried again.
func (s *Service) SendAs(ctx context.Context, tenantID, userID uuid.UUID, e messaging.Email) (bool, error) {
	if s.sealer == nil {
		return false, nil
	}
	var (
		row      mailboxesdb.Mailbox
		day      time.Time
		password string
		ok       bool
	)
	err := database.WithSystem(ctx, s.db, tenantID, func(tx pgx.Tx) error {
		readOnly, err := tenants.ReadOnlyNow(ctx, tx, s.now())
		if err != nil || readOnly {
			return err
		}
		if day, err = tenants.TodayOf(ctx, tx, s.now()); err != nil {
			return err
		}
		q := mailboxesdb.New(tx)
		mb, err := q.GetMailbox(ctx, userID)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		row, err = q.TakeSend(ctx, mailboxesdb.TakeSendParams{ID: mb.ID, Day: day, DailyLimit: DailyLimit})
		if errors.Is(err, pgx.ErrNoRows) {
			return nil // not working, or the day's limit is reached
		}
		if err != nil {
			return err
		}
		if password, err = s.sealer.Open(row.PasswordSealed, tenantID, row.ID); err != nil {
			return err
		}
		ok = true
		return nil
	})
	if err != nil {
		return false, fmt.Errorf("mailboxes: preparing to send: %w", err)
	}
	if !ok {
		return false, nil
	}
	e.From, e.FromName, e.ReplyTo, e.Unsubscribe, e.Tags = row.Address, row.DisplayName, "", "", nil
	raw, err := e.Bytes(s.now())
	if err != nil {
		s.giveBack(ctx, tenantID, row.ID, day)
		return false, err
	}
	sendErr := s.dialer.Send(ctx, Server{Host: row.Host, Port: int(row.Port), Username: row.Username, Password: password}, row.Address, e.To, raw)
	if sendErr == nil {
		return true, nil
	}
	s.giveBack(ctx, tenantID, row.ID, day)
	var se *SendError
	if !errors.As(sendErr, &se) {
		return false, sendErr
	}
	s.logger.InfoContext(ctx, "sending from a mailbox failed", "mailbox_id", row.ID, "step", string(se.Step))
	switch se.Step {
	case StepSignIn:
		if err := s.needsReconnect(ctx, tenantID, userID, row.ID); err != nil {
			return false, err
		}
		return false, nil
	case StepSender, StepRecipient:
		return false, nil
	default:
		return false, sendErr
	}
}

// giveBack returns a send counted for a message that did not go.
func (s *Service) giveBack(ctx context.Context, tenantID, mailboxID uuid.UUID, day time.Time) {
	bg := context.WithoutCancel(ctx)
	err := database.WithSystem(bg, s.db, tenantID, func(tx pgx.Tx) error {
		return mailboxesdb.New(tx).GiveSendBack(bg, mailboxesdb.GiveSendBackParams{ID: mailboxID, Day: day})
	})
	if err != nil {
		s.logger.WarnContext(ctx, "could not give back a mailbox's send", "mailbox_id", mailboxID, "error", err)
	}
}

// needsReconnect marks the mailbox, records it and queues the notice to
// its owner, the first time only.
func (s *Service) needsReconnect(ctx context.Context, tenantID, userID, mailboxID uuid.UUID) error {
	bg := context.WithoutCancel(ctx)
	err := database.WithSystem(bg, s.db, tenantID, func(tx pgx.Tx) error {
		_, err := mailboxesdb.New(tx).MarkNeedsReconnect(bg, mailboxID)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if err := audit.Record(bg, tx, audit.Event{
			TenantID: tenantID, Action: "mailbox.needs_reconnect", EntityType: "mailbox", EntityID: mailboxID,
			Metadata: map[string]any{},
		}); err != nil {
			return err
		}
		_, err = s.inserter.InsertTx(bg, tx, messaging.MailboxNoticeArgs{TenantID: tenantID, UserID: userID, MailboxID: mailboxID}, nil)
		return err
	})
	if err != nil {
		return fmt.Errorf("mailboxes: marking a mailbox as needing reconnecting: %w", err)
	}
	return nil
}

// Purge removes mailboxes disconnected more than Kept before now. It is
// for package purge (decision 0021), inside database.WithPurge.
func Purge(ctx context.Context, tx pgx.Tx, now time.Time) (int64, error) {
	return mailboxesdb.New(tx).PurgeMailboxes(ctx, ptr(now.Add(-Kept)))
}

func ptr[T any](v T) *T { return &v }

func fromRow(r mailboxesdb.Mailbox) Mailbox {
	return Mailbox{
		ID: r.ID, Address: r.Address, DisplayName: r.DisplayName, Host: r.Host, Port: int(r.Port), Username: r.Username,
		NeedsReconnectSince: r.NeedsReconnectSince, VerifiedAt: r.VerifiedAt, LastUsedAt: r.LastUsedAt,
		CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
	}
}

// valid checks and cleans what a mailbox is connected with.
func valid(in Connect) (Connect, error) {
	in.Address = strings.TrimSpace(in.Address)
	in.DisplayName = strings.TrimSpace(in.DisplayName)
	in.Host = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(in.Host)), ".")
	in.Username = strings.TrimSpace(in.Username)
	required := func(field, v string) error {
		if v == "" {
			return &InvalidError{Field: field, Required: true, Message: field + " is required."}
		}
		return nil
	}
	for _, f := range []struct{ name, v string }{{"address", in.Address}, {"host", in.Host}, {"username", in.Username}, {"password", in.Password}} {
		if err := required(f.name, f.v); err != nil {
			return in, err
		}
	}
	if a, err := mail.ParseAddress(in.Address); err != nil || a.Address != in.Address || len(in.Address) > maxAddress {
		return in, &InvalidError{Field: "address", Message: "address must be an email address."}
	}
	if utf8.RuneCountInString(in.DisplayName) > maxName || strings.ContainsFunc(in.DisplayName, unicode.IsControl) {
		return in, &InvalidError{Field: "display_name", Message: "display_name must be at most 100 characters, on one line."}
	}
	if !validHost(in.Host) {
		return in, &InvalidError{Field: "host", Message: "host must be a server's name, such as smtp.example.com."}
	}
	if in.Port != PortTLS && in.Port != PortStartTLS {
		return in, &InvalidError{Field: "port", Message: "port must be 465 or 587."}
	}
	if len(in.Username) > maxUsername || strings.ContainsFunc(in.Username, unicode.IsControl) {
		return in, &InvalidError{Field: "username", Message: "username must be at most 254 characters, on one line."}
	}
	if len(in.Password) > maxPassword || strings.ContainsAny(in.Password, "\r\n\x00") {
		return in, &InvalidError{Field: "password", Message: "password must be at most 1,000 characters, on one line."}
	}
	return in, nil
}

// validHost accepts a name of letters, digits, dots and hyphens, in labels
// of at most 63 characters, with a dot: a server on the internet.
func validHost(h string) bool {
	if h == "" || len(h) > maxHost || !strings.Contains(h, ".") {
		return false
	}
	for _, label := range strings.Split(h, ".") {
		if label == "" || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for _, r := range label {
			if (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '-' {
				return false
			}
		}
	}
	return true
}

// testEmail is the message a connection test sends to the mailbox's own
// address, in English and French.
func testEmail(in Connect) messaging.Email {
	return messaging.Email{
		From: in.Address, FromName: in.DisplayName, To: in.Address,
		Subject: "Writ can send from this mailbox · Writ peut envoyer depuis cette boîte",
		Text: "Writ signed in to this mailbox and sent this email, so invitations you send in Writ will come from this address.\n\n" +
			"----------\n\n" +
			"Writ s’est connecté à cette boîte et a envoyé ce courriel : les invitations que vous envoyez dans Writ partiront de cette adresse.\n",
		HTML: `<!DOCTYPE html><html lang="en"><body><p>Writ signed in to this mailbox and sent this email, so invitations you send in Writ will come from this address.</p>` +
			`<hr><p lang="fr">Writ s’est connecté à cette boîte et a envoyé ce courriel : les invitations que vous envoyez dans Writ partiront de cette adresse.</p></body></html>`,
	}
}
