// Package e2e tests the API from the outside: real router, real
// PostgreSQL (through dbtest), and a fake identity provider. Nothing is
// stubbed between the HTTP request and the database.
package e2e

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"

	"github.com/Writ-HQ/writ/api/internal/activities"
	"github.com/Writ-HQ/writ/api/internal/apierror"
	"github.com/Writ-HQ/writ/api/internal/apikeys"
	"github.com/Writ-HQ/writ/api/internal/assist"
	"github.com/Writ-HQ/writ/api/internal/auditlog"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/auth/authdb"
	"github.com/Writ-HQ/writ/api/internal/auth/authtest"
	"github.com/Writ-HQ/writ/api/internal/billing"
	"github.com/Writ-HQ/writ/api/internal/breaches"
	"github.com/Writ-HQ/writ/api/internal/cases"
	"github.com/Writ-HQ/writ/api/internal/contacts"
	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/database/dbtest"
	"github.com/Writ-HQ/writ/api/internal/errtrack"
	"github.com/Writ-HQ/writ/api/internal/exports"
	"github.com/Writ-HQ/writ/api/internal/files"
	"github.com/Writ-HQ/writ/api/internal/forms"
	"github.com/Writ-HQ/writ/api/internal/gatherings"
	"github.com/Writ-HQ/writ/api/internal/geo"
	"github.com/Writ-HQ/writ/api/internal/health"
	"github.com/Writ-HQ/writ/api/internal/httpserver"
	"github.com/Writ-HQ/writ/api/internal/imports"
	"github.com/Writ-HQ/writ/api/internal/jobs"
	"github.com/Writ-HQ/writ/api/internal/mailboxes"
	"github.com/Writ-HQ/writ/api/internal/memberships"
	"github.com/Writ-HQ/writ/api/internal/messaging"
	"github.com/Writ-HQ/writ/api/internal/oapi"
	"github.com/Writ-HQ/writ/api/internal/payments"
	"github.com/Writ-HQ/writ/api/internal/petitions"
	"github.com/Writ-HQ/writ/api/internal/platform"
	"github.com/Writ-HQ/writ/api/internal/shifts"
	"github.com/Writ-HQ/writ/api/internal/social"
	"github.com/Writ-HQ/writ/api/internal/starter"
	"github.com/Writ-HQ/writ/api/internal/tasks"
	"github.com/Writ-HQ/writ/api/internal/tenants"
	"github.com/Writ-HQ/writ/api/internal/timeline"
	"github.com/Writ-HQ/writ/api/internal/today"
	"github.com/Writ-HQ/writ/api/internal/webhooks"
)

var db *dbtest.DB

// testFiles is where the API and the worker keep import and export files
// in these tests, as FILES_DIR does in development.
var testFiles *files.Dir

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "writ-e2e-files-")
	if err != nil {
		panic(err)
	}
	if testFiles, err = files.NewDir(dir); err != nil {
		panic(err)
	}
	if testBilling, err = billing.NewStandIn(filepath.Join(dir, "billing")); err != nil {
		panic(err)
	}
	if testPayments, err = payments.NewStandIn(filepath.Join(dir, "payments")); err != nil {
		panic(err)
	}
	if testPaymentSealer, err = payments.NewSealer([]byte("e2e-payments-key-0000000000000000")[:payments.KeySize]); err != nil {
		panic(err)
	}
	code := dbtest.Run(m, &db)
	_ = os.RemoveAll(dir)
	os.Exit(code)
}

// testAPI is the API wired the way cmd/server wires it, against a fake
// identity provider and with a clock the test controls.
type testAPI struct {
	http.Handler
	idp *authtest.Provider

	mu  sync.Mutex
	now time.Time
	// caseNow, when set, is the time the cases module (and so Today) works
	// at, apart from the clock sign-ins are checked on.
	caseNow time.Time
	// closed are the accounts closed at the identity provider, by subject;
	// providerDown makes closing there fail.
	closed       []string
	providerDown bool
}

// CloseAccount stands in for closing an account at Zitadel (decision
// 0078): it implements platform.Provider.
func (a *testAPI) CloseAccount(_ context.Context, subject string, _ uuid.UUID) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.providerDown {
		return errors.New("e2e: the identity provider is down")
	}
	a.closed = append(a.closed, subject)
	return nil
}

func (a *testAPI) Now() time.Time {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.now
}

// CaseNow is the cases module's clock: caseNow if a test has set it, or
// else the real time.
func (a *testAPI) CaseNow() time.Time {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.caseNow.IsZero() {
		return time.Now()
	}
	return a.caseNow
}

// SetCaseClock puts the cases module at t.
func (a *testAPI) SetCaseClock(t time.Time) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.caseNow = t
}

func (a *testAPI) Advance(d time.Duration) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.now = a.now.Add(d)
}

func newAPI(t *testing.T, opts auth.Options) *testAPI {
	t.Helper()
	return newAPIWith(t, opts, tenants.Options{})
}

// newAPIWith is newAPI with tenant options, and with removed run after the
// server's own hooks whenever a member leaves or is removed.
func newAPIWith(t *testing.T, opts auth.Options, tenantOpts tenants.Options, removed ...tenants.MemberRemovedHook) *testAPI {
	t.Helper()
	return newAPIFull(t, opts, tenantOpts, linkStore{testFiles}, removed...)
}

// newAPIFull is newAPIWith with the file store the API uses: newAPIWith's
// gives download links, as S3 does; testFiles alone has none, so the API
// sends files itself.
func newAPIFull(t *testing.T, opts auth.Options, tenantOpts tenants.Options, store files.Store, removed ...tenants.MemberRemovedHook) *testAPI {
	t.Helper()
	api := &testAPI{idp: authtest.NewProvider(t), now: time.Now()}
	logger := slog.New(slog.DiscardHandler)

	opts.Profiles = auth.NewUserinfoClient(api.idp.Issuer(), nil, api.Now)
	opts.Now = api.Now
	// As the server with OIDC_INTROSPECTION_CLIENT_ID (decision 0069).
	authenticator := auth.NewService(auth.NewIntrospector(auth.NewVerifier(auth.VerifierConfig{
		Issuer:   api.idp.Issuer(),
		Audience: authtest.Audience,
		JWKSURL:  api.idp.JWKSURL(),
		Now:      api.Now,
	}), auth.IntrospectionConfig{
		URL: api.idp.IntrospectionURL(), ClientID: authtest.IntrospectionClientID, ClientSecret: authtest.IntrospectionSecret, Now: api.Now,
	}), db.App, opts)
	// Workspace API keys act as the member who made them (decision 0056).
	apiKeyService := apikeys.NewService(db.App, authenticator)
	if tenantOpts.EmailInvitations && tenantOpts.Inserter == nil {
		tenantOpts.Inserter = inserter(t)
	}
	tenantService := tenants.NewService(db.App, tenantOpts).WithSetup(starter.Applier{})
	// Webhooks reach the test's own servers, on 127.0.0.1 (decision 0059).
	webhookService := webhooks.NewService(db.App, inserter(t), testWebhookSealer(t), true)
	caseService := cases.NewServiceWithClock(db.App, api.CaseNow).WithEvents(webhookService)
	taskService := tasks.NewServiceWithClock(db.App, api.CaseNow)
	// As the server: a store with links stands for S3, whose documents
	// wait for the malware scan; the folder has none.
	_, folder := store.(*files.Dir)
	caseService.WithFiles(store, !folder)
	caseService.WithInbound(inboundDomain)
	caseService.WithChangeHook(assist.QueueCaseAgent(inserter(t), api.CaseNow))
	contactService := contacts.NewService(db.App, testErasureKey).WithEvents(webhookService)
	contactService.OnMerge(cases.MovePersonCases)
	contactService.OnMerge(social.MovePersonThreads)
	contactService.OnMerge(activities.MovePersonActivities)
	contactService.OnMerge(tasks.MovePersonTasks)
	contactService.OnMerge(payments.MovePersonPayments)
	contactService.OnMerge(memberships.MovePersonMemberships)
	contactService.OnMerge(shifts.MovePersonShifts)
	contactService.OnMerge(petitions.MovePersonPetitions)
	contactService.OnMerge(mailboxes.MovePersonEmails)
	eventService := gatherings.NewService(db.App, inserter(t), webhookService, true).WithClock(api.CaseNow)
	contactService.OnMerge(eventService.MovePersonEvents)
	tenantService.OnMemberRemoved(contacts.UnassignMember)
	tenantService.OnMemberRemoved(tasks.UnassignMember)
	tenantService.OnMemberRemoved(mailboxes.DisconnectMember)
	// Own mailboxes (decision 0086) may reach the test's own servers.
	mailboxService := mailboxes.NewService(db.App, inserter(t), testMailboxSealer(t), true, logger)
	for _, hook := range removed {
		tenantService.OnMemberRemoved(hook)
	}
	mailService := messaging.NewService(db.App, inserter(t), true).WithFiles(store).WithEvents(webhookService)
	mailService.WithReservedDomains("mail.writ.test").WithSendingDomains(true)
	formService := forms.NewService(db.App, inserter(t), true).WithFiles(store).WithEvents(webhookService)
	socialService := social.NewService(db.App, inserter(t), socialOptionsWith(t, store))
	paymentService := payments.NewService(db.App, inserter(t), payments.Options{
		Provider: testPayments, Sealer: testPaymentSealer, WebURL: "https://app.example.test",
	})
	memberService := memberships.NewService(db.App, paymentService, webhookService).WithClock(api.CaseNow)
	paymentService.WhenPaid(memberService.OnPaid)
	api.Handler = httpserver.NewRouter(logger, authenticator, tenantService, httpserver.Handlers{
		Health:   health.New(logger),
		Account:  auth.NewHandler(auth.NewAccounts(db.App)).WithWorkspaceCreation(tenantService.Creation).WithSessionEnding(true),
		Starter:  starter.NewHandler(tenantService.MayCreateKind),
		Tenants:  tenants.NewHandler(tenantService),
		Contacts: contacts.NewHandler(contactService),
		Cases:    cases.NewHandler(caseService),
		Today: today.NewHandler(caseService, taskService).WithSetup(today.Setup{
			People: contactService, Team: tenantService, Social: socialService, Forms: formService, Mailings: mailService,
		}).WithMemberships(memberService),
		Audit:    auditlog.NewHandler(db.App),
		Imports:  imports.NewHandler(imports.NewService(db.App, inserter(t), testErasureKey, store)),
		Exports:  exports.NewHandler(exports.NewService(db.App, inserter(t), store)),
		Mail:     messaging.NewHandler(mailService),
		Forms:    forms.NewHandler(formService),
		Social:   social.NewHandler(socialService),
		Payments: payments.NewHandler(paymentService),
		Billing: billing.NewHandler(billing.NewService(db.App, inserter(t), billing.Options{
			Provider: testBilling, Plans: testBillingPlans, WebhookVerifier: testBillingVerifier,
		})),
		Activity:  activities.NewHandler(activities.NewService(db.App)),
		Timeline:  timeline.NewHandler(timeline.NewService(db.App)),
		Tasks:     tasks.NewHandler(taskService),
		Members:   memberships.NewHandler(memberService),
		APIKeys:   apikeys.NewHandler(apiKeyService),
		Webhooks:  webhooks.NewHandler(webhookService),
		Mailboxes: mailboxes.NewHandler(mailboxService),
		Shifts:    shifts.NewHandler(shifts.NewService(db.App, inserter(t), webhookService, true).WithClock(api.CaseNow)),
		Petitions: petitions.NewHandler(petitions.NewService(db.App, inserter(t), webhookService, true).WithClock(api.CaseNow)),
		Events:    gatherings.NewHandler(eventService),
		Places:    geo.NewHandler(geo.NewService(db.App)),
		Breaches:  breaches.NewHandler(breaches.NewServiceWithClock(db.App, inserter(t), true, api.CaseNow)),
		Assist: assist.NewHandler(assist.NewService(db.App, inserter(t), true).WithClock(api.CaseNow).WithIntake(assist.IntakeServices{
			Tenants: tenantService, People: contactService, Cases: caseService,
		}).WithBriefing(true).WithCaseAgent(assist.CaseAgentServices{
			Tenants: tenantService, People: contactService, Cases: caseService, Mail: mailboxService,
		}).WithPlans(assist.PlanServices{People: contactService, Cases: caseService, Tasks: taskService, Mail: mailboxService})),
		Platform: platform.NewHandler(db.App, fakeConfirmer{}, inserter(t)).WithAccounts(tenantService, api).WithSystem(platform.System{
			Providers: []platform.ProviderMode{{Name: oapi.AdminProviderNameFiles, Mode: "folder"}},
			Jobs:      riverClient(t),
		}),
		Errors: errtrack.NewHandler(db.App, testErrorReportKey, "test"),
	}, httpserver.Options{APIKeys: apiKeyService})
	return api
}

func getMe(t *testing.T, api http.Handler, token string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/v1/me", nil)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	api.ServeHTTP(rec, req)
	return rec
}

// me calls GET /v1/me and requires 200.
func me(t *testing.T, api http.Handler, token string) oapi.CurrentUser {
	t.Helper()
	rec := getMe(t, api, token)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /v1/me = %d (%s), want 200", rec.Code, rec.Body.String())
	}
	return decode[oapi.CurrentUser](t, rec)
}

func decode[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()
	var v T
	dec := json.NewDecoder(rec.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&v); err != nil {
		t.Fatalf("decoding %q: %v", rec.Body.String(), err)
	}
	return v
}

func newSubject() string { return "idp|" + uuid.NewString() }

func countUsers(t *testing.T, subject string) int {
	t.Helper()
	var n int
	err := db.Superuser.QueryRow(t.Context(), "SELECT count(*) FROM users WHERE external_auth_id = $1", subject).Scan(&n)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// events returns the user's security event types, oldest first, read the
// way the user themselves would read them.
func events(t *testing.T, userID uuid.UUID) []string {
	t.Helper()
	var types []string
	err := database.WithUser(t.Context(), db.App, userID, func(tx pgx.Tx) error {
		rows, err := authdb.New(tx).ListSecurityEventsForCurrentUser(t.Context(), 100)
		for _, row := range rows {
			if row.UserID != userID || string(row.Metadata) != "{}" {
				t.Errorf("unexpected event %+v", row)
			}
			types = append(types, row.EventType)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	slices.Reverse(types)
	return types
}

var samProfile = authtest.Profile{
	Email: "sam.example@example.test", EmailVerified: true, Name: "Sam Example", Locale: "fr-CA",
}

func TestFirstRequestCreatesTheUserWithTheProviderProfile(t *testing.T) {
	api := newAPI(t, auth.Options{})
	subject := newSubject()
	api.idp.SetProfile(subject, samProfile)
	// Profile claims in the access token itself are not used.
	token := api.idp.Sign(t, authtest.Token{Subject: subject, Extra: map[string]any{
		"email": "from.the.token@example.test", "email_verified": true, "name": "From The Token",
	}})

	first := me(t, api, token)
	if first.Email == nil || *first.Email != samProfile.Email || first.DisplayName != samProfile.Name || first.Locale != "fr" {
		t.Errorf("body = %+v, want the profile from userinfo with locale fr", first)
	}
	if n := countUsers(t, subject); n != 1 {
		t.Fatalf("%d users for the subject, want 1", n)
	}

	// Later requests return the same user without asking the provider.
	api.idp.SetProfile(subject, authtest.Profile{Email: "new.address@example.test", EmailVerified: true, Name: "New Name"})
	for range 3 {
		again := me(t, api, token)
		if again.Id != first.Id || *again.Email != *first.Email || again.DisplayName != first.DisplayName {
			t.Errorf("a later request returned %+v, want the stored profile", again)
		}
	}
	if calls := api.idp.UserinfoCalls(); calls != 1 {
		t.Errorf("userinfo was called %d times, want 1", calls)
	}
	if got := events(t, first.Id); !slices.Equal(got, []string{"user.provisioned"}) {
		t.Errorf("security events = %v, want only user.provisioned", got)
	}
}

func TestProfileIsRefreshedAfter24Hours(t *testing.T) {
	api := newAPI(t, auth.Options{})
	subject := newSubject()
	api.idp.SetProfile(subject, samProfile)
	token := func() string {
		return api.idp.Sign(t, authtest.Token{Subject: subject, Expiry: time.Now().Add(100 * time.Hour)})
	}
	first := me(t, api, token())

	api.idp.SetProfile(subject, authtest.Profile{Email: "sam.renamed@example.test", EmailVerified: true, Name: "Sam Renamed", Locale: "en"})

	api.Advance(23 * time.Hour)
	if got := me(t, api, token()); got.DisplayName != samProfile.Name || api.idp.UserinfoCalls() != 1 {
		t.Errorf("after 23 hours: name %q and %d userinfo calls, want the stored profile and 1 call", got.DisplayName, api.idp.UserinfoCalls())
	}

	api.Advance(2 * time.Hour)
	got := me(t, api, token())
	if got.Id != first.Id || *got.Email != "sam.renamed@example.test" || got.DisplayName != "Sam Renamed" || got.Locale != "en" {
		t.Errorf("after 25 hours: %+v, want the refreshed profile", got)
	}
	if calls := api.idp.UserinfoCalls(); calls != 2 {
		t.Errorf("userinfo was called %d times, want 2", calls)
	}
	if got := events(t, first.Id); !slices.Equal(got, []string{"user.provisioned", "profile.email_changed"}) {
		t.Errorf("security events = %v, want user.provisioned then profile.email_changed", got)
	}
}

// Until the provider says the email is verified, it asks again after a
// few minutes rather than a day, so verifying shows up quickly (decision
// 0067: self-service needs a verified email).
func TestAnUnverifiedEmailIsCheckedAgainSooner(t *testing.T) {
	api := newAPI(t, auth.Options{})
	subject := newSubject()
	api.idp.SetProfile(subject, authtest.Profile{Email: "sam.example@example.test", Name: "Sam Example"})
	token := func() string {
		return api.idp.Sign(t, authtest.Token{Subject: subject, Expiry: time.Now().Add(100 * time.Hour)})
	}
	if got := me(t, api, token()); got.Email != nil {
		t.Fatalf("email = %q before it is verified, want none", *got.Email)
	}

	api.idp.SetProfile(subject, authtest.Profile{Email: "sam.example@example.test", EmailVerified: true, Name: "Sam Example"})
	api.Advance(4 * time.Minute)
	if got := me(t, api, token()); got.Email != nil || api.idp.UserinfoCalls() != 1 {
		t.Errorf("after 4 minutes: email %v and %d userinfo calls, want the stored profile and 1 call", got.Email, api.idp.UserinfoCalls())
	}
	api.Advance(2 * time.Minute)
	if got := me(t, api, token()); got.Email == nil || *got.Email != "sam.example@example.test" {
		t.Errorf("after 6 minutes: email %v, want the verified address", got.Email)
	}
	// Verified, it is back to once a day.
	api.Advance(time.Hour)
	me(t, api, token())
	if calls := api.idp.UserinfoCalls(); calls != 2 {
		t.Errorf("userinfo was called %d times, want 2", calls)
	}
}

func TestOnlyAVerifiedEmailIsStored(t *testing.T) {
	api := newAPI(t, auth.Options{})

	t.Run("an unverified address on first sight is not stored", func(t *testing.T) {
		subject := newSubject()
		api.idp.SetProfile(subject, authtest.Profile{Email: "unverified@example.test", EmailVerified: false, Name: "Sam Example"})
		got := me(t, api, api.idp.Sign(t, authtest.Token{Subject: subject}))
		if got.Email != nil || got.DisplayName != "Sam Example" {
			t.Errorf("body = %+v, want the name but no email", got)
		}
	})

	t.Run("an unverified address does not replace a verified one", func(t *testing.T) {
		subject := newSubject()
		api.idp.SetProfile(subject, samProfile)
		token := api.idp.Sign(t, authtest.Token{Subject: subject, Expiry: time.Now().Add(100 * time.Hour)})
		first := me(t, api, token)

		api.idp.SetProfile(subject, authtest.Profile{Email: "unverified@example.test", EmailVerified: false, Name: "Sam Example"})
		api.Advance(25 * time.Hour)
		got := me(t, api, token)
		if got.Email == nil || *got.Email != samProfile.Email {
			t.Errorf("the verified address was replaced or dropped: %+v", got)
		}
		if got := events(t, first.Id); !slices.Equal(got, []string{"user.provisioned"}) {
			t.Errorf("security events = %v, want no email change", got)
		}
	})
}

func TestAProfileWithNothingInItLeavesTheUserUsable(t *testing.T) {
	api := newAPI(t, auth.Options{})
	got := me(t, api, api.idp.Sign(t, authtest.Token{Subject: newSubject()}))
	if got.Email != nil || got.DisplayName != "" || got.Locale != "en" {
		t.Errorf("body = %+v, want no email, no name and locale en", got)
	}
}

func TestUserinfoFailureDoesNotFailTheRequest(t *testing.T) {
	api := newAPI(t, auth.Options{})
	subject := newSubject()
	api.idp.SetProfile(subject, samProfile)
	token := api.idp.Sign(t, authtest.Token{Subject: subject})

	api.idp.SetUserinfoDown(true)
	first := me(t, api, token)
	if first.Email != nil || first.DisplayName != "" {
		t.Errorf("body = %+v, want an empty profile while userinfo is down", first)
	}
	// It is not retried on every request...
	me(t, api, token)
	me(t, api, token)
	if calls := api.idp.UserinfoCalls(); calls != 1 {
		t.Errorf("userinfo was called %d times while failing, want 1", calls)
	}

	// ...but it is retried later, and then the profile arrives.
	api.idp.SetUserinfoDown(false)
	api.Advance(2 * time.Minute)
	got := me(t, api, token)
	if got.Id != first.Id || got.Email == nil || *got.Email != samProfile.Email {
		t.Errorf("after userinfo recovered: %+v, want the profile", got)
	}

	t.Run("a stored profile survives a failed refresh", func(t *testing.T) {
		api.idp.SetUserinfoDown(true)
		api.Advance(25 * time.Hour)
		long := api.idp.Sign(t, authtest.Token{Subject: subject, Expiry: time.Now().Add(100 * time.Hour)})
		got := me(t, api, long)
		if got.Email == nil || *got.Email != samProfile.Email || got.DisplayName != samProfile.Name {
			t.Errorf("a failed refresh changed the stored profile: %+v", got)
		}
	})
}

func TestUserinfoForAnotherSubjectIsNotUsed(t *testing.T) {
	api := newAPI(t, auth.Options{})
	subject := newSubject()
	api.idp.SetProfile(subject, samProfile)

	// A verifier-valid token whose userinfo answers for someone else
	// cannot happen with an honest provider; the check exists anyway.
	// Here it is exercised through a profile source that lies.
	authenticator := auth.NewService(auth.NewVerifier(auth.VerifierConfig{
		Issuer: api.idp.Issuer(), Audience: authtest.Audience, JWKSURL: api.idp.JWKSURL(),
	}), db.App, auth.Options{Profiles: lyingProfiles{}})

	user, err := authenticator.Authenticate(t.Context(), api.idp.Sign(t, authtest.Token{Subject: subject}))
	if err != nil {
		t.Fatalf("Authenticate() error = %v", err)
	}
	if user.Email != nil || user.DisplayName != "" {
		t.Errorf("a profile for another subject was stored: %+v", user.ID)
	}
}

type lyingProfiles struct{}

func (lyingProfiles) Profile(context.Context, string) (auth.Profile, error) {
	return auth.Profile{Subject: "idp|someone-else", Email: new("someone.else@example.test"), Name: new("Someone Else")}, nil
}

func TestConcurrentFirstRequestsCreateOneUserAndCallUserinfoOnce(t *testing.T) {
	api := newAPI(t, auth.Options{})
	subject := newSubject()
	api.idp.SetProfile(subject, samProfile)
	api.idp.SetUserinfoDelay(100 * time.Millisecond)
	token := api.idp.Sign(t, authtest.Token{Subject: subject})

	results := make(chan oapi.CurrentUser, 20)
	var wg sync.WaitGroup
	for range 20 {
		wg.Go(func() {
			rec := getMe(t, api, token)
			if rec.Code != http.StatusOK {
				t.Errorf("status = %d, want 200", rec.Code)
				return
			}
			results <- decode[oapi.CurrentUser](t, rec)
		})
	}
	wg.Wait()
	close(results)

	ids := map[uuid.UUID]bool{}
	for got := range results {
		ids[got.Id] = true
		// Every one of them sees the synced profile, not an empty one.
		if got.Email == nil || got.DisplayName != samProfile.Name {
			t.Errorf("a concurrent request saw an unsynced profile: %+v", got)
		}
	}
	if len(ids) != 1 || countUsers(t, subject) != 1 {
		t.Errorf("20 concurrent first requests produced %d ids and %d rows, want 1 and 1", len(ids), countUsers(t, subject))
	}
	if calls := api.idp.UserinfoCalls(); calls != 1 {
		t.Errorf("20 concurrent first requests called userinfo %d times, want 1", calls)
	}
}

// Access tokens live for an hour. A session is therefore a series of
// tokens for the same user, each refused soon after it expires.
func TestShortLivedTokens(t *testing.T) {
	api := newAPI(t, auth.Options{})
	subject := newSubject()
	api.idp.SetProfile(subject, samProfile)
	hourToken := func() string {
		return api.idp.Sign(t, authtest.Token{Subject: subject, IssuedAt: api.Now(), Expiry: api.Now().Add(time.Hour)})
	}

	first := hourToken()
	user := me(t, api, first)

	api.Advance(59 * time.Minute)
	if got := me(t, api, first); got.Id != user.Id {
		t.Errorf("at 59 minutes: id = %s, want %s", got.Id, user.Id)
	}

	// Past the hour, and past the 30 seconds allowed for clock
	// differences, it is an ordinary 401: the client refreshes the token.
	api.Advance(2 * time.Minute)
	rec := getMe(t, api, first)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("at 61 minutes: status = %d, want 401", rec.Code)
	}
	if body := decode[oapi.Error](t, rec); body.Code != apierror.Unauthenticated {
		t.Errorf("code = %q, want unauthenticated", body.Code)
	}

	// The next token is the same user, with nothing created or re-fetched.
	second := hourToken()
	if got := me(t, api, second); got.Id != user.Id || got.Email == nil || *got.Email != samProfile.Email {
		t.Errorf("with a fresh token: %+v, want the same user and profile", got)
	}
	if n := countUsers(t, subject); n != 1 {
		t.Errorf("%d users for the subject, want 1", n)
	}
	if calls := api.idp.UserinfoCalls(); calls != 1 {
		t.Errorf("userinfo was called %d times across two tokens, want 1", calls)
	}
	if fetches := api.idp.Fetches(); fetches != 2 {
		// One at the start and one when the keys passed an hour old; a
		// new token by itself causes none.
		t.Errorf("the keys were fetched %d times, want 2", fetches)
	}

	// A day of hourly tokens: the profile is refreshed once, with
	// whichever token is current when it falls due.
	for range 25 {
		api.Advance(time.Hour)
		me(t, api, hourToken())
	}
	if calls := api.idp.UserinfoCalls(); calls != 2 {
		t.Errorf("userinfo was called %d times over 26 hours, want 2", calls)
	}
}

// setDisabled disables or re-enables a user the way an operator does until
// admin tooling exists: as the owner role, acting for that user.
func setDisabled(t *testing.T, userID uuid.UUID, disabled bool) {
	t.Helper()
	err := database.WithUser(t.Context(), db.Owner, userID, func(tx pgx.Tx) error {
		sql := "UPDATE users SET disabled_at = NULL WHERE id = $1"
		if disabled {
			sql = "UPDATE users SET disabled_at = now() WHERE id = $1"
		}
		tag, err := tx.Exec(t.Context(), sql, userID)
		if err == nil && tag.RowsAffected() != 1 {
			t.Errorf("changed %d users, want 1", tag.RowsAffected())
		}
		return err
	})
	if err != nil {
		t.Fatalf("setting disabled=%v: %v", disabled, err)
	}
}

func TestDisabledAccountIsRefusedOnTheNextRequest(t *testing.T) {
	api := newAPI(t, auth.Options{})
	subject := newSubject()
	api.idp.SetProfile(subject, samProfile)
	// One token throughout: it stays perfectly valid, which is the point.
	token := api.idp.Sign(t, authtest.Token{Subject: subject, Expiry: time.Now().Add(100 * time.Hour)})
	user := me(t, api, token)

	setDisabled(t, user.Id, true)

	for range 2 {
		rec := getMe(t, api, token)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("status = %d, want 401", rec.Code)
		}
		if body := decode[oapi.Error](t, rec); body.Code != apierror.AccountDisabled {
			t.Errorf("code = %q, want account_disabled", body.Code)
		}
	}

	// Nothing is done on behalf of a disabled account: even a profile due
	// for a refresh is not fetched.
	api.Advance(25 * time.Hour)
	if rec := getMe(t, api, token); rec.Code != http.StatusUnauthorized {
		t.Errorf("status after 25 hours = %d, want 401", rec.Code)
	}
	if calls := api.idp.UserinfoCalls(); calls != 1 {
		t.Errorf("userinfo was called %d times, want only the first sync", calls)
	}

	// Another user is unaffected.
	other := newSubject()
	me(t, api, api.idp.Sign(t, authtest.Token{Subject: other, Expiry: api.Now().Add(time.Hour)}))

	setDisabled(t, user.Id, false)
	if got := me(t, api, token); got.Id != user.Id {
		t.Errorf("after re-enabling: id = %s, want %s", got.Id, user.Id)
	}

	if got := events(t, user.Id); !slices.Equal(got, []string{"user.provisioned", "account.disabled", "account.enabled"}) {
		t.Errorf("security events = %v, want provisioned, disabled, enabled", got)
	}
}

func TestMFA(t *testing.T) {
	// The method values here are this test's own. What a real provider
	// puts in the claim must be read from one of its tokens.
	api := newAPI(t, auth.Options{RequireMFA: true, MFAMethods: []string{"test-mfa", "test-otp"}})
	subject := newSubject()
	api.idp.SetProfile(subject, samProfile)
	sign := func(amr any) string {
		tok := authtest.Token{Subject: subject}
		if amr != nil {
			tok.Extra = map[string]any{"amr": amr}
		}
		return api.idp.Sign(t, tok)
	}

	for name, amr := range map[string]any{
		"no claim":           nil,
		"a single factor":    []string{"test-pwd"},
		"an empty list":      []string{},
		"a similar value":    []string{"test-mfa-not"},
		"a different casing": []string{"TEST-MFA"},
	} {
		t.Run("rejected: "+name, func(t *testing.T) {
			rec := getMe(t, api, sign(amr))
			if rec.Code != http.StatusUnauthorized {
				t.Fatalf("status = %d, want 401", rec.Code)
			}
			if body := decode[oapi.Error](t, rec); body.Code != apierror.MFARequired {
				t.Errorf("code = %q, want mfa_required", body.Code)
			}
		})
	}

	// The user exists, so the rejection can be recorded against them, but
	// their profile was not fetched and the event is written once, not
	// once per attempt.
	var userID uuid.UUID
	err := db.Superuser.QueryRow(t.Context(), "SELECT id FROM users WHERE external_auth_id = $1", subject).Scan(&userID)
	if err != nil {
		t.Fatalf("the rejected user was not provisioned: %v", err)
	}
	if got := events(t, userID); !slices.Equal(got, []string{"user.provisioned", "auth.mfa_required"}) {
		t.Errorf("security events = %v, want user.provisioned and one auth.mfa_required", got)
	}
	if calls := api.idp.UserinfoCalls(); calls != 0 {
		t.Errorf("userinfo was called %d times for rejected tokens, want 0", calls)
	}

	api.Advance(11 * time.Minute)
	getMe(t, api, sign([]string{"test-pwd"}))
	if got := events(t, userID); len(got) != 3 {
		t.Errorf("after 11 minutes a new rejection was not recorded: %v", got)
	}

	for name, amr := range map[string]any{
		"an accepted method":             []string{"test-pwd", "test-mfa"},
		"another accepted method":        []string{"test-otp"},
		"an accepted method as a string": "test-mfa",
	} {
		t.Run("accepted: "+name, func(t *testing.T) {
			if got := me(t, api, sign(amr)); got.Id != userID {
				t.Errorf("id = %s, want %s", got.Id, userID)
			}
		})
	}

	t.Run("not required by default", func(t *testing.T) {
		open := newAPI(t, auth.Options{})
		me(t, open, open.idp.Sign(t, authtest.Token{Subject: newSubject()}))
	})
}

func TestInvalidTokensGet401AndCreateNoUser(t *testing.T) {
	api := newAPI(t, auth.Options{})
	idp := api.idp
	subject := newSubject()
	valid := idp.Sign(t, authtest.Token{Subject: subject})
	parts := strings.Split(valid, ".")

	tests := map[string]string{
		"missing":        "",
		"expired":        idp.Sign(t, authtest.Token{Subject: subject, Expiry: time.Now().Add(-5 * time.Minute)}),
		"wrong audience": idp.Sign(t, authtest.Token{Subject: subject, Audience: []string{"another-api"}}),
		"wrong issuer":   idp.Sign(t, authtest.Token{Subject: subject, Issuer: "https://someone-else.example.test"}),
		"tampered":       parts[0] + "." + parts[1] + "x." + parts[2],
		"forged":         idp.Sign(t, authtest.Token{Subject: subject, Key: authtest.NewKey(t)}),
		"not a token":    "not-a-token",
	}
	for name, token := range tests {
		t.Run(name, func(t *testing.T) {
			rec := getMe(t, api, token)
			if rec.Code != http.StatusUnauthorized {
				t.Fatalf("status = %d, want 401", rec.Code)
			}
			if rec.Header().Get("WWW-Authenticate") == "" || rec.Header().Get("Content-Type") != "application/json" {
				t.Errorf("headers = %v, want a Bearer challenge and a JSON body", rec.Header())
			}
			body := decode[oapi.Error](t, rec)
			// Every rejection looks the same from outside.
			if body.Code != apierror.Unauthenticated || body.Message != "Authentication is required." ||
				body.RequestId == "" || body.Details != nil {
				t.Errorf("body = %+v, want the standard unauthenticated error", body)
			}
		})
	}
	if n := countUsers(t, subject); n != 0 {
		t.Errorf("rejected tokens created %d users", n)
	}

	// The baseline token really was valid, so the cases above failed for
	// the reason they name.
	if rec := getMe(t, api, valid); rec.Code != http.StatusOK {
		t.Errorf("the valid token = %d, want 200", rec.Code)
	}
}

func TestIdentityProviderOutageGets503(t *testing.T) {
	api := newAPI(t, auth.Options{})
	idp := api.idp
	idp.SetDown(true)

	rec := getMe(t, api, idp.Sign(t, authtest.Token{Subject: newSubject()}))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503", rec.Code)
	}
	if body := decode[oapi.Error](t, rec); body.Code != apierror.ServiceUnavailable {
		t.Errorf("code = %q, want service_unavailable", body.Code)
	}
}

func TestProbesStayPublic(t *testing.T) {
	api := newAPI(t, auth.Options{})
	for _, path := range []string{"/healthz", "/readyz"} {
		rec := httptest.NewRecorder()
		api.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, nil))
		if rec.Code != http.StatusOK {
			t.Errorf("GET %s without a token = %d, want 200", path, rec.Code)
		}
	}
}

// inserter is the API's job inserter, as cmd/server builds it.
// riverClient is River's client, which retries and cancels jobs.
func riverClient(t *testing.T) *river.Client[pgx.Tx] {
	t.Helper()
	c, err := jobs.NewInserter(db.App, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func inserter(t *testing.T) jobs.Inserter {
	t.Helper()
	c, err := jobs.NewInserter(db.App, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	return c
}
