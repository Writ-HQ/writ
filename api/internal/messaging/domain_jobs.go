package messaging

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"

	"github.com/Writ-HQ/writ/api/internal/audit"
	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/jobs"
	"github.com/Writ-HQ/writ/api/internal/messaging/messagingdb"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

// Identities makes, reads and deletes the provider's domain identities
// (SES's, decision 0091). Package ses implements it; StandInIdentities
// stands in for it in development and tests.
type Identities interface {
	// Create makes an identity for domain with DKIM signing and a custom
	// MAIL FROM domain, tagged with the workspace. ErrIdentityExists if
	// the provider has one already, ErrIdentityRejected if it refuses
	// the domain; any other error may pass.
	Create(ctx context.Context, domain string, tenantID uuid.UUID) (IdentitySetup, error)
	// Get reads what the provider found of the domain's records.
	// ErrIdentityMissing if it has no identity for it.
	Get(ctx context.Context, domain string) (IdentityState, error)
	// Delete removes the identity; one already gone is not an error.
	Delete(ctx context.Context, domain string) error
}

// IdentitySetup is what the records to add are made from.
type IdentitySetup struct {
	DkimTokens []string
	// MailFromMX is the MX host for the custom MAIL FROM domain.
	MailFromMX string
}

// IdentityState is what the provider last found. The statuses are
// lower-case: DKIM "pending", "success", "failed", "temporary_failure"
// or "not_started"; MAIL FROM the same but the last.
type IdentityState struct {
	DkimStatus     string
	MailFromStatus string
}

// The provider's answers that are not failures that may pass.
var (
	ErrIdentityExists   = errors.New("messaging: the provider has an identity for the domain already")
	ErrIdentityRejected = errors.New("messaging: the provider refused the domain")
	ErrIdentityMissing  = errors.New("messaging: the provider has no identity for the domain")
)

// DomainPrepareArgs is the job that makes a domain's identity.
type DomainPrepareArgs struct {
	TenantID uuid.UUID `json:"tenant_id"`
	DomainID uuid.UUID `json:"domain_id"`
}

// Kind is the job's name.
func (DomainPrepareArgs) Kind() string { return "sending_domain.prepare" }

// domainPrepareTries is how many times making the identity is tried.
const domainPrepareTries = 8

// InsertOpts gives up after domainPrepareTries.
func (DomainPrepareArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{MaxAttempts: domainPrepareTries}
}

// DomainDeleteArgs is the job that deletes a removed domain's identity.
type DomainDeleteArgs struct {
	TenantID uuid.UUID `json:"tenant_id"`
	DomainID uuid.UUID `json:"domain_id"`
}

// Kind is the job's name.
func (DomainDeleteArgs) Kind() string { return "sending_domain.delete" }

// DomainScanArgs is the periodic job that checks domains.
type DomainScanArgs struct{}

// Kind is the job's name.
func (DomainScanArgs) Kind() string { return "sending_domain.scan" }

// DomainScanJob checks pending and broken domains every
// DomainCheckEvery, and verified ones every DomainRecheck.
func DomainScanJob() *river.PeriodicJob {
	return river.NewPeriodicJob(river.PeriodicInterval(DomainCheckEvery), func() (river.JobArgs, *river.InsertOpts) {
		return DomainScanArgs{}, nil
	}, &river.PeriodicJobOpts{RunOnStart: true})
}

// DomainBrokenArgs is the job that tells a workspace's owners and admins
// that its verified domain broke.
type DomainBrokenArgs struct {
	TenantID uuid.UUID `json:"tenant_id"`
	DomainID uuid.UUID `json:"domain_id"`
	// BrokeAt tells one break from the next: each is told once.
	BrokeAt time.Time `json:"broke_at"`
}

// Kind is the job's name.
func (DomainBrokenArgs) Kind() string { return "sending_domain.broken_notice" }

// DomainWorkers are the sending domain's jobs. Without Identities (no
// mail provider) they wait, retrying.
type DomainWorkers struct {
	DB         DB
	Identities Identities
	// LookupTXT reads TXT records, for DMARC; net.DefaultResolver's
	// without it.
	LookupTXT func(ctx context.Context, name string) ([]string, error)
	// Inserter queues the broken domain notice; the job's River client
	// without it.
	Inserter jobs.Inserter
	Now      func() time.Time
}

func (w *DomainWorkers) inserter(ctx context.Context) (jobs.Inserter, error) {
	if w.Inserter != nil {
		return w.Inserter, nil
	}
	return river.ClientFromContextSafely[pgx.Tx](ctx)
}

func (w *DomainWorkers) now() time.Time {
	if w.Now != nil {
		return w.Now()
	}
	return time.Now()
}

var errNoIdentities = errors.New("messaging: no mail provider to make domain identities with")

// domainRow reads a domain by id, locked, in its tenant.
func domainRow(ctx context.Context, tx pgx.Tx, id uuid.UUID) (messagingdb.SendingDomain, error) {
	return messagingdb.New(tx).GetSendingDomainByID(ctx, id)
}

func recordDomain(ctx context.Context, tx pgx.Tx, tenantID, id uuid.UUID, action string, meta map[string]any) error {
	return audit.Record(ctx, tx, audit.Event{
		TenantID: tenantID, Action: action, EntityType: "sending_domain", EntityID: id, Metadata: meta,
	})
}

// DomainPrepareWorker makes the identity.
type DomainPrepareWorker struct {
	river.WorkerDefaults[DomainPrepareArgs]
	*DomainWorkers
}

// Work makes the identity of a preparing domain and stores its DKIM
// tokens. A domain removed meanwhile has its new identity deleted again.
func (w *DomainPrepareWorker) Work(ctx context.Context, job *river.Job[DomainPrepareArgs]) error {
	if w.Identities == nil {
		return errNoIdentities
	}
	a := job.Args
	var domain string
	err := database.WithSystem(ctx, w.DB, a.TenantID, func(tx pgx.Tx) error {
		row, err := domainRow(ctx, tx, a.DomainID)
		if err != nil {
			return err
		}
		if row.DeletedAt == nil && row.Status == string(DomainPreparing) {
			domain = row.Domain
		}
		return nil
	})
	if err != nil {
		return wrap("reading a sending domain", err)
	}
	if domain == "" {
		return nil
	}
	setup, err := w.Identities.Create(ctx, domain, a.TenantID)
	failure := ""
	switch {
	case errors.Is(err, ErrIdentityExists):
		failure = FailureUnavailable
	case errors.Is(err, ErrIdentityRejected):
		failure = FailureRejected
	case err != nil && job.Attempt >= domainPrepareTries:
		failure = FailureRejected
	case err != nil:
		return err
	}
	removed := false
	err = database.WithSystem(ctx, w.DB, a.TenantID, func(tx pgx.Tx) error {
		row, err := domainRow(ctx, tx, a.DomainID)
		if err != nil {
			return err
		}
		q := messagingdb.New(tx)
		if row.DeletedAt != nil || row.Status != string(DomainPreparing) {
			removed = failure == ""
			return nil
		}
		if failure != "" {
			if _, err := q.SendingDomainFailed(ctx, messagingdb.SendingDomainFailedParams{Failure: &failure, ID: row.ID}); err != nil {
				return err
			}
			return recordDomain(ctx, tx, a.TenantID, row.ID, "sending_domain.failed", map[string]any{"failure": failure})
		}
		_, err = q.SendingDomainPrepared(ctx, messagingdb.SendingDomainPreparedParams{
			DkimTokens: setup.DkimTokens, MailFromMx: &setup.MailFromMX,
			ExpiresAt: ptr(w.now().Add(DomainPendingFor)), ID: row.ID,
		})
		return err
	})
	if err != nil {
		return wrap("recording a sending domain's identity", err)
	}
	if removed {
		// Removed while the identity was being made: the delete job
		// found nothing to delete, so it goes here.
		return w.Identities.Delete(ctx, domain)
	}
	return nil
}

// DomainDeleteWorker deletes a removed domain's identity.
type DomainDeleteWorker struct {
	river.WorkerDefaults[DomainDeleteArgs]
	*DomainWorkers
}

// Work deletes the identity if Writ made it.
func (w *DomainDeleteWorker) Work(ctx context.Context, job *river.Job[DomainDeleteArgs]) error {
	if w.Identities == nil {
		return errNoIdentities
	}
	a := job.Args
	var domain string
	err := database.WithSystem(ctx, w.DB, a.TenantID, func(tx pgx.Tx) error {
		row, err := domainRow(ctx, tx, a.DomainID)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if row.IdentityMade {
			domain = row.Domain
		}
		return nil
	})
	if err != nil {
		return wrap("reading a removed sending domain", err)
	}
	if domain == "" {
		return nil
	}
	if err := w.Identities.Delete(ctx, domain); err != nil {
		return err
	}
	return database.WithSystem(ctx, w.DB, a.TenantID, func(tx pgx.Tx) error {
		return messagingdb.New(tx).SendingIdentityDeleted(ctx, a.DomainID)
	})
}

// DomainScanWorker checks the domains that are due, one at a time.
type DomainScanWorker struct {
	river.WorkerDefaults[DomainScanArgs]
	*DomainWorkers
}

// Work checks each due domain; one that cannot be checked now is left for
// the next scan.
func (w *DomainScanWorker) Work(ctx context.Context, _ *river.Job[DomainScanArgs]) error {
	if w.Identities == nil {
		return nil
	}
	var due []messagingdb.SendingDomainsDueRow
	err := database.WithSystem(ctx, w.DB, uuid.Nil, func(tx pgx.Tx) error {
		var err error
		due, err = messagingdb.New(tx).SendingDomainsDue(ctx, w.now().Add(-DomainRecheck))
		return err
	})
	if err != nil {
		return wrap("listing the sending domains to check", err)
	}
	for _, d := range due {
		if err := w.Check(ctx, d.TenantID, d.ID); err != nil {
			slog.WarnContext(ctx, "checking a sending domain", "tenant_id", d.TenantID, "domain_id", d.ID, "error", err)
		}
	}
	return nil
}

// Check reads what the provider found of one domain and moves it on:
// pending to verified or, after DomainPendingFor, failed; verified to
// broken when its DKIM records fail, and back.
func (w *DomainWorkers) Check(ctx context.Context, tenantID, id uuid.UUID) error {
	var row messagingdb.SendingDomain
	err := database.WithSystem(ctx, w.DB, tenantID, func(tx pgx.Tx) error {
		var err error
		row, err = domainRow(ctx, tx, id)
		return err
	})
	if err != nil {
		return wrap("reading a sending domain", err)
	}
	was := DomainStatus(row.Status)
	if row.DeletedAt != nil || (was != DomainPending && was != DomainVerified && was != DomainBroken) {
		return nil
	}
	state, getErr := w.Identities.Get(ctx, row.Domain)
	if getErr != nil && !errors.Is(getErr, ErrIdentityMissing) {
		return getErr
	}
	dmarc := w.dmarc(ctx, row.Domain)
	expired := was == DomainPending && getErr == nil && state.DkimStatus != "success" &&
		row.ExpiresAt != nil && w.now().After(*row.ExpiresAt)
	if expired {
		if err := w.Identities.Delete(ctx, row.Domain); err != nil {
			return err
		}
	}
	return database.WithSystem(ctx, w.DB, tenantID, func(tx pgx.Tx) error {
		now, err := domainRow(ctx, tx, id)
		if err != nil {
			return err
		}
		if now.DeletedAt != nil || now.Status != row.Status {
			return nil // changed meanwhile; the next scan sees it
		}
		q := messagingdb.New(tx)
		fail := func(failure string) error {
			if _, err := q.SendingDomainFailed(ctx, messagingdb.SendingDomainFailedParams{Failure: &failure, ID: id}); err != nil {
				return err
			}
			return recordDomain(ctx, tx, tenantID, id, "sending_domain.failed", map[string]any{"failure": failure})
		}
		switch {
		case errors.Is(getErr, ErrIdentityMissing):
			return fail(FailureRejected)
		case expired:
			return fail(FailureExpired)
		}
		next := was
		switch {
		case state.DkimStatus == "success":
			next = DomainVerified
		case was == DomainVerified && state.DkimStatus == "failed":
			next = DomainBroken
		}
		updated, err := q.SendingDomainChecked(ctx, messagingdb.SendingDomainCheckedParams{
			Status: string(next), DkimStatus: nonEmpty(state.DkimStatus), MailFromStatus: nonEmpty(state.MailFromStatus),
			Dmarc: dmarc, ID: id,
		})
		if err != nil {
			return err
		}
		switch {
		case next == DomainVerified && was != DomainVerified:
			return recordDomain(ctx, tx, tenantID, id, "sending_domain.verified", nil)
		case next == DomainBroken && was == DomainVerified:
			if err := recordDomain(ctx, tx, tenantID, id, "sending_domain.broken", nil); err != nil {
				return err
			}
			args := DomainBrokenArgs{TenantID: tenantID, DomainID: id, BrokeAt: updated.UpdatedAt}
			inserter, err := w.inserter(ctx)
			if err != nil {
				return err
			}
			if _, err := inserter.InsertTx(ctx, tx, args, nil); err != nil {
				return fmt.Errorf("enqueueing the broken domain notice: %w", err)
			}
		}
		return nil
	})
}

func nonEmpty(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// dmarc reads the domain's DMARC record, or the one of the domain it is
// part of; nil if there is none or DNS cannot say now.
func (w *DomainWorkers) dmarc(ctx context.Context, domain string) *string {
	lookup := w.LookupTXT
	if lookup == nil {
		lookup = net.DefaultResolver.LookupTXT
	}
	names := []string{"_dmarc." + domain}
	if labels := strings.Split(domain, "."); len(labels) > 2 {
		names = append(names, "_dmarc."+strings.Join(labels[len(labels)-2:], "."))
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	for _, name := range names {
		records, err := lookup(ctx, name)
		if err != nil {
			continue
		}
		for _, r := range records {
			if strings.HasPrefix(strings.ToLower(strings.TrimSpace(r)), "v=dmarc1") && len(r) <= 1000 {
				return &r
			}
		}
	}
	return nil
}

// kindDomain is the automatic_sends kind of the broken domain notice.
const kindDomain AutomaticKind = "sending_domain"

// DomainBrokenWorker emails the notice from Writ to each owner and admin.
type DomainBrokenWorker struct {
	river.WorkerDefaults[DomainBrokenArgs]
	DB     DB
	Mailer Mailer
}

var domainBrokenText = map[string]WritWords{
	"en": {
		Subject: "Your sending domain stopped working in Writ",
		Paragraphs: []string{
			"Hello,",
			"The DNS records that let Writ send email from %s for %s are no longer found. They may have been changed or removed.",
			"Until they are back, mailings and automatic emails go from Writ's address instead. Nothing is held back.",
		},
		Button: "See the records",
	},
	"fr": {
		Subject: "Votre domaine d’envoi ne fonctionne plus dans Writ",
		Paragraphs: []string{
			"Bonjour,",
			"Les enregistrements DNS qui permettent à Writ d’envoyer des courriels depuis %s pour %s sont introuvables. Ils ont peut-être été modifiés ou supprimés.",
			"D’ici à ce qu’ils soient rétablis, les envois et les courriels automatiques partent de l’adresse de Writ. Rien n’est retenu.",
		},
		Button: "Voir les enregistrements",
	},
}

// Work tells each owner and admin once. One with no verified address is
// not told.
func (w *DomainBrokenWorker) Work(ctx context.Context, job *river.Job[DomainBrokenArgs]) error {
	if w.Mailer.Sender == nil {
		return errNoMailer
	}
	a := job.Args
	var managers []uuid.UUID
	var name, domain, lang string
	err := database.WithSystem(ctx, w.DB, a.TenantID, func(tx pgx.Tx) error {
		row, err := messagingdb.New(tx).GetSendingDomainByID(ctx, a.DomainID)
		if err != nil {
			return err
		}
		if row.DeletedAt != nil || row.Status != string(DomainBroken) {
			return nil // fixed or removed since
		}
		domain = row.Domain
		if managers, err = tenants.ActiveManagers(ctx, tx); err != nil {
			return err
		}
		if name, err = tenants.CurrentTenantName(ctx, tx); err != nil {
			return err
		}
		lang, err = tenants.LocaleOf(ctx, tx)
		return err
	})
	if err != nil {
		return wrap("reading a broken sending domain", err)
	}
	words := map[string]WritWords{}
	for lang, ww := range domainBrokenText {
		ps := append([]string(nil), ww.Paragraphs...)
		ps[1] = sprintf(ps[1], domain, name)
		ww.Paragraphs = ps
		words[lang] = ww
	}
	occasion := "sending_domain:" + a.DomainID.String() + ":" + a.BrokeAt.UTC().Format(time.RFC3339)
	for _, user := range managers {
		to, err := memberEmail(ctx, w.DB, a.TenantID, user)
		if err != nil {
			return wrap("reading a member's address", err)
		}
		if to == "" {
			continue
		}
		var id uuid.UUID
		err = database.WithSystem(ctx, w.DB, a.TenantID, func(tx pgx.Tx) error {
			var err error
			id, err = messagingdb.New(tx).StartAutomaticSend(ctx, messagingdb.StartAutomaticSendParams{
				Kind: string(kindDomain), Occasion: occasion,
				UserID: uuid.NullUUID{UUID: user, Valid: true}, Email: to, Language: lang,
			})
			return err
		})
		if errors.Is(err, pgx.ErrNoRows) {
			continue // told already
		}
		if err != nil {
			return wrap("recording a broken domain notice", err)
		}
		e := w.Mailer.writNotice(WritNotice{To: to, Language: lang, Words: words, Path: "/app/email/sending-domain"})
		e.Tags = map[string]string{"tenant": a.TenantID.String(), "automatic": string(kindDomain), "recipient": id.String()}
		providerID, sendErr := w.Mailer.Sender.Send(ctx, e)
		if err := finishSend(ctx, w.DB, a.TenantID, kindDomain, id, providerID, sendErr); err != nil {
			return err
		}
	}
	return nil
}

// StandInIdentities stands in for SES in development and tests: an
// identity is made at once with made-up DKIM tokens, and is verified the
// first time it is read after VerifyAfter.
type StandInIdentities struct {
	mu sync.Mutex
	// VerifyAfter is how long after being made an identity is verified;
	// a minute without it.
	VerifyAfter time.Duration
	Now         func() time.Time
	made        map[string]time.Time
	// Broken names domains whose DKIM records read as failed.
	Broken map[string]bool
	// Taken names domains the provider has already.
	Taken map[string]bool
}

// SetBroken makes domain's DKIM records read as failed, or not.
func (s *StandInIdentities) SetBroken(domain string, broken bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.Broken == nil {
		s.Broken = map[string]bool{}
	}
	s.Broken[domain] = broken
}

func (s *StandInIdentities) clock() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// Create makes the identity.
func (s *StandInIdentities) Create(_ context.Context, domain string, _ uuid.UUID) (IdentitySetup, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.made == nil {
		s.made = map[string]time.Time{}
	}
	if _, ok := s.made[domain]; ok || s.Taken[domain] {
		return IdentitySetup{}, ErrIdentityExists
	}
	s.made[domain] = s.clock()
	short := strings.ReplaceAll(domain, ".", "")
	return IdentitySetup{
		DkimTokens: []string{"standin1" + short, "standin2" + short, "standin3" + short},
		MailFromMX: "feedback-smtp.ca-central-1.amazonses.com",
	}, nil
}

// Get reads the identity.
func (s *StandInIdentities) Get(_ context.Context, domain string) (IdentityState, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	made, ok := s.made[domain]
	if !ok {
		return IdentityState{}, ErrIdentityMissing
	}
	after := s.VerifyAfter
	if after == 0 {
		after = time.Minute
	}
	switch {
	case s.Broken[domain]:
		return IdentityState{DkimStatus: "failed", MailFromStatus: "failed"}, nil
	case s.clock().Sub(made) >= after:
		return IdentityState{DkimStatus: "success", MailFromStatus: "success"}, nil
	}
	return IdentityState{DkimStatus: "pending", MailFromStatus: "pending"}, nil
}

// Delete removes the identity.
func (s *StandInIdentities) Delete(_ context.Context, domain string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.made, domain)
	return nil
}

// Has says whether the stand-in has an identity for domain.
func (s *StandInIdentities) Has(domain string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, ok := s.made[domain]
	return ok
}
