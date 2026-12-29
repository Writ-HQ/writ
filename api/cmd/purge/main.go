// Command purge removes data for good (docs/decisions/0021). Writ itself
// only marks rows deleted; this operator tool is the one way rows go.
//
//	purge erase -tenant ID -person ID -reason TEXT
//	    erase a person who asked to be, with everyone merged into them
//	    and their cases, and remove the tenant's import and export files;
//	    keeps fingerprints of their addresses and numbers keyed with
//	    ERASURE_KEY, the API's key, which erase requires
//	purge retention
//	    remove what has been kept longer than the retention periods; run
//	    it daily
//
// It connects with DATABASE_URL, which must be writ_owner: the database
// allows the deletes to no other role. It prints counts and ids only,
// never personal data. The reason is kept in the audit log: give a
// ticket number, not a name.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/google/uuid"

	"github.com/Writ-HQ/writ/api/internal/contacts"
	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/files"
	"github.com/Writ-HQ/writ/api/internal/purge"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := run(ctx, os.Args[1:], os.Getenv, os.Stdout, time.Now)
	stop()
	if err != nil {
		fmt.Fprintln(os.Stderr, "purge:", err)
		os.Exit(1)
	}
}

var errUsage = errors.New("usage: purge erase -tenant ID -person ID -reason TEXT | purge retention")

func run(ctx context.Context, args []string, getenv func(string) string, out io.Writer, now func() time.Time) error {
	if len(args) == 0 || (args[0] != "erase" && args[0] != "retention") {
		return errUsage
	}
	var tenantID, personID uuid.UUID
	var reason string
	if args[0] == "erase" {
		flags := flag.NewFlagSet("erase", flag.ContinueOnError)
		flags.SetOutput(io.Discard)
		tenant := flags.String("tenant", "", "the tenant's id")
		person := flags.String("person", "", "the person's id")
		flags.StringVar(&reason, "reason", "", "why: a ticket number, never personal data")
		if err := flags.Parse(args[1:]); err != nil || flags.NArg() != 0 {
			return errUsage
		}
		var err error
		if tenantID, err = uuid.Parse(*tenant); err != nil {
			return errors.New("-tenant must be a tenant id")
		}
		if personID, err = uuid.Parse(*person); err != nil {
			return errors.New("-person must be a person id")
		}
	} else if len(args) != 1 {
		return errUsage
	}
	// Erasing keeps keyed fingerprints; without the key it refuses, rather
	// than keep fingerprints that could be guessed or that imports could
	// not match.
	var key contacts.ErasureKey
	if args[0] == "erase" {
		var err error
		if key, err = contacts.ParseErasureKey(getenv("ERASURE_KEY")); err != nil {
			return err
		}
	}

	// Import and export files (decision 0032): FILES_BUCKET or FILES_DIR,
	// the same as the API's and the worker's.
	store, err := files.FromEnv(ctx, getenv)
	if err != nil {
		return err
	}

	url := getenv("DATABASE_URL")
	if url == "" {
		return errors.New("DATABASE_URL is required")
	}
	// database.Open never puts the URL, which holds the password, in an
	// error.
	pool, err := database.Open(ctx, url)
	if err != nil {
		return err
	}
	defer pool.Close()

	if args[0] == "erase" {
		erased, err := purge.Erase(ctx, pool, store, key, tenantID, personID, reason)
		if err != nil {
			return err
		}
		_, _ = fmt.Fprintf(out, "erased person %s: %d people (with merged duplicates), %d cases, %d documents, %d conversations, %d activities, %d tasks, %d memberships, %d places and hours on shifts, %d petition signatures, %d event answers, %d AI suggestions; removed %d import files and %d export files; kept %d fingerprints for imports to skip\n",
			personID, erased.People, erased.Cases, erased.Documents, erased.Conversations, erased.Activities, erased.Tasks, erased.Memberships, erased.Volunteering, erased.Petitions, erased.Events, erased.Suggestions, erased.Imports, erased.Exports, erased.Fingerprints)
		return nil
	}
	// Each run is recorded for the admin panel (decision 0079), which
	// warns when none has finished well for a day and a half.
	runID, err := purge.StartRun(ctx, pool, now())
	if err != nil {
		return err
	}
	purged, err := purge.Retention(ctx, pool, store, now(), purge.DefaultPeriods)
	outcome := purge.OutcomeSucceeded
	if err != nil {
		outcome = purge.OutcomeFailed
	}
	// A cancelled run is still recorded as failed.
	if finishErr := purge.FinishRun(context.WithoutCancel(ctx), pool, runID, now(), outcome, purged); finishErr != nil {
		return errors.Join(err, finishErr)
	}
	if err != nil {
		return err
	}
	_, _ = fmt.Fprintf(out, "retention: %d tenants; removed %d people, %d cases, %d documents, %d emails, %d import files, %d unconfirmed signups, %d conversations, %d posts, %d pictures, %d organisations, %d activities, %d tasks, %d memberships, %d shifts, places and hours, %d petitions and signatures, %d events and answers, %d AI suggestions, %d audit events, %d security events, %d webhook deliveries, %d API key usage counts, %d account sign-ups, %d invitations to Writ\n",
		purged.Tenants, purged.People, purged.Cases, purged.Documents, purged.Emails, purged.ImportFiles, purged.Signups, purged.Conversations, purged.Posts, purged.Pictures, purged.Organisations, purged.Activities, purged.Tasks, purged.Memberships, purged.Volunteering, purged.Petitions, purged.Events, purged.Suggestions, purged.AuditEvents, purged.SecurityEvents, purged.WebhookDeliveries, purged.APIKeyUses, purged.AccountSignUps, purged.WorkspaceInvitations)
	return nil
}
