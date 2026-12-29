// Package purge removes data for good (docs/decisions/0021): one person
// who asked to be erased, and whatever has been kept longer than the
// retention periods. Everywhere else, Writ only marks rows deleted.
//
// It owns no tables. It calls each module's purge functions, inside
// database.WithPurge, one tenant per transaction. Only the operator tool
// cmd/purge uses it, connected as writ_owner.
package purge

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/activities"
	"github.com/Writ-HQ/writ/api/internal/apikeys"
	"github.com/Writ-HQ/writ/api/internal/assist"
	"github.com/Writ-HQ/writ/api/internal/audit"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/cases"
	"github.com/Writ-HQ/writ/api/internal/contacts"
	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/errtrack"
	"github.com/Writ-HQ/writ/api/internal/exports"
	"github.com/Writ-HQ/writ/api/internal/files"
	"github.com/Writ-HQ/writ/api/internal/forms"
	"github.com/Writ-HQ/writ/api/internal/gatherings"
	"github.com/Writ-HQ/writ/api/internal/imports"
	"github.com/Writ-HQ/writ/api/internal/mailboxes"
	"github.com/Writ-HQ/writ/api/internal/memberships"
	"github.com/Writ-HQ/writ/api/internal/messaging"
	"github.com/Writ-HQ/writ/api/internal/payments"
	"github.com/Writ-HQ/writ/api/internal/petitions"
	"github.com/Writ-HQ/writ/api/internal/shifts"
	"github.com/Writ-HQ/writ/api/internal/signin"
	"github.com/Writ-HQ/writ/api/internal/social"
	"github.com/Writ-HQ/writ/api/internal/tasks"
	"github.com/Writ-HQ/writ/api/internal/tenants"
	"github.com/Writ-HQ/writ/api/internal/webhooks"
)

// Errors from Erase.
var (
	ErrNoSuchPerson     = errors.New("purge: the tenant has no such person")
	ErrImportCommitting = errors.New("purge: one of the tenant's imports is being committed; erase once it has finished")
	ErrInvalidReason    = errors.New("purge: the reason must be 1 to 200 characters")
)

// Periods are how long data is kept.
type Periods struct {
	// Deleted is how long people and cases stay restorable after they
	// are deleted.
	Deleted time.Duration
	// ImportFiles is how long an import's file and preview are kept
	// after it last changed.
	ImportFiles time.Duration
	// Logs is how long the audit log and security events are kept.
	Logs time.Duration
	// ClosedCaseDocuments is how long the documents on a case are kept
	// after it is closed (decision 0036). The case itself stays.
	ClosedCaseDocuments time.Duration
}

// DefaultPeriods are the retention periods of decision 0021.
var DefaultPeriods = Periods{
	Deleted:     90 * 24 * time.Hour,
	ImportFiles: 30 * 24 * time.Hour,
	Logs:        730 * 24 * time.Hour,
	// Two years, as the audit log.
	ClosedCaseDocuments: 730 * 24 * time.Hour,
}

// Erased is what an erasure removed.
type Erased struct {
	// People counts the person and the duplicates merged into them.
	People int64
	Cases  int64
	// Documents are the files on their cases.
	Documents int64
	// Activities are the calls, meetings and notes on their records
	// (decision 0054).
	Activities int64
	// Tasks are the team's tasks about them, whose titles may name them
	// (decision 0055).
	Tasks int64
	// Memberships are their memberships, with every term (decision 0062).
	Memberships int64
	// Volunteering is their places on shifts and hours given (decision
	// 0063).
	Volunteering int64
	// Petitions are their signatures on petitions (decision 0068).
	Petitions int64
	// Events are their answers to events (decision 0071).
	Events int64
	// Suggestions are what AI assistants proposed about them (decision
	// 0094).
	Suggestions int64
	// Conversations are the threads in the social inbox linked to them,
	// conversations and comment threads, with the commenter's other
	// comment threads on the same account (decision 0035).
	Conversations int64
	// Imports and Exports count the files removed.
	Imports int64
	Exports int64
	// Fingerprints counts the addresses and numbers kept so that imports
	// skip them (contacts.RememberErased).
	Fingerprints int64
}

// Erase removes a person for good, with everyone merged into them, their
// cases, the social inbox's conversations linked to them, their place in
// past mailings' recipients, and every import and export file of the
// tenant that could hold them. reason says why, for the audit log: a ticket number, never
// personal data. The audit log keeps that the person was erased, by id.
// key keys the fingerprints kept of their addresses and numbers
// (ERASURE_KEY, the same key as the API's); without it nothing is erased.
// The files are deleted from store once the database has forgotten them:
// the tenant's whole imports and exports folders, so a file no row
// points at goes too. If that fails, the person is still erased and the
// error says so; the bucket's lifecycle rule removes the files later.
func Erase(ctx context.Context, db database.Beginner, store files.Store, key contacts.ErasureKey, tenantID, personID uuid.UUID, reason string) (Erased, error) {
	if !key.IsSet() {
		return Erased{}, contacts.ErrNoErasureKey
	}
	reason = strings.TrimSpace(reason)
	if reason == "" || utf8.RuneCountInString(reason) > 200 {
		return Erased{}, ErrInvalidReason
	}
	var (
		out          Erased
		documentKeys []string
	)
	err := database.WithPurge(ctx, db, tenantID, func(tx pgx.Tx) error {
		out = Erased{}
		committing, err := imports.Committing(ctx, tx)
		if err != nil {
			return err
		}
		if committing {
			return ErrImportCommitting
		}
		ids, err := contacts.ErasureSet(ctx, tx, personID)
		if err != nil {
			return err
		}
		if len(ids) == 0 {
			return ErrNoSuchPerson
		}
		// Emails from people's own mailboxes to them (decision 0086).
		if _, err = mailboxes.PurgeEmailsOf(ctx, tx, ids); err != nil {
			return err
		}
		if out.Cases, documentKeys, err = cases.PurgeCasesOf(ctx, tx, ids); err != nil {
			return err
		}
		out.Documents = int64(len(documentKeys))
		if _, err = messaging.PurgeRecipientsOf(ctx, tx, ids); err != nil {
			return err
		}
		if _, err = forms.PurgeSubmissionsOf(ctx, tx, ids); err != nil {
			return err
		}
		if out.Conversations, err = social.PurgeThreadsOf(ctx, tx, ids); err != nil {
			return err
		}
		if _, err = payments.ForgetPayersOf(ctx, tx, ids); err != nil {
			return err
		}
		if out.Activities, err = activities.PurgeActivitiesOf(ctx, tx, ids); err != nil {
			return err
		}
		if out.Tasks, err = tasks.PurgeTasksOf(ctx, tx, ids); err != nil {
			return err
		}
		if out.Suggestions, err = assist.PurgeSuggestionsOf(ctx, tx, ids); err != nil {
			return err
		}
		if out.Memberships, err = memberships.PurgeMembershipsOf(ctx, tx, ids); err != nil {
			return err
		}
		if out.Volunteering, err = shifts.PurgeShiftsOf(ctx, tx, ids); err != nil {
			return err
		}
		if out.Petitions, err = petitions.PurgePetitionsOf(ctx, tx, ids); err != nil {
			return err
		}
		if out.Events, err = gatherings.PurgeEventsOf(ctx, tx, ids); err != nil {
			return err
		}
		// Before the people go: their addresses and numbers are read
		// from them.
		if out.Fingerprints, err = contacts.RememberErased(ctx, tx, key, tenantID, ids); err != nil {
			return err
		}
		if out.People, err = contacts.PurgePeople(ctx, tx, ids); err != nil {
			return err
		}
		importKeys, err := imports.ClearFiles(ctx, tx, nil)
		if err != nil {
			return err
		}
		exportKeys, err := exports.ExpireAll(ctx, tx)
		if err != nil {
			return err
		}
		out.Imports, out.Exports = int64(len(importKeys)), int64(len(exportKeys))
		return audit.Record(ctx, tx, audit.Event{
			TenantID: tenantID, Action: "person.erased", EntityType: "person", EntityID: personID,
			Metadata: map[string]any{
				"reason": reason, "people": out.People, "cases": out.Cases, "documents": out.Documents, "conversations": out.Conversations,
				"activities": out.Activities, "tasks": out.Tasks, "memberships": out.Memberships, "volunteering": out.Volunteering, "petitions": out.Petitions, "events": out.Events, "suggestions": out.Suggestions, "imports": out.Imports, "exports": out.Exports, "fingerprints": out.Fingerprints,
			},
		})
	})
	if err != nil {
		return out, err
	}
	if err := store.Delete(ctx, documentKeys...); err != nil {
		return out, fmt.Errorf("purge: the person is erased, but deleting the documents on their cases failed (delete them by hand; the keys are in the bucket under the cases' folders): %w", err)
	}
	if err := deleteFolders(ctx, store, tenantID); err != nil {
		return out, fmt.Errorf("purge: the person is erased, but deleting the tenant's import and export files failed (the bucket's lifecycle rule removes them later): %w", err)
	}
	return out, nil
}

// deleteFolders deletes every import and export file of a tenant's.
func deleteFolders(ctx context.Context, store files.Store, tenantID uuid.UUID) error {
	for _, prefix := range []string{files.ImportsPrefix(tenantID), files.ExportsPrefix(tenantID)} {
		if _, err := store.DeletePrefix(ctx, prefix); err != nil {
			return err
		}
	}
	return nil
}

// Purged is what a retention run removed.
type Purged struct {
	Tenants int
	People  int64
	Cases   int64
	// Documents are those on the cases removed, those deleted earlier
	// than Periods.Deleted ago, and those of cases closed longer than
	// Periods.ClosedCaseDocuments, files and rows.
	Documents int64
	// Emails are forwarded email deleted earlier than Periods.Deleted ago,
	// and email no one filed for cases.UnfiledEmailKept (decision 0037).
	Emails      int64
	ImportFiles int64
	// Signups are requests through signup forms never confirmed, whose
	// link has expired.
	Signups int64
	// Conversations are the social inbox's threads, conversations and
	// comment threads: deleted ones, and those of people purged.
	Conversations int64
	// Posts are scheduled posts deleted earlier than Periods.Deleted ago.
	Posts int64
	// Organisations are those deleted earlier than Periods.Deleted ago,
	// with every link to them (decision 0049).
	Organisations int64
	// Activities are those deleted earlier than Periods.Deleted ago, and
	// those of people purged (decision 0054).
	Activities int64
	// Tasks are those deleted earlier than Periods.Deleted ago, and those
	// about people purged (decision 0055).
	Tasks int64
	// Memberships are those deleted earlier than Periods.Deleted ago, and
	// those of people purged, with their terms (decision 0062).
	Memberships int64
	// Volunteering is the shifts and hours deleted earlier than
	// Periods.Deleted ago, the places on those shifts, the places and
	// hours of people purged, and holds on shifts that ran out
	// (decision 0063).
	Volunteering int64
	// Petitions are the petitions deleted earlier than Periods.Deleted
	// ago with their signatures, the signatures of people purged, and
	// signatures never confirmed that ran out (decision 0068).
	Petitions int64
	// Events are the events deleted earlier than Periods.Deleted ago with
	// their answers, the answers of people purged, and requests never
	// confirmed whose link ran out (decision 0071).
	Events int64
	// Pictures are those of the posts removed, those on no post for
	// social.LooseMediaKept (decision 0034), files and rows, and those of
	// signup forms deleted earlier than Periods.Deleted ago (decision
	// 0045), files only: the form stays, marked deleted.
	Pictures int64
	// WebhookDeliveries are deliveries older than webhooks.DeliveriesKept
	// (decision 0059). They hold ids only, so their removal is not
	// recorded in the audit log.
	WebhookDeliveries int64
	// Suggestions are AI assistants' suggestions older than
	// assist.SuggestionsKept, and those about people purged (decision
	// 0094).
	Suggestions int64
	// AssistUsage is the per-day token counts older than
	// assist.UsageKept. Numbers only, so not recorded in the audit log.
	AssistUsage int64
	// APIKeyUses are API keys' per-day request counts older than
	// apikeys.UsesKept (decision 0056). They hold ids only, so their
	// removal is not recorded in the audit log.
	APIKeyUses     int64
	AuditEvents    int64
	SecurityEvents int64
	// AccountSignUps are accounts being created, or that were, whose
	// emailed code has run out (decision 0069).
	AccountSignUps int64
	// WorkspaceInvitations are invitations to Writ itself that ended.
	WorkspaceInvitations int64
	// ErrorEvents are occurrences of errors older than errtrack.Kept, and
	// ErrorGroups the errors left with none (decision 0080).
	ErrorEvents int64
	ErrorGroups int64
}

// Retention removes what has been kept longer than the periods allow, as
// of now: people and cases deleted earlier than p.Deleted ago, import
// files unchanged for p.ImportFiles, and audit and security events older
// than p.Logs, and scheduled posts deleted earlier than p.Deleted ago,
// with their pictures, and pictures on no post for a day; the pictures of
// signup forms deleted earlier than p.Deleted ago; API keys' per-day
// counts older than a year; documents on
// cases deleted earlier than p.Deleted ago, and on cases closed longer
// than p.ClosedCaseDocuments.
// Conversations and comment threads in the social inbox someone deleted
// cannot be restored, and go at once. Each tenant is one transaction; a tenant that had
// anything removed gets an audit event saying how much. Running it twice
// removes nothing the second time. Import files and pictures are deleted from store
// after their tenant's transaction commits; the bucket's lifecycle rule
// removes any a failure leaves (decision 0032).
func Retention(ctx context.Context, db database.Beginner, store files.Store, now time.Time, p Periods) (Purged, error) {
	var out Purged
	var ids []uuid.UUID
	err := database.WithPurge(ctx, db, uuid.Nil, func(tx pgx.Tx) error {
		var err error
		ids, err = tenants.AllIDs(ctx, tx)
		return err
	})
	if err != nil {
		return out, err
	}
	for _, id := range ids {
		got, err := retainTenant(ctx, db, store, id, now, p)
		if err != nil {
			return out, err
		}
		out.Tenants++
		out.People += got.People
		out.Cases += got.Cases
		out.Documents += got.Documents
		out.Emails += got.Emails
		out.ImportFiles += got.ImportFiles
		out.Signups += got.Signups
		out.Conversations += got.Conversations
		out.Posts += got.Posts
		out.Organisations += got.Organisations
		out.Activities += got.Activities
		out.Tasks += got.Tasks
		out.Memberships += got.Memberships
		out.Volunteering += got.Volunteering
		out.Petitions += got.Petitions
		out.Events += got.Events
		out.Pictures += got.Pictures
		out.AuditEvents += got.AuditEvents
		out.WebhookDeliveries += got.WebhookDeliveries
		out.APIKeyUses += got.APIKeyUses
		out.Suggestions += got.Suggestions
		out.AssistUsage += got.AssistUsage
	}
	err = database.WithPurge(ctx, db, uuid.Nil, func(tx pgx.Tx) error {
		var err error
		if out.SecurityEvents, err = auth.PurgeSecurityEventsBefore(ctx, tx, now.Add(-p.Logs)); err != nil {
			return err
		}
		if out.AccountSignUps, err = signin.PurgeSignUps(ctx, tx, now); err != nil {
			return err
		}
		if out.WorkspaceInvitations, err = tenants.PurgeWorkspaceInvitations(ctx, tx, now.Add(-p.Deleted)); err != nil {
			return err
		}
		out.ErrorEvents, out.ErrorGroups, err = errtrack.Purge(ctx, tx, now.Add(-errtrack.Kept))
		return err
	})
	return out, err
}

func retainTenant(ctx context.Context, db database.Beginner, store files.Store, tenantID uuid.UUID, now time.Time, p Periods) (Purged, error) {
	var (
		out  Purged
		keys []string
	)
	err := database.WithPurge(ctx, db, tenantID, func(tx pgx.Tx) error {
		out = Purged{}
		deleted := now.Add(-p.Deleted)
		var err error
		var documentKeys []string
		if out.Cases, documentKeys, err = cases.PurgeDeletedCases(ctx, tx, deleted); err != nil {
			return err
		}
		if err := cases.PurgeDeletedAgencies(ctx, tx, deleted); err != nil {
			return err
		}
		// Whoever was merged into someone deleted was deleted no later
		// than them, so the list holds every duplicate it needs to.
		people, err := contacts.PeopleDeletedBefore(ctx, tx, deleted)
		if err != nil {
			return err
		}
		n, more, err := cases.PurgeCasesOf(ctx, tx, people)
		if err != nil {
			return err
		}
		out.Cases += n
		documentKeys = append(documentKeys, more...)
		old, err := cases.PurgeOldDocuments(ctx, tx, deleted, now.Add(-p.ClosedCaseDocuments))
		if err != nil {
			return err
		}
		documentKeys = append(documentKeys, old...)
		out.Documents = int64(len(documentKeys))
		var mailKeys []string
		if out.Emails, mailKeys, err = cases.PurgeOldEmails(ctx, tx, deleted, now.Add(-cases.UnfiledEmailKept)); err != nil {
			return err
		}
		documentKeys = append(documentKeys, mailKeys...)
		if _, err = messaging.PurgeRecipientsOf(ctx, tx, people); err != nil {
			return err
		}
		if _, err = forms.PurgeSubmissionsOf(ctx, tx, people); err != nil {
			return err
		}
		if out.Conversations, err = social.PurgeThreadsOf(ctx, tx, people); err != nil {
			return err
		}
		if _, err = mailboxes.PurgeEmailsOf(ctx, tx, people); err != nil {
			return err
		}
		if out.Activities, err = activities.PurgeActivitiesOf(ctx, tx, people); err != nil {
			return err
		}
		deletedActivities, err := activities.PurgeDeletedActivities(ctx, tx, deleted)
		if err != nil {
			return err
		}
		out.Activities += deletedActivities
		if _, err = payments.ForgetPayersOf(ctx, tx, people); err != nil {
			return err
		}
		if out.Tasks, err = tasks.PurgeTasksOf(ctx, tx, people); err != nil {
			return err
		}
		deletedTasks, err := tasks.PurgeDeletedTasks(ctx, tx, deleted)
		if err != nil {
			return err
		}
		out.Tasks += deletedTasks
		if out.Suggestions, err = assist.PurgeSuggestionsOf(ctx, tx, people); err != nil {
			return err
		}
		oldSuggestions, err := assist.PurgeOldSuggestions(ctx, tx, now)
		if err != nil {
			return err
		}
		out.Suggestions += oldSuggestions
		if out.Memberships, err = memberships.PurgeMembershipsOf(ctx, tx, people); err != nil {
			return err
		}
		deletedMemberships, err := memberships.PurgeDeletedMemberships(ctx, tx, deleted)
		if err != nil {
			return err
		}
		out.Memberships += deletedMemberships
		if out.Volunteering, err = shifts.PurgeShiftsOf(ctx, tx, people); err != nil {
			return err
		}
		retained, err := shifts.PurgeShiftsRetention(ctx, tx, deleted, now)
		if err != nil {
			return err
		}
		out.Volunteering += retained
		if out.Petitions, err = petitions.PurgePetitionsOf(ctx, tx, people); err != nil {
			return err
		}
		retainedPetitions, err := petitions.PurgePetitionsRetention(ctx, tx, deleted, now)
		if err != nil {
			return err
		}
		out.Petitions += retainedPetitions
		if out.Events, err = gatherings.PurgeEventsOf(ctx, tx, people); err != nil {
			return err
		}
		retainedEvents, err := gatherings.PurgeEventsRetention(ctx, tx, deleted, now)
		if err != nil {
			return err
		}
		out.Events += retainedEvents
		if out.People, err = contacts.PurgePeople(ctx, tx, people); err != nil {
			return err
		}
		if out.Organisations, err = contacts.PurgeDeletedOrganisations(ctx, tx, deleted); err != nil {
			return err
		}
		if out.Signups, err = forms.PurgeUnconfirmed(ctx, tx, now); err != nil {
			return err
		}
		deletedThreads, err := social.PurgeDeletedThreads(ctx, tx, now)
		if err != nil {
			return err
		}
		out.Conversations += deletedThreads
		var pictureKeys []string
		if out.Posts, pictureKeys, err = social.PurgeDeletedPosts(ctx, tx, deleted); err != nil {
			return err
		}
		loose, err := social.PurgeLooseMedia(ctx, tx, now.Add(-social.LooseMediaKept))
		if err != nil {
			return err
		}
		pictureKeys = append(pictureKeys, loose...)
		formPictures, err := forms.PurgeDeletedPictures(ctx, tx, deleted)
		if err != nil {
			return err
		}
		pictureKeys = append(pictureKeys, formPictures...)
		out.Pictures = int64(len(pictureKeys))
		filesBefore := now.Add(-p.ImportFiles)
		if keys, err = imports.ClearFiles(ctx, tx, &filesBefore); err != nil {
			return err
		}
		out.ImportFiles = int64(len(keys))
		keys = append(keys, pictureKeys...)
		keys = append(keys, documentKeys...)
		if out.AuditEvents, err = audit.PurgeBefore(ctx, tx, now.Add(-p.Logs)); err != nil {
			return err
		}
		if out.WebhookDeliveries, err = webhooks.Purge(ctx, tx, now); err != nil {
			return err
		}
		// Disconnected mailboxes hold no password; their rows go after
		// mailboxes.Kept (decision 0086).
		if _, err = mailboxes.Purge(ctx, tx, now); err != nil {
			return err
		}
		// Emails that went or failed: a sent one is on the timeline.
		if _, err = mailboxes.PurgeFinishedEmails(ctx, tx, now); err != nil {
			return err
		}
		// Sending domains removed a month ago whose SES identity is gone
		// (decision 0091).
		if _, err = messaging.PurgeRemovedDomains(ctx, tx, now); err != nil {
			return err
		}
		if out.APIKeyUses, err = apikeys.PurgeUses(ctx, tx, now); err != nil {
			return err
		}
		if out.AssistUsage, err = assist.PurgeUsage(ctx, tx, now); err != nil {
			return err
		}
		if out.People+out.Cases+out.Documents+out.Emails+out.ImportFiles+out.Signups+out.Conversations+out.Posts+out.Pictures+out.AuditEvents+out.Organisations+out.Activities+out.Tasks+out.Memberships+out.Volunteering+out.Petitions+out.Events+out.Suggestions == 0 {
			return nil
		}
		return audit.Record(ctx, tx, audit.Event{
			TenantID: tenantID, Action: "retention.purged", EntityType: "tenant", EntityID: tenantID,
			Metadata: map[string]any{
				"people": out.People, "cases": out.Cases, "documents": out.Documents, "emails": out.Emails,
				"import_files": out.ImportFiles, "signups": out.Signups, "conversations": out.Conversations,
				"posts": out.Posts, "pictures": out.Pictures, "audit_events": out.AuditEvents,
				"organisations": out.Organisations, "activities": out.Activities, "tasks": out.Tasks,
				"memberships": out.Memberships, "volunteering": out.Volunteering, "petitions": out.Petitions,
				"suggestions": out.Suggestions,
				"events":      out.Events,
			},
		})
	})
	if err != nil {
		return out, err
	}
	return out, store.Delete(ctx, keys...)
}
