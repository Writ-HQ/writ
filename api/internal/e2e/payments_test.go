package e2e

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Writ-HQ/writ/api/internal/apierror"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/oapi"
	"github.com/Writ-HQ/writ/api/internal/payments"
	"github.com/Writ-HQ/writ/api/internal/stripehook"
)

// testPayments stands in for Helcim (decision 0088), and
// testPaymentSealer seals the workspaces' tokens and signs links for the
// API and the worker alike. testStripeSecret signs the events tests send
// as Stripe would, for payments Stripe took before Helcim.
var (
	testPayments      *payments.StandIn
	testPaymentSealer *payments.Sealer
)

const (
	testStripeSecret = "whsec_test0000000000000000e2e"
	// testHelcimToken is a fictional token the stand-in accepts.
	testHelcimToken = "notARealHelcimToken0000" //nolint:gosec // fictional
)

func paymentAccountPath(tenantID uuid.UUID) string {
	return "/v1/tenants/" + tenantID.String() + "/payment-account"
}

func paymentsPath(tenantID uuid.UUID) string {
	return "/v1/tenants/" + tenantID.String() + "/payments"
}

// connectHelcim connects the workspace's Helcim account with a token the
// stand-in accepts.
func connectHelcim(t *testing.T, api http.Handler, owner person, tenantID uuid.UUID) {
	t.Helper()
	requireStatus(t, call(t, api, owner, http.MethodPut, paymentAccountPath(tenantID), map[string]any{"token": testHelcimToken}), http.StatusOK)
}

// payToken is the token after "#" in a payment's link.
func payToken(t *testing.T, p oapi.Payment) string {
	t.Helper()
	if p.CheckoutUrl == nil {
		t.Fatalf("payment %s has no link", p.Id)
	}
	_, token, ok := strings.Cut(*p.CheckoutUrl, "#")
	if !ok || token == "" {
		t.Fatalf("link %s has no token", *p.CheckoutUrl)
	}
	return token
}

func previewLink(t *testing.T, api http.Handler, token string) oapi.PaymentLink {
	t.Helper()
	rec := call(t, api, person{}, http.MethodPost, "/v1/payment/preview", map[string]any{"token": token})
	requireStatus(t, rec, http.StatusOK)
	return decode[oapi.PaymentLink](t, rec)
}

func startCheckout(t *testing.T, api http.Handler, body map[string]any) oapi.PaymentCheckout {
	t.Helper()
	rec := call(t, api, person{}, http.MethodPost, "/v1/payment/checkout", body)
	requireStatus(t, rec, http.StatusOK)
	return decode[oapi.PaymentCheckout](t, rec)
}

func finishCheckout(t *testing.T, api http.Handler, token string, c oapi.PaymentCheckout, transactionID string) *httptest.ResponseRecorder {
	t.Helper()
	return call(t, api, person{}, http.MethodPost, "/v1/payment/finish",
		map[string]any{"token": token, "checkout_id": c.CheckoutId, "transaction_id": transactionID})
}

// payLink pays a link as its page does with the stand-in: start, then
// finish with the checkout token, which is the transaction's id.
func payLink(t *testing.T, api http.Handler, p oapi.Payment, body map[string]any) oapi.PaymentLink {
	t.Helper()
	token := payToken(t, p)
	if body == nil {
		body = map[string]any{}
	}
	body["token"] = token
	c := startCheckout(t, api, body)
	rec := finishCheckout(t, api, token, c, c.CheckoutToken)
	requireStatus(t, rec, http.StatusOK)
	return decode[oapi.PaymentLink](t, rec)
}

// runCheck runs an attempt's job now, as if its page had closed.
func runCheck(t *testing.T, checkoutID uuid.UUID) {
	t.Helper()
	tag, err := db.Superuser.Exec(t.Context(),
		"UPDATE river.river_job SET scheduled_at = now(), state = 'available' WHERE kind = 'payments.check' AND args->>'checkout_id' = $1 AND state IN ('scheduled', 'available')",
		checkoutID.String())
	if err != nil || tag.RowsAffected() != 1 {
		t.Fatalf("running the check of %s: %d jobs, %v", checkoutID, tag.RowsAffected(), err)
	}
}

func getPayment(t *testing.T, api http.Handler, as person, tenantID, id uuid.UUID) oapi.Payment {
	t.Helper()
	rec := call(t, api, as, http.MethodGet, paymentsPath(tenantID)+"/"+id.String(), nil)
	requireStatus(t, rec, http.StatusOK)
	return decode[oapi.Payment](t, rec)
}

// waitForPayment reads a payment until done says it has changed.
func waitForPayment(t *testing.T, api http.Handler, as person, tenantID, id uuid.UUID, done func(oapi.Payment) bool) oapi.Payment {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for {
		p := getPayment(t, api, as, tenantID, id)
		if done(p) {
			return p
		}
		if time.Now().After(deadline) {
			t.Fatalf("payment %s did not change: %+v", id, p)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func listPayments(t *testing.T, api http.Handler, as person, tenantID uuid.UUID, query string) []oapi.Payment {
	t.Helper()
	rec := call(t, api, as, http.MethodGet, paymentsPath(tenantID)+query, nil)
	requireStatus(t, rec, http.StatusOK)
	return decode[oapi.PaymentPage](t, rec).Data
}

func TestPayments(t *testing.T) {
	api := newAPI(t, auth.Options{})
	startMailWorker(t)

	// An office takes no payments: its operations are not there at all.
	office := newTeam(t, api)
	requireError(t, call(t, api, office.people["owner"], http.MethodGet, paymentAccountPath(office.tenant.Id), nil), http.StatusNotFound, apierror.NotFound)
	requireError(t, call(t, api, office.people["owner"], http.MethodPut, paymentAccountPath(office.tenant.Id), map[string]any{"token": testHelcimToken}),
		http.StatusNotFound, apierror.NotFound)

	tm := newTeamOfKind(t, api, "Example Food Bank", oapi.TenantKindCharity)
	owner, admin, staff, volunteer := tm.people["owner"], tm.people["admin"], tm.people["staff"], tm.people["volunteer"]
	tenant := tm.tenant.Id

	// Not connected; only the owner connects, with a token Helcim takes.
	rec := call(t, api, staff, http.MethodGet, paymentAccountPath(tenant), nil)
	requireStatus(t, rec, http.StatusOK)
	if a := decode[oapi.PaymentAccount](t, rec); a.Status != oapi.PaymentAccountStatusNotConnected || a.ConnectedAt != nil || a.TokenHint != nil {
		t.Errorf("account = %+v", a)
	}
	requireError(t, call(t, api, volunteer, http.MethodGet, paymentAccountPath(tenant), nil), http.StatusForbidden, apierror.PermissionDenied)
	for _, p := range []person{admin, staff} {
		requireError(t, call(t, api, p, http.MethodPut, paymentAccountPath(tenant), map[string]any{"token": testHelcimToken}),
			http.StatusForbidden, apierror.PermissionDenied)
	}
	requireError(t, call(t, api, staff, http.MethodPost, paymentsPath(tenant),
		map[string]any{"amount_cents": 2500, "kind": "one_off", "description": "Donation"}), http.StatusConflict, apierror.PaymentAccountRequired)
	for _, token := range []string{"short", "a-token-the-stand-in-refused"} {
		got := requireError(t, call(t, api, owner, http.MethodPut, paymentAccountPath(tenant), map[string]any{"token": token}),
			http.StatusUnprocessableEntity, apierror.ValidationFailed)
		if got.Details == nil || *(*got.Details)[0].Field != "token" || strings.Contains(got.Message, token) {
			t.Errorf("token %q: %+v", token, got)
		}
	}
	rec = call(t, api, owner, http.MethodPut, paymentAccountPath(tenant), map[string]any{"token": "  firstNotARealToken0001  "})
	requireStatus(t, rec, http.StatusOK)
	if a := decode[oapi.PaymentAccount](t, rec); a.Status != oapi.PaymentAccountStatusActive || a.TokenHint == nil || *a.TokenHint != "0001" ||
		a.ConnectedBy == nil || *a.ConnectedBy != owner.id || a.ConnectedAt == nil {
		t.Errorf("connected = %+v", a)
	}
	// Replacing the token keeps one account; the old token is forgotten,
	// and the new one is kept only sealed.
	connectHelcim(t, api, owner, tenant)
	var live, forgotten int
	var sealed []byte
	if err := db.Superuser.QueryRow(t.Context(), `SELECT count(*) FILTER (WHERE disconnected_at IS NULL),
		count(*) FILTER (WHERE disconnected_at IS NOT NULL AND token_sealed IS NULL),
		(SELECT token_sealed FROM payment_accounts WHERE tenant_id = $1 AND disconnected_at IS NULL)
		FROM payment_accounts WHERE tenant_id = $1`, tenant).Scan(&live, &forgotten, &sealed); err != nil {
		t.Fatal(err)
	}
	if live != 1 || forgotten != 1 || len(sealed) == 0 || bytes.Contains(sealed, []byte("notARealHelcimToken")) {
		t.Errorf("%d live, %d forgotten, sealed %q", live, forgotten, sealed)
	}

	// Asking for a payment: checked, then a link, open for 24 hours.
	sam := addPerson(t, api, staff, tenant, map[string]any{"first_name": "Sam", "emails": []string{"sam@example.test"}})
	stranger := addPerson(t, api, office.people["staff"], office.tenant.Id, map[string]any{"first_name": "Jo"})
	for field, body := range map[string]map[string]any{
		"amount_cents": {"amount_cents": 99, "kind": "one_off", "description": "Donation"},
		"description":  {"amount_cents": 2500, "kind": "one_off", "description": "Two\nlines"},
		"person_id":    {"amount_cents": 2500, "kind": "one_off", "description": "Donation", "person_id": stranger.Id},
		"kind":         {"amount_cents": 1000, "kind": "weekly", "description": "Weekly giving"},
	} {
		got := requireError(t, call(t, api, staff, http.MethodPost, paymentsPath(tenant), body), http.StatusUnprocessableEntity, apierror.ValidationFailed)
		if got.Details == nil || (*got.Details)[0].Field == nil || *(*got.Details)[0].Field != field {
			t.Errorf("%s: details = %+v", field, got.Details)
		}
	}
	requireError(t, call(t, api, volunteer, http.MethodPost, paymentsPath(tenant),
		map[string]any{"amount_cents": 2500, "kind": "one_off", "description": "Donation"}), http.StatusForbidden, apierror.PermissionDenied)
	rec = call(t, api, staff, http.MethodPost, paymentsPath(tenant),
		map[string]any{"amount_cents": 2500, "kind": "one_off", "description": " Spring appeal ", "person_id": sam.Id})
	requireStatus(t, rec, http.StatusCreated)
	once := decode[oapi.Payment](t, rec)
	if once.Status != oapi.PaymentStatusOpen || once.Description != "Spring appeal" || once.CheckoutUrl == nil || once.ExpiresAt == nil ||
		once.PersonId == nil || *once.PersonId != sam.Id || once.RequestedBy == nil || *once.RequestedBy != staff.id || once.Currency != "cad" ||
		once.ExpiresAt.Before(time.Now().Add(23*time.Hour)) || once.ExpiresAt.After(time.Now().Add(25*time.Hour)) {
		t.Fatalf("payment = %+v", once)
	}
	if !strings.HasPrefix(*once.CheckoutUrl, "https://app.example.test/en/pay#") {
		t.Errorf("link = %s", *once.CheckoutUrl)
	}
	// The link can be read again: it is the same.
	if again := getPayment(t, api, staff, tenant, once.Id); again.CheckoutUrl == nil || *again.CheckoutUrl != *once.CheckoutUrl {
		t.Errorf("read again = %v", again.CheckoutUrl)
	}
	token := payToken(t, once)

	// The page: what it is for, and nothing for a token Writ did not make.
	if l := previewLink(t, api, token); l.Status != oapi.PaymentLinkStatusOpen || l.WorkspaceName != "Example Food Bank" || l.AmountCents != 2500 ||
		l.Currency != oapi.PaymentLinkCurrencyCad || l.Description != "Spring appeal" || l.AsksPayer || l.Language != oapi.LocaleEn {
		t.Errorf("preview = %+v", l)
	}
	changed := []byte(token)
	changed[10] ^= 1
	for _, bad := range []string{string(changed), strings.Repeat("A", 64)} {
		requireError(t, call(t, api, person{}, http.MethodPost, "/v1/payment/preview", map[string]any{"token": bad}), http.StatusNotFound, apierror.NotFound)
		requireError(t, call(t, api, person{}, http.MethodPost, "/v1/payment/checkout", map[string]any{"token": bad}), http.StatusNotFound, apierror.NotFound)
	}

	// An attempt, with its job to look for the payment if the page closes.
	declined := startCheckout(t, api, map[string]any{"token": token})
	if !declined.StandIn || declined.ExpiresAt.Before(time.Now().Add(50*time.Minute)) || declined.ExpiresAt.After(time.Now().Add(time.Hour)) {
		t.Errorf("attempt = %+v", declined)
	}
	var scheduled time.Time
	if err := db.Superuser.QueryRow(t.Context(), "SELECT scheduled_at FROM river.river_job WHERE kind = 'payments.check' AND args->>'checkout_id' = $1",
		declined.CheckoutId.String()).Scan(&scheduled); err != nil || scheduled.Before(time.Now().Add(8*time.Minute)) {
		t.Errorf("check scheduled at %v (%v)", scheduled, err)
	}
	// Declined, or another transaction: nothing is recorded.
	if err := testPayments.Decline(declined.CheckoutToken); err != nil {
		t.Fatal(err)
	}
	requireError(t, finishCheckout(t, api, token, declined, declined.CheckoutToken), http.StatusConflict, apierror.CheckoutFailed)
	attempt := startCheckout(t, api, map[string]any{"token": token})
	requireError(t, finishCheckout(t, api, token, attempt, "123456"), http.StatusConflict, apierror.CheckoutFailed)
	requireError(t, finishCheckout(t, api, token, attempt, declined.CheckoutToken), http.StatusConflict, apierror.CheckoutFailed)
	if p := getPayment(t, api, staff, tenant, once.Id); p.Status != oapi.PaymentStatusOpen {
		t.Errorf("after failing = %+v", p)
	}
	// Paid: the named person's. Finishing again answers the same.
	rec = finishCheckout(t, api, token, attempt, attempt.CheckoutToken)
	requireStatus(t, rec, http.StatusOK)
	if l := decode[oapi.PaymentLink](t, rec); l.Status != oapi.PaymentLinkStatusPaid {
		t.Errorf("finished = %+v", l)
	}
	requireStatus(t, finishCheckout(t, api, token, attempt, attempt.CheckoutToken), http.StatusOK)
	once = getPayment(t, api, staff, tenant, once.Id)
	if once.Status != oapi.PaymentStatusPaid || once.PaidAt == nil || once.CheckoutUrl != nil || once.ExpiresAt != nil ||
		once.PersonId == nil || *once.PersonId != sam.Id || once.PayerEmail != nil {
		t.Errorf("paid = %+v", once)
	}
	if l := previewLink(t, api, token); l.Status != oapi.PaymentLinkStatusPaid {
		t.Errorf("preview once paid = %+v", l)
	}
	requireError(t, call(t, api, person{}, http.MethodPost, "/v1/payment/checkout", map[string]any{"token": token}), http.StatusConflict, apierror.PaymentClosed)
	var openAttempts int
	if err := db.Superuser.QueryRow(t.Context(), "SELECT count(*) FROM payment_checkouts WHERE payment_id = $1 AND finished_at IS NULL AND closed_at IS NULL",
		once.Id).Scan(&openAttempts); err != nil || openAttempts != 0 {
		t.Errorf("%d attempts still open (%v)", openAttempts, err)
	}

	// A link for no one, in French: the page asks who pays. The page
	// closed before it finished; the job finds the payment, and adds the
	// payer without consent to email.
	rec = call(t, api, admin, http.MethodPost, paymentsPath(tenant), map[string]any{"amount_cents": 1000, "kind": "one_off", "description": "Don", "language": "fr"})
	requireStatus(t, rec, http.StatusCreated)
	gift := decode[oapi.Payment](t, rec)
	giftToken := payToken(t, gift)
	if !strings.HasPrefix(*gift.CheckoutUrl, "https://app.example.test/fr/pay#") {
		t.Errorf("French link = %s", *gift.CheckoutUrl)
	}
	if l := previewLink(t, api, giftToken); !l.AsksPayer || l.Language != oapi.LocaleFr {
		t.Errorf("preview for no one = %+v", l)
	}
	for field, body := range map[string]map[string]any{
		"payer_email": {"token": giftToken, "payer_name": "Riley Example"},
		"payer_name":  {"token": giftToken, "payer_name": "Riley\nExample", "payer_email": "riley@example.test"},
	} {
		got := requireError(t, call(t, api, person{}, http.MethodPost, "/v1/payment/checkout", body), http.StatusUnprocessableEntity, apierror.ValidationFailed)
		if got.Details == nil || *(*got.Details)[0].Field != field {
			t.Errorf("%s: %+v", field, got.Details)
		}
	}
	closed := startCheckout(t, api, map[string]any{"token": giftToken, "payer_name": " Riley Example ", "payer_email": "riley@example.test"})
	if err := testPayments.SetPaid(closed.CheckoutToken); err != nil {
		t.Fatal(err)
	}
	runCheck(t, closed.CheckoutId)
	gift = waitForPayment(t, api, staff, tenant, gift.Id, func(p oapi.Payment) bool { return p.Status == oapi.PaymentStatusPaid })
	if gift.PersonId == nil || gift.PayerEmail == nil || *gift.PayerEmail != "riley@example.test" || gift.PayerName == nil || *gift.PayerName != "Riley Example" {
		t.Fatalf("paid with the page closed = %+v", gift)
	}
	riley := getPerson(t, api, staff, tenant, *gift.PersonId)
	if riley.FirstName != "Riley" || riley.LastName != "Example" || riley.Consent.Email != oapi.NotAsked {
		t.Errorf("payer added as %+v", riley)
	}
	// The attempt keeps no one's details once finished.
	var kept int
	if err := db.Superuser.QueryRow(t.Context(), "SELECT count(*) FROM payment_checkouts WHERE tenant_id = $1 AND (payer_name IS NOT NULL OR payer_email IS NOT NULL)",
		tenant).Scan(&kept); err != nil || kept != 0 {
		t.Errorf("%d attempts keep a payer's details (%v)", kept, err)
	}

	// A link past its 24 hours cannot be paid.
	rec = call(t, api, staff, http.MethodPost, paymentsPath(tenant), map[string]any{"amount_cents": 5000, "kind": "one_off", "description": "Gala ticket"})
	requireStatus(t, rec, http.StatusCreated)
	unused := decode[oapi.Payment](t, rec)
	unusedToken := payToken(t, unused)
	if _, err := db.Superuser.Exec(t.Context(), "UPDATE payments SET expires_at = now() - interval '1 minute' WHERE id = $1", unused.Id); err != nil {
		t.Fatal(err)
	}
	unused = getPayment(t, api, staff, tenant, unused.Id)
	if unused.Status != oapi.PaymentStatusExpired || unused.CheckoutUrl != nil || unused.ExpiresAt != nil {
		t.Errorf("expired = %+v", unused)
	}
	if l := previewLink(t, api, unusedToken); l.Status != oapi.PaymentLinkStatusExpired {
		t.Errorf("preview expired = %+v", l)
	}
	requireError(t, call(t, api, person{}, http.MethodPost, "/v1/payment/checkout", map[string]any{"token": unusedToken}), http.StatusConflict, apierror.PaymentClosed)

	// An attempt never paid is closed once it is too old to be, and its
	// payer's details go.
	rec = call(t, api, staff, http.MethodPost, paymentsPath(tenant), map[string]any{"amount_cents": 1500, "kind": "one_off", "description": "Raffle"})
	requireStatus(t, rec, http.StatusCreated)
	raffle := decode[oapi.Payment](t, rec)
	abandoned := startCheckout(t, api, map[string]any{"token": payToken(t, raffle), "payer_email": "kim@example.test"})
	if _, err := db.Superuser.Exec(t.Context(), "UPDATE payment_checkouts SET created_at = now() - interval '2 hours' WHERE id = $1", abandoned.CheckoutId); err != nil {
		t.Fatal(err)
	}
	runCheck(t, abandoned.CheckoutId)
	deadline := time.Now().Add(15 * time.Second)
	for {
		var closedAt *time.Time
		var email *string
		if err := db.Superuser.QueryRow(t.Context(), "SELECT closed_at, payer_email FROM payment_checkouts WHERE id = $1", abandoned.CheckoutId).
			Scan(&closedAt, &email); err != nil {
			t.Fatal(err)
		}
		if closedAt != nil && email == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("an abandoned attempt was not closed")
		}
		time.Sleep(50 * time.Millisecond)
	}
	if p := getPayment(t, api, staff, tenant, raffle.Id); p.Status != oapi.PaymentStatusOpen {
		t.Errorf("after an abandoned attempt = %+v", p)
	}

	// The list, newest first, a page at a time.
	all := listPayments(t, api, staff, tenant, "")
	if len(all) != 4 || all[0].Id != raffle.Id {
		t.Errorf("payments = %d, first %v", len(all), all[0].Id)
	}
	rec = call(t, api, staff, http.MethodGet, paymentsPath(tenant)+"?limit=3", nil)
	requireStatus(t, rec, http.StatusOK)
	page := decode[oapi.PaymentPage](t, rec)
	if len(page.Data) != 3 || page.Page.NextCursor == nil {
		t.Fatalf("first page = %+v", page.Page)
	}
	if rest := listPayments(t, api, staff, tenant, "?limit=3&cursor="+*page.Page.NextCursor); len(rest) != 1 || rest[0].Id != once.Id {
		t.Errorf("second page = %+v", rest)
	}
	if mine := listPayments(t, api, staff, tenant, "?person_id="+sam.Id.String()); len(mine) != 1 || mine[0].Id != once.Id {
		t.Errorf("Sam's payments = %+v", mine)
	}

	// Recorded in the audit log, by kind and amount, with nobody's details
	// and no token.
	counts := map[string]int{}
	for _, a := range auditActions(t, tenant, owner) {
		if strings.Contains(a, "@example.test") || strings.Contains(a, "Riley") || strings.Contains(a, "Spring") || strings.Contains(a, "NotARealToken") {
			t.Errorf("personal data or a token in the audit log: %s", a)
		}
		counts[strings.Fields(a)[0]]++
	}
	for action, want := range map[string]int{"payment_account.connected": 2, "payment.requested": 4, "payment.received": 2} {
		if counts[action] != want {
			t.Errorf("%s: %d in the audit log, want %d (%v)", action, counts[action], want, counts)
		}
	}

	// Another workspace sees none of it.
	other := newTeamOfKind(t, api, "Example Shop", oapi.TenantKindBusiness)
	requireError(t, call(t, api, other.people["owner"], http.MethodGet, paymentsPath(tenant)+"/"+once.Id.String(), nil), http.StatusNotFound, apierror.NotFound)
	requireError(t, call(t, api, other.people["owner"], http.MethodGet, paymentsPath(other.tenant.Id)+"/"+once.Id.String(), nil), http.StatusNotFound, apierror.NotFound)
	if got := listPayments(t, api, other.people["staff"], other.tenant.Id, ""); len(got) != 0 {
		t.Errorf("another workspace lists %d payments", len(got))
	}

	// Disconnecting: owners only; then no link can be paid and none is
	// made, until connected again.
	requireError(t, call(t, api, admin, http.MethodDelete, paymentAccountPath(tenant), nil), http.StatusForbidden, apierror.PermissionDenied)
	requireStatus(t, call(t, api, owner, http.MethodDelete, paymentAccountPath(tenant), nil), http.StatusNoContent)
	requireError(t, call(t, api, owner, http.MethodDelete, paymentAccountPath(tenant), nil), http.StatusNotFound, apierror.NotFound)
	if a := decode[oapi.PaymentAccount](t, call(t, api, staff, http.MethodGet, paymentAccountPath(tenant), nil)); a.Status != oapi.PaymentAccountStatusNotConnected {
		t.Errorf("after disconnecting: %+v", a)
	}
	if l := previewLink(t, api, payToken(t, raffle)); l.Status != oapi.PaymentLinkStatusExpired {
		t.Errorf("preview after disconnecting = %+v", l)
	}
	requireError(t, call(t, api, person{}, http.MethodPost, "/v1/payment/checkout", map[string]any{"token": payToken(t, raffle)}),
		http.StatusConflict, apierror.PaymentClosed)
	requireError(t, call(t, api, staff, http.MethodPost, paymentsPath(tenant),
		map[string]any{"amount_cents": 2500, "kind": "one_off", "description": "Donation"}), http.StatusConflict, apierror.PaymentAccountRequired)
	var tokens int
	if err := db.Superuser.QueryRow(t.Context(), "SELECT count(*) FROM payment_accounts WHERE tenant_id = $1 AND token_sealed IS NOT NULL", tenant).
		Scan(&tokens); err != nil || tokens != 0 {
		t.Errorf("%d tokens kept after disconnecting (%v)", tokens, err)
	}
}

// legacyStripePayment makes a payment as Stripe took them before Helcim
// (decision 0057), straight in the database, on a Stripe account
// disconnected when Helcim was connected: its events still arrive until
// step 4 of decision 0088 removes them. It returns the account's and the
// Checkout Session's ids.
func legacyStripePayment(t *testing.T, tenantID uuid.UUID, by person, kind oapi.PaymentKind, amountCents int64, description string,
	personID *uuid.UUID, membershipID *uuid.UUID,
) (paymentID uuid.UUID, account, session string) {
	t.Helper()
	ctx := t.Context()
	account = "acct_e2e" + strings.ReplaceAll(tenantID.String(), "-", "")
	var accountID uuid.UUID
	err := db.Superuser.QueryRow(ctx, `INSERT INTO payment_accounts (tenant_id, provider, provider_account_id, details_submitted, charges_enabled, connected_by, disconnected_at)
		VALUES ($1, 'stripe', $2, true, true, $3, now())
		ON CONFLICT (provider_account_id) DO UPDATE SET updated_at = now() RETURNING id`, tenantID, account, by.id).Scan(&accountID)
	if err != nil {
		t.Fatal(err)
	}
	session = "cs_e2e" + strings.ReplaceAll(uuid.NewString(), "-", "")
	var purposeKind *string
	if membershipID != nil {
		k := "membership"
		purposeKind = &k
	}
	err = db.Superuser.QueryRow(ctx, `INSERT INTO payments (tenant_id, account_id, person_id, kind, amount_cents, description, status, provider,
			checkout_session_id, checkout_url, expires_at, requested_by, purpose_kind, purpose_id)
		VALUES ($1, $2, $3, $4, $5, $6, 'open', 'stripe', $7, 'https://checkout.stripe.test/' || $7, now() + interval '1 day', $8, $9, $10)
		RETURNING id`, tenantID, accountID, personID, string(kind), amountCents, description, session, by.id, purposeKind, membershipID).Scan(&paymentID)
	if err != nil {
		t.Fatal(err)
	}
	return paymentID, account, session
}

// stripeEventAt sends an event to the webhook, signed as signature says.
func stripeEventAt(t *testing.T, api http.Handler, event map[string]any, signature func([]byte) string) *httptest.ResponseRecorder {
	t.Helper()
	body, err := json.Marshal(event)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/v1/webhooks/stripe", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Request-ID", "req-tenants")
	if signature != nil {
		req.Header.Set("Stripe-Signature", signature(body))
	}
	rec := httptest.NewRecorder()
	api.ServeHTTP(rec, req)
	return rec
}

func stripeEvent(t *testing.T, api http.Handler, event map[string]any) {
	t.Helper()
	rec := stripeEventAt(t, api, event, func(b []byte) string { return stripehook.Sign(b, testStripeSecret, time.Now()) })
	requireStatus(t, rec, http.StatusOK)
}

func newEvent(account, kind string, object map[string]any) map[string]any {
	return map[string]any{"id": "evt_" + strings.ReplaceAll(uuid.NewString(), "-", ""), "type": kind, "account": account,
		"created": time.Now().Unix(), "data": map[string]any{"object": object}}
}

// Payments Stripe took before Helcim are still recorded from Stripe's
// webhook (decision 0088, until step 4): paid, refunded, and the monthly
// ones renewed and cancelled.
func TestStripePaymentsBeforeHelcim(t *testing.T) {
	api := newAPI(t, auth.Options{})
	startMailWorker(t)
	tm := newTeamOfKind(t, api, "Example Food Bank", oapi.TenantKindCharity)
	owner, staff := tm.people["owner"], tm.people["staff"]
	tenant := tm.tenant.Id
	connectHelcim(t, api, owner, tenant)
	sam := addPerson(t, api, staff, tenant, map[string]any{"first_name": "Sam", "emails": []string{"sam@example.test"}})

	onceID, account, session := legacyStripePayment(t, tenant, staff, oapi.OneOff, 2500, "Spring appeal", &sam.Id, nil)
	// A Stripe link is shown as Stripe made it, and Helcim's account is
	// still the one connected.
	if p := getPayment(t, api, staff, tenant, onceID); p.CheckoutUrl == nil || !strings.HasPrefix(*p.CheckoutUrl, "https://checkout.stripe.test/") {
		t.Errorf("Stripe payment = %+v", p)
	}
	if a := decode[oapi.PaymentAccount](t, call(t, api, staff, http.MethodGet, paymentAccountPath(tenant), nil)); a.Status != oapi.PaymentAccountStatusActive {
		t.Errorf("account = %+v", a)
	}

	// The webhook takes only what Stripe signed, recently.
	completed := newEvent(account, "checkout.session.completed", map[string]any{
		"id": session, "mode": "payment", "payment_status": "paid", "payment_intent": "pi_once1",
		"customer_details": map[string]any{"email": "sam.other@example.test", "name": "Sam Lee"},
	})
	requireError(t, stripeEventAt(t, api, completed, nil), http.StatusForbidden, apierror.PermissionDenied)
	requireError(t, stripeEventAt(t, api, completed, func(b []byte) string { return stripehook.Sign(b, "whsec_wrong", time.Now()) }),
		http.StatusForbidden, apierror.PermissionDenied)
	requireError(t, stripeEventAt(t, api, completed, func(b []byte) string { return stripehook.Sign(b, testStripeSecret, time.Now().Add(-6*time.Minute)) }),
		http.StatusForbidden, apierror.PermissionDenied)
	// Paid, with what the payer told Stripe. Sent twice, it counts once.
	stripeEvent(t, api, completed)
	stripeEvent(t, api, completed)
	once := waitForPayment(t, api, staff, tenant, onceID, func(p oapi.Payment) bool { return p.Status == oapi.PaymentStatusPaid })
	if once.PaidAt == nil || once.CheckoutUrl != nil || once.PersonId == nil || *once.PersonId != sam.Id ||
		once.PayerEmail == nil || *once.PayerEmail != "sam.other@example.test" {
		t.Errorf("paid = %+v", once)
	}

	// A monthly one for no one: paying it adds the payer and starts the
	// monthly payments; the next month's is a new payment, once.
	monthlyID, _, monthlySession := legacyStripePayment(t, tenant, staff, oapi.Monthly, 1000, "Monthly giving", nil, nil)
	stripeEvent(t, api, newEvent(account, "checkout.session.completed", map[string]any{
		"id": monthlySession, "mode": "subscription", "payment_status": "paid", "subscription": "sub_monthly1",
		"invoice": "in_first1", "customer_details": map[string]any{"email": "riley@example.test", "name": "Riley Example"},
	}))
	monthly := waitForPayment(t, api, staff, tenant, monthlyID, func(p oapi.Payment) bool { return p.Status == oapi.PaymentStatusPaid })
	// Stripe's monthly payments are cancelled in Stripe, not from Writ.
	if monthly.SubscriptionStatus == nil || *monthly.SubscriptionStatus != oapi.SubscriptionStatusActive || monthly.PersonId == nil ||
		monthly.SubscriptionStoppable {
		t.Fatalf("monthly = %+v", monthly)
	}
	stripeEvent(t, api, newEvent(account, "invoice.paid", map[string]any{
		"id": "in_first1", "billing_reason": "subscription_create", "amount_paid": 1000, "subscription": "sub_monthly1"}))
	renewal := newEvent(account, "invoice.paid", map[string]any{
		"id": "in_second1", "billing_reason": "subscription_cycle", "amount_paid": 1000, "payment_intent": "pi_second1",
		"parent": map[string]any{"subscription_details": map[string]any{"subscription": "sub_monthly1"}}})
	stripeEvent(t, api, renewal)
	stripeEvent(t, api, newEvent(account, "invoice.paid", renewal["data"].(map[string]any)["object"].(map[string]any)))
	var rileys []oapi.Payment
	deadline := time.Now().Add(15 * time.Second)
	for len(rileys) < 2 && time.Now().Before(deadline) {
		rileys = listPayments(t, api, staff, tenant, "?person_id="+monthly.PersonId.String())
		time.Sleep(50 * time.Millisecond)
	}
	time.Sleep(300 * time.Millisecond)
	rileys = listPayments(t, api, staff, tenant, "?person_id="+monthly.PersonId.String())
	if len(rileys) != 2 || rileys[0].Kind != oapi.Monthly || rileys[0].RequestedBy != nil || rileys[0].Status != oapi.PaymentStatusPaid {
		t.Errorf("Riley's payments = %+v", rileys)
	}

	// Refunds and cancelling happen in Stripe; Writ records them.
	stripeEvent(t, api, newEvent(account, "charge.refunded", map[string]any{"payment_intent": "pi_once1", "amount_refunded": 2500}))
	waitForPayment(t, api, staff, tenant, onceID, func(p oapi.Payment) bool { return p.Status == oapi.PaymentStatusRefunded && p.RefundedCents == 2500 })
	stripeEvent(t, api, newEvent(account, "customer.subscription.deleted", map[string]any{"id": "sub_monthly1"}))
	waitForPayment(t, api, staff, tenant, monthlyID, func(p oapi.Payment) bool {
		return p.SubscriptionStatus != nil && *p.SubscriptionStatus == oapi.SubscriptionStatusCancelled
	})

	// Events for accounts no one has, or of kinds Writ does not use, are
	// taken and ignored; a body that is not an event is not.
	stripeEvent(t, api, newEvent("acct_nobody1", "checkout.session.completed", map[string]any{"id": "cs_nobody1"}))
	stripeEvent(t, api, newEvent(account, "payout.paid", map[string]any{"id": "po_1"}))
	requireError(t, stripeEventAt(t, api, map[string]any{"type": "account.updated"}, func(b []byte) string {
		return stripehook.Sign(b, testStripeSecret, time.Now())
	}), http.StatusBadRequest, apierror.BadRequest)
	// A Stripe account's events never connect it again over Helcim's.
	stripeEvent(t, api, newEvent(account, "account.updated", map[string]any{"id": account, "charges_enabled": true, "details_submitted": true}))
	time.Sleep(300 * time.Millisecond)
	if a := decode[oapi.PaymentAccount](t, call(t, api, staff, http.MethodGet, paymentAccountPath(tenant), nil)); a.Status != oapi.PaymentAccountStatusActive ||
		a.TokenHint == nil || *a.TokenHint != "0000" {
		t.Errorf("account after Stripe's event = %+v", a)
	}
}
