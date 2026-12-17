package e2e

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/apierror"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/messaging"
	"github.com/Writ-HQ/writ/api/internal/oapi"
)

// testClock is the time the sending domains' stand-in and jobs see.
type testClock struct {
	mu sync.Mutex
	at time.Time
}

func (c *testClock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.at
}

func (c *testClock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.at = c.at.Add(d)
}

var (
	domainClock    = &testClock{at: time.Now()}
	testIdentities = &messaging.StandInIdentities{Now: domainClock.now, Taken: map[string]bool{"taken.example": true}}
	// testDMARC is what DNS answers for _dmarc names.
	testDMARC   = map[string][]string{}
	testDMARCMu sync.Mutex
)

func lookupTestTXT(_ context.Context, name string) ([]string, error) {
	testDMARCMu.Lock()
	defer testDMARCMu.Unlock()
	if r, ok := testDMARC[name]; ok {
		return r, nil
	}
	return nil, errors.New("no such host")
}

// domainWorkers are the sending domain jobs as the test worker runs them.
func domainWorkers() *messaging.DomainWorkers {
	return &messaging.DomainWorkers{DB: db.App, Identities: testIdentities, LookupTXT: lookupTestTXT, Now: domainClock.now}
}

func sendingDomainPath(tenantID uuid.UUID) string {
	return "/v1/tenants/" + tenantID.String() + "/sending-domain"
}

func getSendingDomain(t *testing.T, api http.Handler, as person, tenantID uuid.UUID) oapi.SendingDomainState {
	t.Helper()
	rec := call(t, api, as, http.MethodGet, sendingDomainPath(tenantID), nil)
	requireStatus(t, rec, http.StatusOK)
	return decode[oapi.SendingDomainState](t, rec)
}

// waitForDomain waits until the worker has moved the domain on from
// preparing.
func waitForDomain(t *testing.T, api http.Handler, as person, tenantID uuid.UUID) oapi.SendingDomain {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for {
		s := getSendingDomain(t, api, as, tenantID)
		if s.Domain != nil && s.Domain.Status != oapi.SendingDomainStatusPreparing {
			return *s.Domain
		}
		if time.Now().After(deadline) {
			t.Fatalf("the domain is still being prepared: %+v", s.Domain)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// sendFrom is the address the tenant's own email goes from now: "" for
// Writ's.
func sendFrom(t *testing.T, tenantID uuid.UUID) string {
	t.Helper()
	var out string
	err := database.WithSystem(t.Context(), db.App, tenantID, func(tx pgx.Tx) error {
		s, err := messaging.SettingsFor(t.Context(), tx)
		if s != nil {
			out = s.SendFrom
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func checkDomain(t *testing.T, tenantID, domainID uuid.UUID) {
	t.Helper()
	w := domainWorkers()
	w.Inserter = inserter(t)
	if err := w.Check(t.Context(), tenantID, domainID); err != nil {
		t.Fatal(err)
	}
}

func TestSendingDomains(t *testing.T) {
	api := newAPI(t, auth.Options{})
	box := startMailWorker(t)
	tm := newTeam(t, api)
	owner, admin, staff, volunteer := tm.people["owner"], tm.people["admin"], tm.people["staff"], tm.people["volunteer"]
	tenant := tm.tenant.Id
	path := sendingDomainPath(tenant)
	putMailSettings(t, api, admin, tenant)

	// Staff see it; volunteers do not; only owners and admins change it.
	if s := getSendingDomain(t, api, staff, tenant); !s.Available || s.Domain != nil {
		t.Errorf("before = %+v", s)
	}
	requireError(t, call(t, api, volunteer, http.MethodGet, path, nil), http.StatusForbidden, apierror.PermissionDenied)
	add := map[string]any{"domain": "Riverside-Office.example.", "local_part": "News"}
	requireError(t, call(t, api, staff, http.MethodPost, path, add), http.StatusForbidden, apierror.PermissionDenied)
	for _, body := range []map[string]any{
		{"domain": "localhost", "local_part": "news"},
		{"domain": "riverside office.example", "local_part": "news"},
		{"domain": "riverside-office.123", "local_part": "news"},
		{"domain": "riverside-office.example", "local_part": "news letters"},
		{"domain": "riverside-office.example", "local_part": "a..b"},
		{"domain": "riverside-office.example", "local_part": "news@riverside-office.example"},
	} {
		requireError(t, call(t, api, admin, http.MethodPost, path, body), http.StatusUnprocessableEntity, apierror.ValidationFailed)
	}
	// Writ's own domains, and those above and below them.
	for _, d := range []string{"mail.writ.test", "writ.test", "news.mail.writ.test"} {
		requireError(t, call(t, api, admin, http.MethodPost, path, map[string]any{"domain": d, "local_part": "news"}),
			http.StatusConflict, apierror.DomainUnavailable)
	}

	rec := call(t, api, admin, http.MethodPost, path, add)
	requireStatus(t, rec, http.StatusCreated)
	added := decode[oapi.SendingDomain](t, rec)
	if added.Domain != "riverside-office.example" || added.LocalPart != "news" || added.Address != "news@riverside-office.example" {
		t.Errorf("added = %+v", added)
	}
	requireError(t, call(t, api, owner, http.MethodPost, path, map[string]any{"domain": "other.example", "local_part": "news"}),
		http.StatusConflict, apierror.Conflict)

	// Another workspace cannot claim it, and is not told why.
	other := newTeamOfKind(t, api, "Example Group", oapi.TenantKindAdvocacy)
	otherPath := sendingDomainPath(other.tenant.Id)
	requireError(t, call(t, api, other.people["owner"], http.MethodPost, otherPath, map[string]any{"domain": "riverside-office.example", "local_part": "info"}),
		http.StatusConflict, apierror.DomainUnavailable)

	// The worker makes the identity: the records to add.
	pending := waitForDomain(t, api, staff, tenant)
	if pending.Status != oapi.SendingDomainStatusPending || pending.ExpiresAt == nil || !testIdentities.Has("riverside-office.example") {
		t.Fatalf("pending = %+v", pending)
	}
	var dkim, mailFrom, dmarc int
	for _, r := range pending.Records {
		switch r.Purpose {
		case oapi.Dkim:
			dkim++
			if r.Type != oapi.CNAME || !r.Required || !strings.HasSuffix(r.Name, "._domainkey.riverside-office.example") || !strings.HasSuffix(r.Value, ".dkim.amazonses.com") {
				t.Errorf("DKIM record = %+v", r)
			}
		case oapi.MailFrom:
			mailFrom++
			if r.Required || r.Name != "bounce.riverside-office.example" {
				t.Errorf("MAIL FROM record = %+v", r)
			}
		case oapi.Dmarc:
			dmarc++
			if r.Name != "_dmarc.riverside-office.example" || r.Value != "v=DMARC1; p=none;" {
				t.Errorf("DMARC record = %+v", r)
			}
		}
	}
	if dkim != 3 || mailFrom != 2 || dmarc != 1 {
		t.Errorf("records: %d DKIM, %d MAIL FROM, %d DMARC", dkim, mailFrom, dmarc)
	}

	// Until it is verified, email goes from Writ's address.
	checkDomain(t, tenant, added.Id)
	if got := getSendingDomain(t, api, staff, tenant).Domain; got.Status != oapi.SendingDomainStatusPending || got.LastCheckedAt == nil {
		t.Errorf("checked too soon = %+v", got)
	}
	if from := sendFrom(t, tenant); from != "" {
		t.Errorf("sent from %q before it is verified", from)
	}

	// Verified: mailings, automatic emails and confirmations go from it.
	testDMARCMu.Lock()
	testDMARC["_dmarc.riverside-office.example"] = []string{"v=spf1 -all", "v=DMARC1; p=reject;"}
	testDMARCMu.Unlock()
	domainClock.advance(2 * time.Minute)
	checkDomain(t, tenant, added.Id)
	verified := getSendingDomain(t, api, staff, tenant).Domain
	if verified.Status != oapi.SendingDomainStatusVerified || verified.VerifiedAt == nil || verified.Dmarc == nil || *verified.Dmarc != "v=DMARC1; p=reject;" {
		t.Fatalf("verified = %+v", verified)
	}
	if len(verified.Records) != 5 {
		t.Errorf("with DMARC found, %d records", len(verified.Records))
	}
	if from := sendFrom(t, tenant); from != "news@riverside-office.example" {
		t.Errorf("sent from %q", from)
	}
	m := createMailing(t, api, staff, tenant, townHall)
	requireStatus(t, call(t, api, staff, http.MethodPost, mailingPath(tenant, m.Id)+"/test", nil), http.StatusAccepted)
	deadline := time.Now().Add(30 * time.Second)
	for len(box.to("staff@example.test")) < 2 {
		if time.Now().After(deadline) {
			t.Fatal("the test mailing did not arrive")
		}
		time.Sleep(50 * time.Millisecond)
	}
	for _, e := range box.to("staff@example.test") {
		if e.From != "news@riverside-office.example" || e.FromName != "Example Office" || e.ReplyTo != "office@example.test" {
			t.Errorf("a mailing from %q %q, replies to %q", e.FromName, e.From, e.ReplyTo)
		}
	}

	// The part before the @ changes with no new records.
	requireError(t, call(t, api, staff, http.MethodPatch, path, map[string]any{"local_part": "info"}), http.StatusForbidden, apierror.PermissionDenied)
	requireError(t, call(t, api, admin, http.MethodPatch, path, map[string]any{"local_part": "in fo"}), http.StatusUnprocessableEntity, apierror.ValidationFailed)
	rec = call(t, api, admin, http.MethodPatch, path, map[string]any{"local_part": "Info"})
	requireStatus(t, rec, http.StatusOK)
	if got := decode[oapi.SendingDomain](t, rec); got.Address != "info@riverside-office.example" || got.Status != oapi.SendingDomainStatusVerified {
		t.Errorf("changed = %+v", got)
	}
	if from := sendFrom(t, tenant); from != "info@riverside-office.example" {
		t.Errorf("sent from %q", from)
	}

	// Its DKIM records go: broken, mail from Writ's address, and the
	// owners and admins with an address are told once.
	testIdentities.SetBroken("riverside-office.example", true)
	checkDomain(t, tenant, added.Id)
	if got := getSendingDomain(t, api, staff, tenant).Domain; got.Status != oapi.SendingDomainStatusBroken {
		t.Errorf("broken = %+v", got)
	}
	if from := sendFrom(t, tenant); from != "" {
		t.Errorf("a broken domain still sends, from %q", from)
	}
	deadline = time.Now().Add(30 * time.Second)
	for len(box.to("admin@example.test")) < 1 {
		if time.Now().After(deadline) {
			t.Fatal("the admin was not told")
		}
		time.Sleep(50 * time.Millisecond)
	}
	notice := box.only(t, "admin@example.test")
	if notice.FromName != "Writ" || !strings.Contains(notice.Text, "riverside-office.example") || !strings.Contains(notice.Text, "/en/app/email/sending-domain") ||
		notice.Subject != "Your sending domain stopped working in Writ" {
		t.Errorf("notice = %q\n%s", notice.Subject, notice.Text)
	}
	checkDomain(t, tenant, added.Id) // still broken: not told again
	time.Sleep(300 * time.Millisecond)
	if n := len(box.to("admin@example.test")); n != 1 {
		t.Errorf("the admin was told %d times", n)
	}
	// Back again.
	testIdentities.SetBroken("riverside-office.example", false)
	checkDomain(t, tenant, added.Id)
	if from := sendFrom(t, tenant); from != "info@riverside-office.example" {
		t.Errorf("mended, sent from %q", from)
	}

	// Removing it: Writ's address at once, and the identity goes.
	requireError(t, call(t, api, staff, http.MethodDelete, path, nil), http.StatusForbidden, apierror.PermissionDenied)
	requireStatus(t, call(t, api, admin, http.MethodDelete, path, nil), http.StatusNoContent)
	requireError(t, call(t, api, admin, http.MethodDelete, path, nil), http.StatusNotFound, apierror.NotFound)
	if s := getSendingDomain(t, api, staff, tenant); s.Domain != nil {
		t.Errorf("after removing = %+v", s.Domain)
	}
	if from := sendFrom(t, tenant); from != "" {
		t.Errorf("a removed domain still sends, from %q", from)
	}
	deadline = time.Now().Add(30 * time.Second)
	for testIdentities.Has("riverside-office.example") {
		if time.Now().After(deadline) {
			t.Fatal("the identity was not deleted")
		}
		time.Sleep(50 * time.Millisecond)
	}

	// Now another workspace may have it. One nobody verifies lapses
	// after 72 hours, its identity deleted, and holds nothing.
	otherOwner := other.people["owner"]
	rec = call(t, api, otherOwner, http.MethodPost, otherPath, map[string]any{"domain": "riverside-office.example", "local_part": "info"})
	requireStatus(t, rec, http.StatusCreated)
	claim := decode[oapi.SendingDomain](t, rec)
	if got := waitForDomain(t, api, otherOwner, other.tenant.Id); got.Status != oapi.SendingDomainStatusPending {
		t.Fatalf("the second claim = %+v", got)
	}
	testIdentities.SetBroken("riverside-office.example", true) // never verified
	domainClock.advance(73 * time.Hour)
	checkDomain(t, other.tenant.Id, claim.Id)
	lapsed := getSendingDomain(t, api, otherOwner, other.tenant.Id).Domain
	if lapsed.Status != oapi.SendingDomainStatusFailed || lapsed.Failure == nil || *lapsed.Failure != oapi.SendingDomainFailureExpired {
		t.Errorf("lapsed = %+v", lapsed)
	}
	if testIdentities.Has("riverside-office.example") {
		t.Error("a lapsed domain's identity was kept")
	}
	testIdentities.SetBroken("riverside-office.example", false)
	rec = call(t, api, owner, http.MethodPost, path, add)
	requireStatus(t, rec, http.StatusCreated)
	requireStatus(t, call(t, api, owner, http.MethodDelete, path, nil), http.StatusNoContent)

	// A domain SES has already, another environment's or Writ's own:
	// unavailable, and left alone.
	requireStatus(t, call(t, api, otherOwner, http.MethodDelete, otherPath, nil), http.StatusNoContent)
	requireStatus(t, call(t, api, otherOwner, http.MethodPost, otherPath, map[string]any{"domain": "taken.example", "local_part": "info"}), http.StatusCreated)
	taken := waitForDomain(t, api, otherOwner, other.tenant.Id)
	if taken.Status != oapi.SendingDomainStatusFailed || taken.Failure == nil || *taken.Failure != oapi.SendingDomainFailureUnavailable || len(taken.Records) != 0 {
		t.Errorf("taken = %+v", taken)
	}

	// Each step is in the audit log.
	var actions []string
	for _, a := range auditActions(t, tenant, owner) {
		if strings.HasPrefix(a, "sending_domain.") {
			actions = append(actions, strings.Fields(a)[0])
		}
	}
	want := []string{
		"sending_domain.added", "sending_domain.verified", "sending_domain.changed", "sending_domain.broken",
		"sending_domain.verified", "sending_domain.removed", "sending_domain.added", "sending_domain.removed",
	}
	if !slices.Equal(actions, want) {
		t.Errorf("audit = %q", actions)
	}
	var otherActions []string
	for _, a := range auditActions(t, other.tenant.Id, otherOwner) {
		if strings.HasPrefix(a, "sending_domain.failed") {
			otherActions = append(otherActions, a)
		}
	}
	if len(otherActions) != 2 || !strings.Contains(otherActions[0], `"expired"`) || !strings.Contains(otherActions[1], `"unavailable"`) {
		t.Errorf("failures audited = %q", otherActions)
	}
}
