package messaging

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Writ-HQ/writ/api/internal/audit"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/messaging/messagingdb"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

// A workspace's own sending domain (decision 0091). Once SES reports its
// DKIM records verified, the workspace's mailings, automatic emails and
// confirmations are sent from LocalPart@Domain instead of Writ's
// address; until then, and whenever it stops being verified, they go
// from Writ's address as before. Writ's own notices to the team never
// use it.

// The domain errors.
var (
	// ErrDomainUnavailable means the domain cannot be used: another
	// workspace has it, or it is Writ's own. It never says which.
	ErrDomainUnavailable = errors.New("messaging: the domain cannot be used")
	// ErrHasDomain means the workspace has a sending domain already.
	ErrHasDomain = errors.New("messaging: the workspace has a sending domain already")
)

// DomainStatus is where a sending domain is.
type DomainStatus string

// The statuses.
const (
	// DomainPreparing: the worker is making the SES identity.
	DomainPreparing DomainStatus = "preparing"
	// DomainPending: waiting for the DKIM records, until ExpiresAt.
	DomainPending DomainStatus = "pending"
	// DomainVerified: email goes from the domain.
	DomainVerified DomainStatus = "verified"
	// DomainBroken: it was verified and its DKIM records are no longer
	// found; email goes from Writ's address until they are.
	DomainBroken DomainStatus = "broken"
	// DomainFailed: see Failure.
	DomainFailed DomainStatus = "failed"
)

// The reasons a domain failed.
const (
	FailureExpired     = "expired"
	FailureUnavailable = "unavailable"
	FailureRejected    = "rejected"
)

// Timings.
const (
	// DomainPendingFor is how long a domain waits for its DKIM records,
	// as SES's own check does.
	DomainPendingFor = 72 * time.Hour
	// DomainRecheck is how often a verified domain is looked at again.
	DomainRecheck = 6 * time.Hour
	// DomainCheckEvery is how often pending and broken ones are.
	DomainCheckEvery = 15 * time.Minute
	// RemovedDomainsKept is how long a removed domain's row stays.
	RemovedDomainsKept = 30 * 24 * time.Hour
)

// SendingDomain is a workspace's sending domain.
type SendingDomain struct {
	ID             uuid.UUID
	Domain         string
	LocalPart      string
	Status         DomainStatus
	Failure        *string
	DkimTokens     []string
	MailFromMX     *string
	DkimStatus     *string
	MailFromStatus *string
	DMARC          *string
	VerifiedAt     *time.Time
	ExpiresAt      *time.Time
	LastCheckedAt  *time.Time
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

// Address is where email goes from once the domain is verified.
func (d SendingDomain) Address() string { return d.LocalPart + "@" + d.Domain }

// DNSRecord is one record the domain's owner adds.
type DNSRecord struct {
	// Purpose is "dkim", "mail_from" or "dmarc".
	Purpose  string
	Type     string
	Name     string
	Value    string
	Required bool
}

// MailFromLabel is the subdomain used as the custom MAIL FROM domain.
const MailFromLabel = "bounce"

// Records lists the DNS records to add: the DKIM CNAMEs (required), the
// MAIL FROM MX and SPF records (recommended), and a DMARC record when
// none was found. Empty while the identity is being made.
func (d SendingDomain) Records() []DNSRecord {
	if len(d.DkimTokens) == 0 {
		return []DNSRecord{}
	}
	out := make([]DNSRecord, 0, len(d.DkimTokens)+3)
	for _, t := range d.DkimTokens {
		out = append(out, DNSRecord{
			Purpose: "dkim", Type: "CNAME", Name: t + "._domainkey." + d.Domain,
			Value: t + ".dkim.amazonses.com", Required: true,
		})
	}
	if d.MailFromMX != nil {
		from := MailFromLabel + "." + d.Domain
		out = append(out,
			DNSRecord{Purpose: "mail_from", Type: "MX", Name: from, Value: "10 " + *d.MailFromMX},
			DNSRecord{Purpose: "mail_from", Type: "TXT", Name: from, Value: "v=spf1 include:amazonses.com ~all"},
		)
	}
	if d.DMARC == nil {
		out = append(out, DNSRecord{Purpose: "dmarc", Type: "TXT", Name: "_dmarc." + d.Domain, Value: "v=DMARC1; p=none;"})
	}
	return out
}

func domainFromRow(r messagingdb.SendingDomain) SendingDomain {
	return SendingDomain{
		ID: r.ID, Domain: r.Domain, LocalPart: r.LocalPart, Status: DomainStatus(r.Status), Failure: r.Failure,
		DkimTokens: r.DkimTokens, MailFromMX: r.MailFromMx, DkimStatus: r.DkimStatus, MailFromStatus: r.MailFromStatus,
		DMARC: r.Dmarc, VerifiedAt: r.VerifiedAt, ExpiresAt: r.ExpiresAt, LastCheckedAt: r.LastCheckedAt,
		CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
	}
}

var (
	domainLabel = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)
	topLabel    = regexp.MustCompile(`^([a-z]{2,63}|xn--[a-z0-9-]{1,59})$`)
	localPart   = regexp.MustCompile(`^[a-z0-9]([a-z0-9._+-]{0,62}[a-z0-9])?$`)
)

// CleanDomain lower-cases a domain, drops a trailing dot and checks it is
// a domain name: two labels or more, letters, digits and hyphens only
// (internationalised names in their xn-- form), a top-level label that is
// not a number.
func CleanDomain(s string) (string, error) {
	d := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(s)), ".")
	labels := strings.Split(d, ".")
	if d == "" || len(d) > 253 || len(labels) < 2 {
		return "", invalid("domain", "is not a domain name such as example.ca")
	}
	for _, l := range labels {
		if !domainLabel.MatchString(l) {
			return "", invalid("domain", "is not a domain name such as example.ca")
		}
	}
	if !topLabel.MatchString(labels[len(labels)-1]) {
		return "", invalid("domain", "is not a domain name such as example.ca")
	}
	return d, nil
}

// CleanLocalPart lower-cases the part before the @ and checks it: letters,
// digits, dots, hyphens, underscores and plus signs, starting and ending
// with a letter or digit, no two dots together.
func CleanLocalPart(s string) (string, error) {
	l := strings.ToLower(strings.TrimSpace(s))
	if !localPart.MatchString(l) || strings.Contains(l, "..") {
		return "", invalid("local_part", "is not the part before the @ of an address, such as news")
	}
	return l, nil
}

// WithReservedDomains names Writ's own domains (MAIL_FROM's, the web
// app's), which no workspace may use, nor a domain above or below them.
func (s *Service) WithReservedDomains(domains ...string) *Service {
	for _, d := range domains {
		if d = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(d)), "."); d != "" {
			s.reserved = append(s.reserved, d)
		}
	}
	return s
}

func (s *Service) isReserved(domain string) bool {
	for _, r := range s.reserved {
		if domain == r || strings.HasSuffix(domain, "."+r) || strings.HasSuffix(r, "."+domain) {
			return true
		}
	}
	return false
}

// GetSendingDomain returns the workspace's sending domain, or nil.
func (s *Service) GetSendingDomain(ctx context.Context, user auth.User, m tenants.Membership) (*SendingDomain, error) {
	if err := allowed(m, tenants.MailingWrite); err != nil {
		return nil, err
	}
	var out *SendingDomain
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		row, err := messagingdb.New(tx).GetSendingDomain(ctx)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return wrap("reading the sending domain", err)
		}
		out = ptr(domainFromRow(row))
		return nil
	})
	return out, err
}

// WithSendingDomains turns sending domains on (SENDING_DOMAINS).
func (s *Service) WithSendingDomains(on bool) *Service {
	s.domainsOn = on
	return s
}

// DomainsOn says whether workspaces may add a sending domain here: email
// is set up and SENDING_DOMAINS is on.
func (s *Service) DomainsOn() bool { return s.mailOn && s.domainsOn }

// AddSendingDomain starts verifying a domain: it is stored as preparing,
// and the worker makes its SES identity.
func (s *Service) AddSendingDomain(ctx context.Context, user auth.User, m tenants.Membership, domain, local string) (SendingDomain, error) {
	if err := allowed(m, tenants.MailSettingsManage); err != nil {
		return SendingDomain{}, err
	}
	if !s.DomainsOn() {
		return SendingDomain{}, ErrMailOff
	}
	domain, err := CleanDomain(domain)
	if err != nil {
		return SendingDomain{}, err
	}
	if local, err = CleanLocalPart(local); err != nil {
		return SendingDomain{}, err
	}
	if s.isReserved(domain) {
		return SendingDomain{}, ErrDomainUnavailable
	}
	var out SendingDomain
	err = database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := messagingdb.New(tx)
		if _, err := q.GetSendingDomain(ctx); err == nil {
			return ErrHasDomain
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return wrap("reading the sending domain", err)
		}
		row, err := q.CreateSendingDomain(ctx, messagingdb.CreateSendingDomainParams{Domain: domain, LocalPart: local, CreatedBy: user.ID})
		if err != nil {
			return domainTaken(err)
		}
		out = domainFromRow(row)
		if _, err := s.inserter.InsertTx(ctx, tx, DomainPrepareArgs{TenantID: m.Tenant.ID, DomainID: row.ID}, nil); err != nil {
			return fmt.Errorf("enqueueing the sending domain: %w", err)
		}
		return audit.Record(ctx, tx, audit.Event{
			TenantID: m.Tenant.ID, ActorUserID: user.ID, Action: "sending_domain.added",
			EntityType: "sending_domain", EntityID: row.ID,
		})
	})
	return out, err
}

// domainTaken turns the unique indexes' violations into their errors.
func domainTaken(err error) error {
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.Code == "23505" {
		switch pg.ConstraintName {
		case "sending_domains_domain_taken":
			return ErrDomainUnavailable
		case "sending_domains_one_per_workspace":
			return ErrHasDomain
		}
	}
	return wrap("adding the sending domain", err)
}

// ChangeSendingLocalPart changes the part before the @; the DNS records
// stay as they are.
func (s *Service) ChangeSendingLocalPart(ctx context.Context, user auth.User, m tenants.Membership, local string) (SendingDomain, error) {
	if err := allowed(m, tenants.MailSettingsManage); err != nil {
		return SendingDomain{}, err
	}
	local, err := CleanLocalPart(local)
	if err != nil {
		return SendingDomain{}, err
	}
	var out SendingDomain
	err = database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		row, err := messagingdb.New(tx).SetSendingLocalPart(ctx, local)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return wrap("changing the sending address", err)
		}
		out = domainFromRow(row)
		return audit.Record(ctx, tx, audit.Event{
			TenantID: m.Tenant.ID, ActorUserID: user.ID, Action: "sending_domain.changed",
			EntityType: "sending_domain", EntityID: row.ID,
		})
	})
	return out, err
}

// RemoveSendingDomain stops using the domain at once; the worker deletes
// its SES identity.
func (s *Service) RemoveSendingDomain(ctx context.Context, user auth.User, m tenants.Membership) error {
	if err := allowed(m, tenants.MailSettingsManage); err != nil {
		return err
	}
	return database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		row, err := messagingdb.New(tx).RemoveSendingDomain(ctx)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return wrap("removing the sending domain", err)
		}
		if _, err := s.inserter.InsertTx(ctx, tx, DomainDeleteArgs{TenantID: m.Tenant.ID, DomainID: row.ID}, nil); err != nil {
			return fmt.Errorf("enqueueing the identity's removal: %w", err)
		}
		return audit.Record(ctx, tx, audit.Event{
			TenantID: m.Tenant.ID, ActorUserID: user.ID, Action: "sending_domain.removed",
			EntityType: "sending_domain", EntityID: row.ID,
		})
	})
}

// sendingAddress is the address the tenant of q sends its own email
// from: its verified domain's, or "" for Writ's.
func sendingAddress(ctx context.Context, q *messagingdb.Queries) (string, error) {
	addr, err := q.VerifiedSendingAddress(ctx)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", wrap("reading the sending address", err)
	}
	return addr, nil
}

// PurgeRemovedDomains deletes, for good, the domains removed more than
// RemovedDomainsKept ago whose identity is gone. It runs inside
// database.WithPurge for one tenant.
func PurgeRemovedDomains(ctx context.Context, tx pgx.Tx, now time.Time) (int64, error) {
	n, err := messagingdb.New(tx).PurgeRemovedSendingDomains(ctx, ptr(now.Add(-RemovedDomainsKept)))
	if err != nil {
		return 0, wrap("purging removed sending domains", err)
	}
	return n, nil
}
