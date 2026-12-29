// Command worker works the background jobs the API enqueues (decision
// 0019): writing CSV imports and exports, and sending email (decision
// 0022). It connects as the application role, like the API, and runs
// until it is told to stop, finishing the jobs in hand first.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"

	"github.com/Writ-HQ/writ/api/internal/assist"
	"github.com/Writ-HQ/writ/api/internal/assist/bedrock"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/billing"
	"github.com/Writ-HQ/writ/api/internal/cases"
	"github.com/Writ-HQ/writ/api/internal/contacts"
	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/errreport"
	"github.com/Writ-HQ/writ/api/internal/errtrack"
	"github.com/Writ-HQ/writ/api/internal/exports"
	"github.com/Writ-HQ/writ/api/internal/files"
	"github.com/Writ-HQ/writ/api/internal/files/scan"
	"github.com/Writ-HQ/writ/api/internal/forms"
	"github.com/Writ-HQ/writ/api/internal/gatherings"
	"github.com/Writ-HQ/writ/api/internal/geo"
	"github.com/Writ-HQ/writ/api/internal/imports"
	"github.com/Writ-HQ/writ/api/internal/jobs"
	"github.com/Writ-HQ/writ/api/internal/mailboxes"
	"github.com/Writ-HQ/writ/api/internal/mailin"
	"github.com/Writ-HQ/writ/api/internal/memberships"
	"github.com/Writ-HQ/writ/api/internal/messaging"
	"github.com/Writ-HQ/writ/api/internal/messaging/ses"
	"github.com/Writ-HQ/writ/api/internal/payments"
	"github.com/Writ-HQ/writ/api/internal/petitions"
	"github.com/Writ-HQ/writ/api/internal/shifts"
	"github.com/Writ-HQ/writ/api/internal/signin"
	"github.com/Writ-HQ/writ/api/internal/social"
	"github.com/Writ-HQ/writ/api/internal/tasks"
	"github.com/Writ-HQ/writ/api/internal/tenants"
	"github.com/Writ-HQ/writ/api/internal/timeline"
	"github.com/Writ-HQ/writ/api/internal/webhooks"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	err := run(ctx, os.Getenv, os.Stdout)
	stop()
	if err != nil {
		slog.New(slog.NewJSONHandler(os.Stdout, nil)).Error("worker exited", "error", err)
		os.Exit(1)
	}
}

// Settings, from the environment.
const (
	defaultConcurrency     = 10
	defaultShutdownTimeout = 60 * time.Second
	// flushTimeout is how long shutdown waits for error reports in flight.
	flushTimeout = 5 * time.Second
)

// run works jobs until ctx is cancelled, then stops gracefully.
func run(ctx context.Context, getenv func(string) string, logOut io.Writer) error {
	url := strings.TrimSpace(getenv("DATABASE_URL"))
	if url == "" {
		return errors.New("DATABASE_URL is required")
	}
	concurrency, err := positive(getenv("WORKER_CONCURRENCY"), defaultConcurrency)
	if err != nil {
		return fmt.Errorf("WORKER_CONCURRENCY: %w", err)
	}
	// Without MAIL_FROM there is no mailer, and mail jobs wait, retrying,
	// until a worker with one takes them. With it, the worker needs a
	// provider: Amazon SES, or files for development.
	var mailer messaging.Mailer
	var sesCfg ses.Config
	from := strings.TrimSpace(getenv("MAIL_FROM"))
	dir := strings.TrimSpace(getenv("MAIL_DIR"))
	sesCfg, sesOn, err := ses.LoadConfig(getenv)
	if err != nil {
		return err
	}
	switch {
	case from == "" && (sesOn || dir != ""):
		return errors.New("MAIL_FROM: is required with SES_CONFIGURATION_SET or MAIL_DIR")
	case sesOn && dir != "":
		return errors.New("MAIL_DIR and SES_CONFIGURATION_SET: set one; MAIL_DIR (files) is for development only")
	case from == "":
	case !sesOn && dir == "":
		return errors.New("MAIL_FROM: needs a mail provider: SES_CONFIGURATION_SET (Amazon SES) or MAIL_DIR (files, development only)")
	}

	// Meta's Graph API with META_APP_ID, the stand-in with SOCIAL_DIR
	// (decisions 0029 and 0024). With neither, replies and posts wait,
	// retrying, until a worker with one takes them.
	meta, sealer, err := social.Setup(social.Settings{
		Dir:          strings.TrimSpace(getenv("SOCIAL_DIR")),
		AppID:        strings.TrimSpace(getenv("META_APP_ID")),
		AppSecret:    strings.TrimSpace(getenv("META_APP_SECRET")),
		GraphVersion: strings.TrimSpace(getenv("META_GRAPH_VERSION")),
		TokenKey:     strings.TrimSpace(getenv("SOCIAL_TOKEN_KEY")),
	})
	if err != nil {
		return err
	}

	// The AI assistants' model (decision 0094): Bedrock with
	// ASSIST_MODEL=bedrock, the stand-in with ASSIST_DIR. Only the worker
	// calls it, in every assistant's job; a half setup stops here.
	assistModel, assistMonthly, err := bedrock.Setup(ctx, bedrock.Settings{
		Model: getenv("ASSIST_MODEL"), Dir: getenv("ASSIST_DIR"), MonthlyTokens: getenv("ASSIST_MONTHLY_TOKENS"),
		Environment: environment(getenv),
	})
	if err != nil {
		return err
	}

	// SES's clients take their credentials from the standard AWS chain
	// (the task role in ECS); Writ keeps no AWS keys.
	var sender messaging.Sender
	var queue ses.QueueAPI
	// Workspaces' own sending domains (decision 0091): SES identities
	// tagged with this environment, or a stand-in beside the files.
	var identities messaging.Identities
	switch {
	case sesOn:
		sesClient, sqsClient, err := ses.Clients(ctx, sesCfg)
		if err != nil {
			return err
		}
		sender, queue = ses.NewSender(sesClient, sesCfg.ConfigurationSet), sqsClient
		// Only with SENDING_DOMAINS: the task role must allow it.
		if v := strings.TrimSpace(getenv("SENDING_DOMAINS")); v != "" {
			on, err := strconv.ParseBool(v)
			if err != nil {
				return fmt.Errorf("SENDING_DOMAINS: %q is not true or false", v)
			}
			if on {
				identities = ses.NewIdentities(sesClient, sesCfg.Region, sesCfg.ConfigurationSet, environment(getenv))
			}
		}
	case dir != "":
		sender = messaging.FileSender{Dir: dir}
		identities = &messaging.StandInIdentities{}
	}
	if from != "" {
		if mailer, err = messaging.NewMailer(from, sender,
			strings.TrimSpace(getenv("PUBLIC_API_URL")), strings.TrimSpace(getenv("WEB_URL"))); err != nil {
			return err
		}
		// Clicks on a mailing's links are counted only when this is
		// true and the configuration set reports them (decision 0044).
		if v := strings.TrimSpace(getenv("MAIL_TRACK_CLICKS")); v != "" {
			if mailer.TrackClicks, err = strconv.ParseBool(v); err != nil {
				return fmt.Errorf("MAIL_TRACK_CLICKS: %q is not true or false", v)
			}
		}
	}

	// Committing an import matches its rows against the people erased on
	// request, as the API's check did, with the API's ERASURE_KEY
	// (decision 0021). Without it the worker does not start.
	// Subscriptions to Writ (decision 0087): the worker reads them back
	// from Helcim (BILLING_HELCIM_TOKEN) or the stand-in (BILLING_DIR).
	billingProvider, err := billing.Setup(billing.Settings{
		Token: strings.TrimSpace(getenv("BILLING_HELCIM_TOKEN")), Dir: strings.TrimSpace(getenv("BILLING_DIR")),
	})
	if err != nil {
		return err
	}
	billingPlans, err := billing.ParsePlans(getenv("BILLING_PLANS"))
	if err != nil {
		return err
	}
	// Workspaces' payments (decision 0088): the worker looks for the
	// payments of attempts whose page closed, with each workspace's own
	// Helcim token (PAYMENTS_TOKEN_KEY opens it), or in the stand-in
	// (PAYMENTS_DIR).
	paymentProvider, paymentSealer, err := payments.Setup(payments.Settings{
		TokenKey: strings.TrimSpace(getenv("PAYMENTS_TOKEN_KEY")), Dir: strings.TrimSpace(getenv("PAYMENTS_DIR")),
	})
	if err != nil {
		return err
	}
	erasureKey, err := contacts.ParseErasureKey(getenv("ERASURE_KEY"))
	if err != nil {
		return err
	}

	// Import and export files (decision 0032) and pictures for posts
	// (decision 0034), as the API's: FILES_BUCKET
	// or FILES_DIR. Without either the worker does not start.
	store, err := files.FromEnv(ctx, getenv)
	if err != nil {
		return err
	}
	// With a bucket, the malware scan's results for documents on cases
	// arrive on their own queue (decision 0036).
	filesCfg, bucketOn, err := files.LoadConfig(getenv)
	if err != nil {
		return err
	}
	scanQueueURL, err := scan.QueueURLFromEnv(getenv, bucketOn)
	if err != nil {
		return err
	}

	// Email forwarded to cases (decision 0037): from SES through S3, SNS
	// and SQS, or a folder of .eml files in development.
	inbound, err := mailin.LoadConfig(getenv, true)
	if err != nil {
		return err
	}

	// Webhook deliveries (decision 0059) are signed with endpoints'
	// secrets, sealed with the API's WEBHOOK_SECRET_KEY. Without it they
	// wait, retrying, until a worker with it takes them. Only a local
	// worker may reach http and private addresses.
	webhookSealer, err := webhooks.SealerFromBase64(strings.TrimSpace(getenv("WEBHOOK_SECRET_KEY")))
	if err != nil {
		return err
	}

	// Links to choose a new password and sign-up codes (decision 0069) come to the worker
	// sealed with the API's SIGNIN_STATE_KEY. Without it they wait,
	// retrying, until a worker with it takes them.
	// Invitations go from the inviter's own mailbox (decision 0086), whose
	// password is sealed with the API's MAILBOX_SECRET_KEY. Without it they
	// go from Writ's address.
	mailboxSealer, err := mailboxes.SealerFromBase64(strings.TrimSpace(getenv("MAILBOX_SECRET_KEY")))
	if err != nil {
		return err
	}

	signInKey, err := signin.ParseStateKey(getenv("SIGNIN_STATE_KEY"))
	if err != nil {
		return err
	}

	logger := slog.New(slog.NewJSONHandler(logOut, nil))
	slog.SetDefault(logger)

	// Jobs' panics and final failures go to the error tracker with
	// SENTRY_DSN (decision 0040); without it nothing is sent.
	reportCfg := errreport.LoadConfig(getenv, "worker", environment(getenv))
	reporter, err := errreport.New(reportCfg)
	if err != nil {
		return err
	}
	defer reporter.Flush(flushTimeout)

	// database.Open never puts the URL, which holds the password, in an
	// error.
	pool, err := database.Open(ctx, url)
	if err != nil {
		return err
	}
	defer pool.Close()

	// Errors are also kept in Writ's own tables for the admin panel
	// (decision 0080), with or without SENTRY_DSN.
	errorStore := errtrack.NewStore(ctx, pool, errtrack.ServiceWorker, reportCfg.Release, reportCfg.Environment, logger)
	defer errorStore.Flush(flushTimeout)
	reporter = errreport.Multi(reporter, errorStore)

	workers := river.NewWorkers()
	// The commit job publishes the opt-outs a Mailchimp import reads
	// (decision 0092) once the webhook service exists, below.
	importCommit := &imports.CommitWorker{DB: pool, ErasureKey: erasureKey, Files: store}
	river.AddWorker(workers, importCommit)
	river.AddWorker(workers, &exports.PrepareWorker{DB: pool, Files: store})
	river.AddWorker(workers, &exports.ExpireWorker{DB: pool, Files: store})
	river.AddWorker(workers, &messaging.SendWorker{DB: pool, Mailer: mailer, Files: store})
	river.AddWorker(workers, &messaging.ScheduledSendWorker{DB: pool})
	river.AddWorker(workers, &messaging.TestDecideWorker{DB: pool, TrackClicks: mailer.TrackClicks})
	river.AddWorker(workers, &messaging.TestWorker{DB: pool, Mailer: mailer, Files: store})
	river.AddWorker(workers, &forms.LinkWorker{DB: pool, Mailer: mailer})
	river.AddWorker(workers, &shifts.LinkWorker{DB: pool, Mailer: mailer})
	river.AddWorker(workers, &petitions.LinkWorker{DB: pool, Mailer: mailer})
	// Events (decision 0071): links to confirm, notices, reminders and
	// cancellations.
	river.AddWorker(workers, &gatherings.LinkWorker{DB: pool, Mailer: mailer})
	river.AddWorker(workers, &gatherings.NoticeWorker{DB: pool, Mailer: mailer})
	river.AddWorker(workers, &gatherings.CancelledWorker{DB: pool, Mailer: mailer})
	river.AddWorker(workers, &gatherings.ReminderScanWorker{DB: pool})
	// Placing households on the map and in ridings (decision 0075).
	river.AddWorker(workers, &geo.ScanWorker{DB: pool})
	river.AddWorker(workers, &geo.PlaceWorker{DB: pool, Geocoder: geo.PostGIS{}})
	river.AddWorker(workers, &gatherings.RemindersWorker{DB: pool, Mailer: mailer})
	invitations := &messaging.InvitationWorker{DB: pool, Mailer: mailer}
	river.AddWorker(workers, invitations)
	river.AddWorker(workers, &messaging.WorkspaceInvitationWorker{DB: pool, Mailer: mailer})
	river.AddWorker(workers, &messaging.MailboxNoticeWorker{DB: pool, Mailer: mailer})
	domains := &messaging.DomainWorkers{DB: pool, Identities: identities}
	river.AddWorker(workers, &messaging.DomainPrepareWorker{DomainWorkers: domains})
	river.AddWorker(workers, &messaging.DomainDeleteWorker{DomainWorkers: domains})
	river.AddWorker(workers, &messaging.DomainScanWorker{DomainWorkers: domains})
	river.AddWorker(workers, &messaging.DomainBrokenWorker{DB: pool, Mailer: mailer})
	resets := auth.NewPasswordResets(pool)
	resetLinks, err := signin.NewResetLinkWorker(resets, mailer, signInKey)
	if err != nil {
		return err
	}
	river.AddWorker(workers, resetLinks)
	signUps, err := signin.NewSignUpWorker(pool, mailer, signInKey)
	if err != nil {
		return err
	}
	river.AddWorker(workers, signUps)
	river.AddWorker(workers, &signin.PasswordChangedWorker{Users: resets, Mailer: mailer})
	river.AddWorker(workers, &signin.MethodChangedWorker{Users: resets, Mailer: mailer})
	emailChanged, err := signin.NewEmailChangedWorker(mailer, signInKey)
	if err != nil {
		return err
	}
	river.AddWorker(workers, emailChanged)
	river.AddWorker(workers, &social.ReplyWorker{DB: pool, Meta: meta, Sealer: sealer})
	river.AddWorker(workers, &social.ProfileWorker{DB: pool, Meta: meta, Sealer: sealer})
	river.AddWorker(workers, &social.CommentReplyWorker{DB: pool, Meta: meta, Sealer: sealer})
	river.AddWorker(workers, &social.ModerateWorker{DB: pool, Meta: meta, Sealer: sealer})
	river.AddWorker(workers, &social.PublishWorker{DB: pool, Meta: meta, Sealer: sealer, Files: store})
	river.AddWorker(workers, &social.UnsubscribeWorker{DB: pool, Meta: meta})
	river.AddWorker(workers, &social.HistoryWorker{DB: pool, Meta: meta, Sealer: sealer})
	river.AddWorker(workers, &webhooks.DeliverWorker{DB: pool, Sealer: webhookSealer, AllowPrivate: environment(getenv) == "local"})
	river.AddWorker(workers, &messaging.WelcomeWorker{DB: pool, Mailer: mailer})
	river.AddWorker(workers, &messaging.AutomaticScanWorker{DB: pool})
	river.AddWorker(workers, &messaging.AutomaticDailyWorker{
		DB: pool, Mailer: mailer, QuietCases: quietCases, MembershipReminders: memberships.RemindersOn,
	})
	river.AddWorker(workers, &messaging.TrialScanWorker{DB: pool, Mailer: mailer})
	river.AddWorker(workers, &messaging.ReviewNoticeWorker{DB: pool, Mailer: mailer})
	river.AddWorker(workers, &messaging.BreachNoticeWorker{DB: pool, Mailer: mailer})
	river.AddWorker(workers, &assist.ComplianceWorker{DB: pool, Model: assistModel, Monthly: assistMonthly})
	// The intake assistant (decision 0096) reads forwarded email as the
	// member who sent it, through the modules' own services; it changes
	// nothing.
	intakeServices := assist.IntakeServices{
		Tenants: tenants.NewService(pool, tenants.Options{}), People: contacts.NewService(pool, erasureKey),
		Cases: cases.NewService(pool),
	}
	river.AddWorker(workers, &assist.IntakeWorker{DB: pool, Model: assistModel, Monthly: assistMonthly, Services: intakeServices})
	// The case agent (decision 0098) reads a case as the member who
	// started it and proposes one step; it changes nothing.
	caseAgentWorker := &assist.CaseAgentWorker{DB: pool, Model: assistModel, Monthly: assistMonthly, Services: assist.CaseAgentServices{
		Tenants: intakeServices.Tenants, People: intakeServices.People, Cases: intakeServices.Cases,
	}}
	river.AddWorker(workers, caseAgentWorker)
	// Ask Writ (decision 0102) answers a question as the member who asked
	// it, through the modules' own services; it only reads.
	river.AddWorker(workers, &assist.AskWorker{DB: pool, Model: assistModel, Monthly: assistMonthly, Services: assist.AskServices{
		Tenants: intakeServices.Tenants, People: intakeServices.People, Cases: intakeServices.Cases,
		Tasks: tasks.NewService(pool), Places: geo.NewService(pool), Timeline: timeline.NewService(pool),
	}})
	// The weekly briefing (decision 0097): written on Monday mornings,
	// emailed to the owners once approved.
	river.AddWorker(workers, &assist.BriefingScanWorker{DB: pool})
	river.AddWorker(workers, &assist.BriefingWorker{DB: pool, Model: assistModel, Monthly: assistMonthly})
	river.AddWorker(workers, &assist.BriefingSendWorker{DB: pool, Mailer: mailer})
	river.AddWorker(workers, &messaging.SuspensionNoticeWorker{DB: pool, Mailer: mailer})
	river.AddWorker(workers, &messaging.ErrorAlertWorker{DB: pool, Mailer: mailer})
	// Attempts to pay through Helcim whose page closed are looked for
	// with the workspace's token (decision 0088). A payment asked for a
	// membership adds its term (decision 0062), published to the
	// workspace's webhooks like the API's changes.
	inserter, err := jobs.NewInserter(pool, logger)
	if err != nil {
		return err
	}
	caseAgentWorker.Inserter = inserter
	webhookService := webhooks.NewService(pool, inserter, webhookSealer, environment(getenv) == "local")
	importCommit.Events = webhookService
	mailboxService := mailboxes.NewService(pool, inserter, mailboxSealer, environment(getenv) == "local", logger)
	invitations.Mailboxes = mailboxService
	// One-to-one email from a person's own mailbox (decision 0086).
	river.AddWorker(workers, &mailboxes.EmailWorker{Service: mailboxService})
	memberService := memberships.NewService(pool, nil, webhookService)
	paymentService := payments.NewService(pool, inserter, payments.Options{Provider: paymentProvider, Sealer: paymentSealer})
	paymentService.WhenPaid(memberService.OnPaid)
	river.AddWorker(workers, &payments.CheckWorker{Service: paymentService})
	// Monthly payments (decision 0089): started and stopped in the
	// workspace's Helcim account, and read back from it every hour.
	river.AddWorker(workers, &payments.SubscribeWorker{Service: paymentService})
	river.AddWorker(workers, &payments.StopWorker{Service: paymentService})
	river.AddWorker(workers, &payments.RenewalsScanWorker{DB: pool})
	river.AddWorker(workers, &payments.RenewalsWorker{Service: paymentService})
	// Subscriptions to Writ (decision 0087): read back from Helcim every
	// hour and after each card transaction, they set the workspace's
	// billing status.
	river.AddWorker(workers, &billing.SyncWorker{DB: pool, Provider: billingProvider, Plans: billingPlans})
	river.AddWorker(workers, &billing.TransactionWorker{DB: pool, Provider: billingProvider, Plans: billingPlans})

	periodic := []*river.PeriodicJob{messaging.AutomaticScanJob(), geo.ScanJob()}
	if assistModel != nil {
		periodic = append(periodic, assist.BriefingScanJob())
	}
	if billingProvider != nil {
		periodic = append(periodic, billing.SyncJob())
	}
	if paymentProvider != nil {
		periodic = append(periodic, payments.RenewalsScanJob())
	}
	if identities != nil {
		periodic = append(periodic, messaging.DomainScanJob())
	}
	if mailer.Sender != nil {
		// Trial notices (decision 0064) only where email is set up: a
		// notice is recorded as it goes, so none is lost meanwhile.
		periodic = append(periodic, messaging.TrialScanJob())
		// Alerts to platform administrators about new and returning
		// errors (decision 0080); without email they wait, unmarked.
		periodic = append(periodic, messaging.ErrorAlertJob())
		// Event reminders (decision 0071): each is recorded as it goes.
		periodic = append(periodic, gatherings.ReminderScanJob())
	}
	client, err := jobs.NewWorker(pool, workers, concurrency, logger, reporter, periodic...)
	if err != nil {
		return err
	}
	if err := client.Start(ctx); err != nil {
		return fmt.Errorf("starting: %w", err)
	}
	// SES's bounces and complaints, read from their queue alongside the
	// jobs (decision 0028).
	intakeDone := make(chan struct{})
	if queue != nil {
		intake := &ses.Intake{
			Queue: queue, QueueURL: sesCfg.QueueURL, TopicARN: sesCfg.TopicARN,
			Verifier: ses.NewVerifier(sesCfg.Region, nil),
			Apply: func(ctx context.Context, events []messaging.Event) error {
				return messaging.ApplyEvents(ctx, pool, events)
			},
			Logger: logger,
		}
		go func() {
			defer close(intakeDone)
			intake.Run(ctx)
		}()
	} else {
		close(intakeDone)
	}
	scanDone := make(chan struct{})
	if scanQueueURL != "" {
		scanQueue, err := scan.NewQueue(ctx, filesCfg.Region)
		if err != nil {
			return err
		}
		intake := &scan.Intake{
			Queue: scanQueue, QueueURL: scanQueueURL, Bucket: filesCfg.Bucket, Logger: logger,
			Record: func(ctx context.Context, r scan.Result) error {
				return cases.RecordScan(ctx, pool, store, r.Key, cases.ScanStatus(r.Verdict))
			},
		}
		go func() {
			defer close(scanDone)
			intake.Run(ctx)
		}()
	} else {
		close(scanDone)
	}
	inboundDone := make(chan struct{})
	if inbound.Domain != "" {
		_, scanning := store.(*files.S3)
		receiver := &cases.Receiver{DB: pool, Files: store, Domain: inbound.Domain, Scanning: scanning, Logger: logger}
		if assistModel != nil {
			receiver.OnUnfiled = assist.QueueIntake(inserter)
			receiver.OnFiled = assist.QueueCaseAgent(inserter, time.Now)
		}
		var run func(context.Context)
		if inbound.SES() {
			sqsClient, s3Client, err := mailin.Clients(ctx)
			if err != nil {
				return err
			}
			run = (&mailin.SESIntake{
				Queue: sqsClient, QueueURL: inbound.QueueURL, TopicARN: inbound.TopicARN,
				Verifier: ses.NewVerifier(mailin.Region, nil), Objects: s3Client, Bucket: inbound.Bucket,
				Receive: receiver.Receive, Logger: logger,
			}).Run
		} else {
			run = (&mailin.DirIntake{Dir: inbound.Dir, Receive: receiver.Receive, Logger: logger}).Run
		}
		go func() {
			defer close(inboundDone)
			run(ctx)
		}()
	} else {
		close(inboundDone)
	}
	// The admin panel shows how this worker is set up (decision 0079):
	// the API cannot see its environment. Words only, never a key.
	modes := map[string]string{
		jobs.ModeEmail:          workerMailMode(from, sesOn, dir),
		jobs.ModeMeta:           social.Mode(meta),
		jobs.ModeMalwareScan:    scanMode(scanQueueURL),
		jobs.ModeInboundEmail:   inboundProvider(inbound),
		jobs.ModeErrorReporting: onOff(reportCfg.DSN != ""),
	}
	if err := jobs.RecordWorkerModes(ctx, pool, modes); err != nil {
		logger.Warn("the worker's setup was not recorded for the admin panel", "error", err)
	}
	logger.Info("worker started", "concurrency", concurrency, "mail", mailer.Sender != nil,
		"mail_provider", mailProvider(sesOn, dir), "social", social.Mode(meta), "assist", bedrock.Mode(assistModel), "malware_scan", scanQueueURL != "", "case_email", inboundProvider(inbound),
		"payments", payments.Mode(paymentProvider), "error_reporting", reportCfg.DSN != "")

	<-ctx.Done()
	logger.Info("shutdown started", "timeout", defaultShutdownTimeout.String())
	stopCtx, cancel := context.WithTimeout(context.Background(), defaultShutdownTimeout)
	defer cancel()
	if err := client.Stop(stopCtx); err != nil {
		return fmt.Errorf("stopping: %w", err)
	}
	for _, done := range []chan struct{}{intakeDone, scanDone, inboundDone} {
		select {
		case <-done:
		case <-stopCtx.Done():
		}
	}
	logger.Info("shutdown complete")
	return nil
}

// environment is ENVIRONMENT, as the API reads it, for error reports
// without SENTRY_ENVIRONMENT: production unless set.
func environment(getenv func(string) string) string {
	if v := strings.TrimSpace(getenv("ENVIRONMENT")); v != "" {
		return v
	}
	return "production"
}

// inboundProvider names where forwarded email comes from, for the log.
func inboundProvider(c mailin.Config) string {
	switch {
	case c.SES():
		return "ses"
	case c.Dir != "":
		return "dir"
	}
	return "off"
}

// workerMailMode names how the worker sends email, for the admin panel:
// off without MAIL_FROM.
func workerMailMode(from string, sesOn bool, dir string) string {
	if from == "" {
		return "off"
	}
	return mailProvider(sesOn, dir)
}

// scanMode names how documents are scanned for malware, for the admin
// panel: GuardDuty's results through SQS, or off (documents in a folder
// stay unscanned).
func scanMode(queueURL string) string {
	if queueURL != "" {
		return "guardduty"
	}
	return "off"
}

func onOff(on bool) string {
	if on {
		return "on"
	}
	return "off"
}

// mailProvider names the mail provider for the log.
func mailProvider(sesOn bool, dir string) string {
	switch {
	case sesOn:
		return "ses"
	case dir != "":
		return "files"
	}
	return "none"
}

func positive(s string, fallback int) (int, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return fallback, nil
	}
	n, err := strconv.Atoi(s)
	if err != nil || n < 1 {
		return 0, errors.New("must be a whole number above zero")
	}
	return n, nil
}

// quietCases gives the automatic case reminder the cases that went quiet
// (decision 0051): package messaging cannot import package cases.
func quietCases(ctx context.Context, tx pgx.Tx) ([]messaging.QuietCase, error) {
	found, err := cases.QuietAssignedCases(ctx, tx)
	if err != nil {
		return nil, err
	}
	out := make([]messaging.QuietCase, len(found))
	for i, c := range found {
		out[i] = messaging.QuietCase{ID: c.ID, Number: c.Number, AssigneeID: c.AssigneeID, QuietSince: c.QuietSince}
	}
	return out, nil
}
