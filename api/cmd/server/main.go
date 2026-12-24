// Command server runs the campaign CRM HTTP API.
package main

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/Writ-HQ/writ/api/internal/activities"
	"github.com/Writ-HQ/writ/api/internal/apikeys"
	"github.com/Writ-HQ/writ/api/internal/assist"
	"github.com/Writ-HQ/writ/api/internal/auditlog"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/billing"
	"github.com/Writ-HQ/writ/api/internal/breaches"
	"github.com/Writ-HQ/writ/api/internal/cases"
	"github.com/Writ-HQ/writ/api/internal/config"
	"github.com/Writ-HQ/writ/api/internal/contacts"
	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/errreport"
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
	"github.com/Writ-HQ/writ/api/internal/mailin"
	"github.com/Writ-HQ/writ/api/internal/maptiles"
	"github.com/Writ-HQ/writ/api/internal/memberships"
	"github.com/Writ-HQ/writ/api/internal/messaging"
	"github.com/Writ-HQ/writ/api/internal/oapi"
	"github.com/Writ-HQ/writ/api/internal/payments"
	"github.com/Writ-HQ/writ/api/internal/petitions"
	"github.com/Writ-HQ/writ/api/internal/platform"
	"github.com/Writ-HQ/writ/api/internal/ratelimit"
	"github.com/Writ-HQ/writ/api/internal/shifts"
	"github.com/Writ-HQ/writ/api/internal/signin"
	"github.com/Writ-HQ/writ/api/internal/social"
	"github.com/Writ-HQ/writ/api/internal/starter"
	"github.com/Writ-HQ/writ/api/internal/tasks"
	"github.com/Writ-HQ/writ/api/internal/tenants"
	"github.com/Writ-HQ/writ/api/internal/timeline"
	"github.com/Writ-HQ/writ/api/internal/today"
	"github.com/Writ-HQ/writ/api/internal/webhooks"
)

// flushTimeout is how long shutdown waits for error reports in flight.
const flushTimeout = 5 * time.Second

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	err := run(ctx, os.Getenv, os.Stdout)
	stop()
	if err != nil {
		slog.New(slog.NewJSONHandler(os.Stdout, nil)).Error("server exited", "error", err)
		os.Exit(1)
	}
}

// run starts the server and blocks until ctx is cancelled and in-flight
// requests have drained, or the server fails.
func run(ctx context.Context, getenv func(string) string, logOut io.Writer) error {
	cfg, err := config.Load(getenv)
	if err != nil {
		return err
	}

	logger := slog.New(slog.NewJSONHandler(logOut, &slog.HandlerOptions{Level: cfg.LogLevel}))
	slog.SetDefault(logger)

	// Panics and the errors behind 500s go to the error tracker with
	// SENTRY_DSN (decision 0040); without it nothing is sent.
	reportCfg := errreport.LoadConfig(getenv, "api", cfg.Environment)
	reporter, err := errreport.New(reportCfg)
	if err != nil {
		return err
	}
	defer reporter.Flush(flushTimeout)

	pool, err := database.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()

	// Errors are also kept in Writ's own tables for the admin panel
	// (decision 0080), with or without SENTRY_DSN.
	errorStore := errtrack.NewStore(ctx, pool, errtrack.ServiceAPI, reportCfg.Release, reportCfg.Environment, logger)
	defer errorStore.Flush(flushTimeout)
	reporter = errreport.Multi(reporter, errorStore)

	hh := health.New(logger, health.Check{Name: "database", Fn: pool.Ping})
	var verifier auth.TokenVerifier = auth.NewVerifier(auth.VerifierConfig{
		Issuer:           cfg.OIDCIssuer,
		Audience:         cfg.OIDCAudience,
		JWKSURL:          cfg.OIDCJWKSURL,
		AuthMethodsClaim: cfg.OIDCMFAClaim,
	})
	// Zitadel is asked about each token: a password reset can then end
	// every other login, and amr comes from its answer (decision 0069).
	if cfg.OIDCIntrospectionClientID != "" {
		verifier = auth.NewIntrospector(verifier, auth.IntrospectionConfig{
			URL: cfg.OIDCIntrospectionURL, ClientID: cfg.OIDCIntrospectionClientID, ClientSecret: cfg.OIDCIntrospectionClientSecret,
		})
	} else {
		logger.Warn("OIDC_INTROSPECTION_CLIENT_ID is not set: a password reset will not end other logins")
	}
	authenticator := auth.NewService(verifier, pool, auth.Options{
		Profiles:   auth.NewUserinfoClient(cfg.OIDCIssuer, nil, nil),
		RequireMFA: cfg.OIDCRequireMFA,
		MFAMethods: cfg.OIDCMFAMethods,
		Logger:     logger,
	})
	// Workspace API keys act as the member who made them (decision 0056).
	apiKeyService := apikeys.NewService(pool, authenticator)
	// The API only enqueues jobs; cmd/worker works them.
	inserter, err := jobs.NewInserter(pool, logger)
	if err != nil {
		return err
	}
	// With MAIL_FROM, invitations are emailed by the worker.
	tenantService := tenants.NewService(pool, tenants.Options{
		SelfServe: cfg.TenantSelfServe, Trials: cfg.TenantTrials, EmailInvitations: cfg.MailFrom != "", Inserter: inserter,
	}).WithSetup(starter.Applier{})
	// Imports and restores are checked against the people erased on
	// request, with fingerprints keyed by ERASURE_KEY (decision 0021).
	erasureKey, err := contacts.NewErasureKey(cfg.ErasureKey)
	if err != nil {
		return err
	}
	// Webhooks (decision 0059): what happens to people and cases is
	// published, in the change's transaction, to the workspace's
	// endpoints. Without WEBHOOK_SECRET_KEY endpoints cannot be added.
	var webhookSealer *webhooks.Sealer
	if cfg.WebhookSecretKey != nil {
		if webhookSealer, err = webhooks.NewSealer(cfg.WebhookSecretKey); err != nil {
			return err
		}
	}
	webhookService := webhooks.NewService(pool, inserter, webhookSealer, cfg.Environment == config.EnvLocal)
	caseService := cases.NewService(pool).WithEvents(webhookService)
	taskService := tasks.NewService(pool)
	contactService := contacts.NewService(pool, erasureKey).WithEvents(webhookService)
	// A merge of two people moves the duplicate's cases and
	// conversations, in the same transaction.
	contactService.OnMerge(cases.MovePersonCases)
	contactService.OnMerge(social.MovePersonThreads)
	contactService.OnMerge(activities.MovePersonActivities)
	contactService.OnMerge(tasks.MovePersonTasks)
	contactService.OnMerge(payments.MovePersonPayments)
	contactService.OnMerge(memberships.MovePersonMemberships)
	contactService.OnMerge(shifts.MovePersonShifts)
	contactService.OnMerge(petitions.MovePersonPetitions)
	contactService.OnMerge(mailboxes.MovePersonEmails)
	// Events (decision 0071): with email, answers from an event's page
	// are confirmed by a link, and those going are told and reminded.
	eventService := gatherings.NewService(pool, inserter, webhookService, cfg.MailFrom != "")
	contactService.OnMerge(eventService.MovePersonEvents)
	// A member who leaves or is removed is taken off every list, in the
	// same transaction.
	tenantService.OnMemberRemoved(contacts.UnassignMember)
	tenantService.OnMemberRemoved(tasks.UnassignMember)
	// Own mailboxes (decision 0086): a member who leaves, is removed or
	// closes their account is disconnected. Without MAILBOX_SECRET_KEY
	// none can be connected.
	tenantService.OnMemberRemoved(mailboxes.DisconnectMember)
	var mailboxSealer *mailboxes.Sealer
	if cfg.MailboxSecretKey != nil {
		if mailboxSealer, err = mailboxes.NewSealer(cfg.MailboxSecretKey); err != nil {
			return err
		}
	}
	mailboxService := mailboxes.NewService(pool, inserter, mailboxSealer, cfg.Environment == config.EnvLocal, logger)
	// Rate limiting needs Redis; without REDIS_URL it is off. Redis is not
	// a readiness check: if it fails, requests are let through.
	var limiter ratelimit.Limiter
	var redisPing func(context.Context) error
	if cfg.RedisURL != "" {
		redisLimiter, err := ratelimit.NewRedis(cfg.RedisURL)
		if err != nil {
			return err
		}
		defer func() { _ = redisLimiter.Close() }()
		limiter, redisPing = redisLimiter, redisLimiter.Ping
	}
	// Meta's Graph API with META_APP_ID, the stand-in with SOCIAL_DIR
	// (decisions 0029 and 0024); with neither, connecting and replying are
	// off.
	socialOpts := social.Options{AppSecret: cfg.MetaAppSecret, VerifyToken: cfg.MetaVerifyToken}
	if socialOpts.Meta, socialOpts.Sealer, err = social.Setup(social.Settings{
		Dir: cfg.SocialDir, AppID: cfg.MetaAppID, AppSecret: cfg.MetaAppSecret, GraphVersion: cfg.MetaGraphVersion,
		TokenKey: base64.StdEncoding.EncodeToString(cfg.SocialTokenKey),
	}); err != nil {
		return err
	}
	// Payments (decisions 0057 and 0088): each workspace's own Helcim
	// account with PAYMENTS_TOKEN_KEY, the stand-in with PAYMENTS_DIR too;
	// without the key, no payment links are made.
	paymentSettings := payments.Settings{Dir: cfg.PaymentsDir}
	if cfg.PaymentsTokenKey != nil {
		paymentSettings.TokenKey = base64.StdEncoding.EncodeToString(cfg.PaymentsTokenKey)
	}
	paymentProvider, paymentSealer, err := payments.Setup(paymentSettings)
	if err != nil {
		return err
	}
	// Subscriptions to Writ (decision 0087): Helcim with
	// BILLING_HELCIM_TOKEN, the stand-in with BILLING_DIR; with neither,
	// no workspace can subscribe.
	billingProvider, err := billing.Setup(billing.Settings{Token: cfg.BillingHelcimToken, Dir: cfg.BillingDir})
	if err != nil {
		return err
	}
	// Plans that Writ cannot sell stop start-up; Helcim not answering
	// only warns, so an outage at Helcim cannot keep Writ down.
	if billingProvider != nil {
		checkCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
		err := billing.CheckPlans(checkCtx, billingProvider, cfg.BillingPlans)
		cancel()
		switch {
		case errors.Is(err, billing.ErrPlanMismatch):
			return err
		case err != nil:
			logger.Warn("billing plans not checked", "error", err)
		}
	}
	// Import and export files (decision 0032) and pictures for posts
	// (decision 0034): S3 with FILES_BUCKET, a folder with FILES_DIR.
	// Without either the API does not start.
	store, err := files.FromEnv(ctx, getenv)
	if err != nil {
		return err
	}
	socialOpts.Files = store
	// The map's basemap (decision 0075): S3 with MAP_TILES_BUCKET, a file
	// with MAP_TILES_FILE. Without either the map has no background.
	basemap, err := maptiles.FromEnv(ctx, getenv)
	if err != nil {
		return err
	}
	// Documents on cases (decision 0036). In S3, GuardDuty scans each new
	// file and the worker records the result; a folder has no scan.
	_, scanned := store.(*files.S3)
	caseService.WithFiles(store, scanned)
	// Email forwarded to cases (decision 0037): the API shows the
	// forwarding address; the worker takes the mail in.
	inbound, err := mailin.LoadConfig(getenv, false)
	if err != nil {
		return err
	}
	caseService.WithInbound(inbound.Domain)
	if cfg.AssistConfigured() {
		caseService.WithChangeHook(assist.QueueCaseAgent(inserter, time.Now))
	}
	mailService := messaging.NewService(pool, inserter, cfg.MailFrom != "").WithFiles(store).WithEvents(webhookService).WithClicks(cfg.ClicksCounted())
	// Workspaces' own sending domains (decision 0091), only with
	// SENDING_DOMAINS: the worker must be allowed to make SES identities.
	// No workspace may send from Writ's own domains.
	domainsOn, err := boolSetting(getenv, "SENDING_DOMAINS")
	if err != nil {
		return err
	}
	mailService.WithReservedDomains(reservedDomains(cfg.MailFrom, cfg.WebOrigin, inbound.Domain)...).WithSendingDomains(domainsOn)
	formService := forms.NewService(pool, inserter, cfg.MailFrom != "").WithFiles(store).WithEvents(webhookService)
	socialService := social.NewService(pool, inserter, socialOpts)
	paymentService := payments.NewService(pool, inserter, payments.Options{
		Provider: paymentProvider, Sealer: paymentSealer, WebURL: cfg.WebOrigin,
	})
	billingService := billing.NewService(pool, inserter, billing.Options{
		Provider: billingProvider, Plans: cfg.BillingPlans, WebhookVerifier: cfg.BillingWebhookVerifier,
	})
	// Memberships (decision 0062) ask the payments module for payment
	// links; the worker adds a term when one is paid.
	memberService := memberships.NewService(pool, paymentService, webhookService)
	// A payment asked for a membership adds its term as it is paid, on
	// the payment page or in the worker's check (decision 0088).
	paymentService.WhenPaid(memberService.OnPaid)
	// Changes to how people sign in are recorded as security events and,
	// with email, told to their person (decision 0069).
	signInMethods := auth.NewSignInMethods(pool)
	if cfg.MailFrom != "" {
		signInMethods.WithNotify(signin.QueueMethodChanged(inserter))
	}
	// Writ's own sign-in pages (decision 0069), with SIGNIN_ZITADEL_TOKEN.
	var signInService *signin.Service
	if cfg.SignInZitadelToken != "" {
		warn := signin.LimiterWarning(logger)
		// Reset links and sign-up codes are emailed by the worker, which
		// needs MAIL_FROM.
		var resets signin.Resets
		var signUps signin.SignUps
		if cfg.MailFrom != "" {
			if resets, err = signin.NewResetStore(auth.NewPasswordResets(pool), inserter, cfg.SignInStateKey); err != nil {
				return err
			}
			if signUps, err = signin.NewSignUpStore(pool, inserter, cfg.SignInStateKey); err != nil {
				return err
			}
		}
		// Names and addresses changed on the profile page (decision 0071).
		var profiles *signin.ProfileStore
		if profiles, err = signin.NewProfileStore(auth.NewProfileChanges(pool), inserter, cfg.SignInStateKey); err != nil {
			return err
		}
		signInService, err = signin.NewService(signin.Options{
			Zitadel:  signin.NewREST(cfg.OIDCIssuer, cfg.SignInZitadelToken, nil),
			StateKey: cfg.SignInStateKey, WebOrigin: cfg.WebOrigin, PasskeyDomain: cfg.SignInPasskeyDomain,
			Resets: resets, Notices: signInMethods, SignUps: signUps, Invitations: tenantService, Profiles: profiles, Terms: auth.NewTermsRecords(pool), Limiter: limiter, OnLimiterError: warn,
		})
		if err != nil {
			return err
		}
	}
	// Suspending a workspace asks the administrator to confirm who they
	// are through Writ's own sign-in, and emails its owners when Writ
	// sends email (decision 0077).
	// Closing an account also closes it at Zitadel through the same
	// login client (decision 0078).
	var confirmer platform.Confirmer
	var closer platform.Provider
	if signInService != nil {
		confirmer, closer = signInService, signInService
	}
	var notices jobs.Inserter
	if cfg.MailFrom != "" {
		notices = inserter
	}
	// System health (decision 0079) shows how the API is set up, in
	// words; the worker records its own.
	filesMode := "folder"
	if scanned {
		filesMode = "s3"
	}
	system := platform.System{
		Providers: []platform.ProviderMode{
			{Name: oapi.AdminProviderNameMeta, Mode: social.Mode(socialOpts.Meta)},
			{Name: oapi.AdminProviderNameFiles, Mode: filesMode},
			{Name: oapi.AdminProviderNamePayments, Mode: payments.Mode(paymentProvider)},
			{Name: oapi.AdminProviderNameBilling, Mode: billing.Mode(billingProvider)},
			{Name: oapi.AdminProviderNameRedis, Mode: onOff(redisPing != nil)},
			{Name: oapi.AdminProviderNameErrorReporting, Mode: onOff(reportCfg.DSN != "")},
		},
		Redis: redisPing,
		Jobs:  inserter,
	}
	router := httpserver.NewRouter(logger, authenticator, tenantService, httpserver.Handlers{
		Health:   hh,
		Account:  auth.NewHandler(auth.NewAccounts(pool)).WithWorkspaceCreation(tenantService.Creation).WithSessionEnding(cfg.OIDCIntrospectionClientID != ""),
		Tenants:  tenants.NewHandler(tenantService),
		Contacts: contacts.NewHandler(contactService),
		Cases:    cases.NewHandler(caseService),
		Today: today.NewHandler(caseService, taskService).WithSetup(today.Setup{
			People: contactService, Team: tenantService, Social: socialService, Forms: formService, Mailings: mailService,
		}).WithMemberships(memberService),
		Audit:     auditlog.NewHandler(pool),
		Imports:   imports.NewHandler(imports.NewService(pool, inserter, erasureKey, store)),
		Exports:   exports.NewHandler(exports.NewService(pool, inserter, store)),
		Mail:      messaging.NewHandler(mailService),
		Forms:     forms.NewHandler(formService),
		Social:    social.NewHandler(socialService),
		Payments:  payments.NewHandler(paymentService),
		Billing:   billing.NewHandler(billingService),
		Activity:  activities.NewHandler(activities.NewService(pool)),
		Timeline:  timeline.NewHandler(timeline.NewService(pool)),
		Tasks:     tasks.NewHandler(taskService),
		Members:   memberships.NewHandler(memberService),
		APIKeys:   apikeys.NewHandler(apiKeyService),
		Webhooks:  webhooks.NewHandler(webhookService),
		Mailboxes: mailboxes.NewHandler(mailboxService),
		Shifts:    shifts.NewHandler(shifts.NewService(pool, inserter, webhookService, cfg.MailFrom != "")),
		Petitions: petitions.NewHandler(petitions.NewService(pool, inserter, webhookService, cfg.MailFrom != "")),
		Events:    gatherings.NewHandler(eventService),
		Places:    geo.NewHandler(geo.NewService(pool)),
		MapTiles:  maptiles.NewHandler(basemap),
		// Breaches (decision 0070): with email, owners hear of each report.
		Breaches: breaches.NewHandler(breaches.NewService(pool, inserter, cfg.MailFrom != "")),
		// AI assistants (decision 0094): only switches and suggestions here;
		// the worker calls the model.
		Assist: assist.NewHandler(assist.NewService(pool, inserter, cfg.AssistConfigured()).WithIntake(assist.IntakeServices{
			Tenants: tenantService, People: contactService, Cases: caseService,
		}).WithBriefing(cfg.MailFrom != "").WithCaseAgent(assist.CaseAgentServices{
			Tenants: tenantService, People: contactService, Cases: caseService, Mail: mailboxService,
		}).WithPlans(assist.PlanServices{People: contactService, Cases: caseService, Tasks: taskService, Mail: mailboxService})),
		Starter: starter.NewHandler(tenantService.MayCreateKind),
		SignIn:  signin.NewHandler(signInService, cfg.SignInClientKey).WithRecorder(signInMethods),
		// The admin panel (decision 0076).
		Platform: platform.NewHandler(pool, confirmer, notices).WithAccounts(tenantService, closer).WithSystem(system),
		Errors:   errtrack.NewHandler(pool, cfg.ErrorReportKey, cfg.Environment),
	}, httpserver.Options{APIKeys: apiKeyService, Docs: cfg.DocsEnabled(), Limiter: limiter, TrustedProxyHops: cfg.TrustedProxyHops,
		WebOrigin: cfg.WebOrigin, Reporter: reporter})
	srv := httpserver.New(cfg.Addr(), router, logger)

	var lc net.ListenConfig
	ln, err := lc.Listen(ctx, "tcp", srv.Addr)
	if err != nil {
		return fmt.Errorf("listening on %s: %w", srv.Addr, err)
	}

	serveErr := make(chan error, 1)
	go func() { serveErr <- srv.Serve(ln) }()
	logger.Info("server started", "addr", ln.Addr().String(),
		"environment", cfg.Environment, "mfa_required", cfg.OIDCRequireMFA, "token_introspection", cfg.OIDCIntrospectionClientID != "", "docs", cfg.DocsEnabled(),
		"tenant_self_serve", cfg.TenantSelfServe, "tenant_trials", cfg.TenantTrials, "rate_limiting", limiter != nil, "mail", cfg.MailFrom != "",
		"social", social.Mode(socialOpts.Meta), "assist", cfg.AssistConfigured(), "meta_webhook", cfg.MetaAppSecret != "",
		"payments", payments.Mode(paymentProvider),
		"billing", billing.Mode(billingProvider), "billing_webhook", cfg.BillingWebhookVerifier != "",
		"error_reporting", reportCfg.DSN != "", "own_sign_in", signInService != nil)

	select {
	case err := <-serveErr:
		return fmt.Errorf("serving: %w", err)
	case <-ctx.Done():
	}

	logger.Info("shutdown started", "timeout", cfg.ShutdownTimeout.String())
	hh.SetShuttingDown()

	shutdownCtx, cancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		_ = srv.Close()
		return fmt.Errorf("graceful shutdown: %w", err)
	}
	if err := <-serveErr; err != nil && !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("serving: %w", err)
	}
	logger.Info("shutdown complete")
	return nil
}

func onOff(on bool) string {
	if on {
		return "on"
	}
	return "off"
}

// boolSetting reads a true or false setting; unset is false.
func boolSetting(getenv func(string) string, name string) (bool, error) {
	v := strings.TrimSpace(getenv(name))
	if v == "" {
		return false, nil
	}
	on, err := strconv.ParseBool(v)
	if err != nil {
		return false, fmt.Errorf("%s: %q is not true or false", name, v)
	}
	return on, nil
}

// reservedDomains are the domains of Writ's own addresses: the sending
// address's, the web app's and the inbound mail domain's.
func reservedDomains(mailFrom, webOrigin, inbound string) []string {
	var out []string
	if _, d, ok := strings.Cut(mailFrom, "@"); ok {
		out = append(out, d)
	}
	if u, err := url.Parse(webOrigin); err == nil && u.Hostname() != "" && net.ParseIP(u.Hostname()) == nil && u.Hostname() != "localhost" {
		out = append(out, u.Hostname())
	}
	if inbound != "" {
		out = append(out, inbound)
	}
	return out
}
