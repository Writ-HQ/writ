package database_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/Writ-HQ/writ/api/internal/audit/auditdb"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/auth/authdb"
	"github.com/Writ-HQ/writ/api/internal/cases/casesdb"
	"github.com/Writ-HQ/writ/api/internal/contacts/contactsdb"
	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/database/dbtest"
	"github.com/Writ-HQ/writ/api/internal/exports/exportsdb"
	"github.com/Writ-HQ/writ/api/internal/files"
	"github.com/Writ-HQ/writ/api/internal/forms/formsdb"
	"github.com/Writ-HQ/writ/api/internal/imports/importsdb"
	"github.com/Writ-HQ/writ/api/internal/messaging/messagingdb"
	"github.com/Writ-HQ/writ/api/internal/social/socialdb"
	"github.com/Writ-HQ/writ/api/internal/tenants/tenantsdb"
)

var db *dbtest.DB

func TestMain(m *testing.M) { os.Exit(dbtest.Run(m, &db)) }

// SQLSTATE 42501, insufficient_privilege: raised for a missing table
// privilege, for a row-level security violation and by the audit_log
// triggers.
const insufficientPrivilege = "42501"

func requireSQLState(t *testing.T, err error, want string) {
	t.Helper()
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) {
		t.Fatalf("error = %v, want a PostgreSQL error with SQLSTATE %s", err, want)
	}
	if pgErr.Code != want {
		t.Fatalf("SQLSTATE = %s (%s), want %s", pgErr.Code, pgErr.Message, want)
	}
}

// fixture is two tenants, each with one member and one audit event. All of
// it is fictional.
type fixture struct {
	a, b tenantData
}

type tenantData struct {
	tenant     tenantsdb.Tenant
	user       authdb.User
	membership tenantsdb.Membership
	event      auditdb.AuditLog
	// invitation is to an address no user has.
	invitation tenantsdb.Invitation
	// person lives in household, has one email address and one phone
	// number, and carries tag. Every tenant's household is at the same
	// address and every tenant's tag has the same name: they are still
	// separate.
	household contactsdb.Household
	person    contactsdb.Person
	tag       contactsdb.Tag
	// consent is the person's one change of consent: opted in to email.
	consent contactsdb.ConsentEvent
	// field is a text field, in which person has a value.
	field contactsdb.CustomField
	// list is a list of French speakers, assigned to user.
	list contactsdb.List
	// caseRow is case number 1, for person, filed under topic and
	// assigned to user, with one note and one history entry.
	topic   casesdb.CaseTopic
	caseRow casesdb.Case
	note    casesdb.CaseNote
	// document is a PDF on caseRow (its file is in no store).
	document casesdb.CaseDocument
	// mailbox is the tenant's forwarding address; filedEmail is filed on
	// caseRow and unfiledEmail waits to be filed (decision 0037).
	mailbox      casesdb.CaseMailbox
	filedEmail   casesdb.CaseEmail
	unfiledEmail casesdb.CaseEmail
	// imported is an uploaded import.
	imported importsdb.Import
	// exported is an export being prepared.
	exported exportsdb.CreateExportRow
	// mailing is being sent to person, the recipient; tokenHash is the
	// recipient's unsubscribe token hash. The tenant also has mail
	// settings and one suppressed address.
	mailing   messagingdb.Mailing
	recipient messagingdb.MailingRecipient
	tokenHash []byte
	// form is an open signup form; signup is a request through it that
	// person confirmed, by the link whose token hash is signupHash.
	form       formsdb.SignupForm
	signup     formsdb.SignupSubmission
	signupHash []byte
	// account is a connected Facebook Page; thread is a conversation on
	// it, linked to person, holding message, from them; post is a draft
	// for the Page.
	account socialdb.SocialAccount
	thread  socialdb.SocialThread
	message socialdb.SocialMessage
	post    socialdb.SocialPost
	// media is a picture on post.
	media socialdb.SocialMedium
}

func newFixture(t *testing.T) fixture {
	t.Helper()
	return fixture{a: seedTenant(t), b: seedTenant(t)}
}

func seedTenant(t *testing.T) tenantData {
	t.Helper()
	ctx := t.Context()

	var d tenantData
	d.user = provisionUser(t)
	// The caller chooses the tenant's id, so that the transaction can act
	// as that tenant while creating it.
	tenantID := uuid.Must(uuid.NewV7())
	err := database.WithTenant(ctx, db.App, tenantID, d.user.ID, func(tx pgx.Tx) error {
		var err error
		suffix := randomSuffix()
		d.tenant, err = tenantsdb.New(tx).CreateTenant(ctx, tenantsdb.CreateTenantParams{
			ID:            tenantID,
			Name:          "Example Campaign " + suffix,
			Slug:          "example-" + suffix,
			Kind:          "campaign",
			DefaultLocale: "en",
			BillingStatus: "comped",
			TimeZone:      "America/Toronto",
		})
		if err != nil {
			return err
		}
		d.membership, err = tenantsdb.New(tx).CreateMembership(ctx, tenantsdb.CreateMembershipParams{
			TenantID: d.tenant.ID,
			UserID:   d.user.ID,
			Role:     "staff",
			Status:   "active",
		})
		if err != nil {
			return err
		}
		d.event, err = auditdb.New(tx).InsertAuditEvent(ctx, auditEvent(d.tenant.ID, d.user.ID))
		return err
	})
	if err != nil {
		t.Fatalf("seeding tenant data: %v", err)
	}
	d.invitation, _ = addInvitation(t, d, "invitee-"+randomSuffix()+"@example.test", "staff")
	seedPerson(t, &d)
	seedCase(t, &d)
	err = inUserAndTenant(t, d.tenant.ID, d.user.ID, func(tx pgx.Tx) error {
		var err error
		// The file itself would be in the store (decision 0032); these
		// tests need only the row.
		id := uuid.Must(uuid.NewV7())
		key := files.ImportKey(d.tenant.ID, id)
		d.imported, err = importsdb.New(tx).CreateImport(ctx, importsdb.CreateImportParams{
			ID: id, FileKey: &key, Delimiter: ",", Columns: []byte(`[{"index":0,"name":"first"}]`),
			RowCount: 1, CreatedBy: d.user.ID, Source: "csv",
		})
		if err != nil {
			return err
		}
		d.exported, err = exportsdb.New(tx).CreateExport(ctx, exportsdb.CreateExportParams{Language: "en", CreatedBy: d.user.ID})
		return err
	})
	if err != nil {
		t.Fatalf("seeding an import: %v", err)
	}
	seedMailing(t, &d)
	seedForm(t, &d)
	seedSocial(t, &d)
	seedErasedFingerprint(t, &d)
	return d
}

func seedMailing(t *testing.T, d *tenantData) {
	t.Helper()
	ctx := t.Context()
	d.tokenHash = make([]byte, 32)
	_, _ = rand.Read(d.tokenHash)
	suppressed := make([]byte, 32)
	_, _ = rand.Read(suppressed)
	err := inUserAndTenant(t, d.tenant.ID, d.user.ID, func(tx pgx.Tx) error {
		q := messagingdb.New(tx)
		_, err := q.PutMailSettings(ctx, messagingdb.PutMailSettingsParams{
			FromName: "Example Campaign", ReplyTo: "office@example.test", PostalAddress: "1 Example St", UpdatedBy: d.user.ID,
		})
		if err != nil {
			return fmt.Errorf("settings: %w", err)
		}
		subject, body := "Town hall", "Join us on Monday."
		if d.mailing, err = q.CreateMailing(ctx, messagingdb.CreateMailingParams{
			Name: "Town hall", SubjectEn: &subject, BodyEn: &body, RequireOptIn: true, CreatedBy: d.user.ID,
		}); err != nil {
			return fmt.Errorf("mailing: %w", err)
		}
		if d.mailing, err = q.StartSending(ctx, messagingdb.StartSendingParams{Status: "sending",
			ID: d.mailing.ID, SentBy: uuid.NullUUID{UUID: d.user.ID, Valid: true}, RecipientCount: pgtype.Int4{Int32: 1, Valid: true},
		}); err != nil {
			return fmt.Errorf("sending: %w", err)
		}
		if _, err := q.AddRecipients(ctx, messagingdb.AddRecipientsParams{
			MailingID: d.mailing.ID, PersonIds: []uuid.UUID{d.person.ID}, Emails: []string{"alex@example.test"}, Languages: []string{"fr"},
		}); err != nil {
			return fmt.Errorf("recipients: %w", err)
		}
		ids, err := q.NextQueued(ctx, messagingdb.NextQueuedParams{MailingID: d.mailing.ID, Batch: 10})
		if err != nil {
			return fmt.Errorf("queue: %w", err)
		}
		claimed, err := q.Claim(ctx, messagingdb.ClaimParams{Ids: ids, Hashes: [][]byte{d.tokenHash}})
		if err != nil {
			return fmt.Errorf("claim: %w", err)
		}
		if len(claimed) != 1 {
			return fmt.Errorf("claimed %d recipients, want 1", len(claimed))
		}
		d.recipient = claimed[0]
		return q.Suppress(ctx, messagingdb.SuppressParams{AddressHash: suppressed, Reason: "bounced"})
	})
	if err != nil {
		t.Fatalf("seeding a mailing: %v", err)
	}
}

// seedErasedFingerprint keeps one fingerprint for d, as erasing someone
// would: as writ_owner, while purging.
func seedErasedFingerprint(t *testing.T, d *tenantData) {
	t.Helper()
	fp := make([]byte, 32)
	_, _ = rand.Read(fp)
	err := database.WithPurge(t.Context(), db.Owner, d.tenant.ID, func(tx pgx.Tx) error {
		_, err := contactsdb.New(tx).AddErasedFingerprints(t.Context(), contactsdb.AddErasedFingerprintsParams{
			Kinds: []string{"email"}, Fingerprints: [][]byte{fp},
		})
		return err
	})
	if err != nil {
		t.Fatalf("seeding a fingerprint: %v", err)
	}
}

// seedCase adds d's case, all fictional.
func seedCase(t *testing.T, d *tenantData) {
	t.Helper()
	ctx := t.Context()
	err := inUserAndTenant(t, d.tenant.ID, d.user.ID, func(tx pgx.Tx) error {
		q := casesdb.New(tx)
		var err error
		if d.topic, err = q.CreateTopic(ctx, "Passports"); err != nil {
			return fmt.Errorf("topic: %w", err)
		}
		number, err := q.NextCaseNumber(ctx)
		if err != nil {
			return fmt.Errorf("number: %w", err)
		}
		d.caseRow, err = q.CreateCase(ctx, casesdb.CreateCaseParams{
			Number: number, PersonID: d.person.ID, TopicID: uuid.NullUUID{UUID: d.topic.ID, Valid: true},
			Summary: "Passport renewal", AssigneeID: uuid.NullUUID{UUID: d.user.ID, Valid: true}, ConsentToAct: "none",
			CreatedBy: uuid.NullUUID{UUID: d.user.ID, Valid: true},
		})
		if err != nil {
			return fmt.Errorf("case: %w", err)
		}
		if d.note, err = q.AddCaseNote(ctx, casesdb.AddCaseNoteParams{
			CaseID: d.caseRow.ID, AuthorID: uuid.NullUUID{UUID: d.user.ID, Valid: true}, Body: "Called the passport office.",
		}); err != nil {
			return fmt.Errorf("note: %w", err)
		}
		docID := uuid.Must(uuid.NewV7())
		key, err := files.DocumentKey(d.tenant.ID, d.caseRow.ID, docID, "application/pdf")
		if err != nil {
			return err
		}
		if d.document, err = q.AddCaseDocument(ctx, casesdb.AddCaseDocumentParams{
			ID: docID, CaseID: d.caseRow.ID, Name: "Passport application.pdf", FileKey: key, ContentType: "application/pdf",
			ByteSize: 100, ScanStatus: "unscanned", UploadedBy: d.user.ID,
		}); err != nil {
			return fmt.Errorf("document: %w", err)
		}
		if err := seedCaseEmail(t, d, q); err != nil {
			return fmt.Errorf("case email: %w", err)
		}
		return q.RecordCaseEvent(ctx, casesdb.RecordCaseEventParams{
			CaseID: d.caseRow.ID, ActorID: uuid.NullUUID{UUID: d.user.ID, Valid: true}, Action: "created", Changes: []byte("{}"),
		})
	})
	if err != nil {
		t.Fatalf("seeding a case: %v", err)
	}
}

// The fixture's address and tag name, the same in every tenant.
const (
	fixtureAddressKey = "ca|nl|a1a 1a1|100 example st||st johns"
	fixtureTagName    = "Housing"
)

// seedPerson adds d's person, household and tag, all fictional.
func seedPerson(t *testing.T, d *tenantData) {
	t.Helper()
	ctx := t.Context()
	err := inUserAndTenant(t, d.tenant.ID, d.user.ID, func(tx pgx.Tx) error {
		q := contactsdb.New(tx)
		var err error
		region, postal := "NL", "A1A 1A1"
		d.household, err = q.CreateHousehold(ctx, contactsdb.CreateHouseholdParams{
			Line1: "100 Example St", City: "St. John's", Region: &region, PostalCode: &postal,
			Country: "CA", AddressKey: fixtureAddressKey,
		})
		if err != nil {
			return fmt.Errorf("household: %w", err)
		}
		language := "fr"
		d.person, err = q.CreatePerson(ctx, contactsdb.CreatePersonParams{
			HouseholdID: uuid.NullUUID{UUID: d.household.ID, Valid: true},
			FirstName:   "Alex", LastName: "Example", Language: &language,
		})
		if err != nil {
			return fmt.Errorf("person: %w", err)
		}
		if err := q.AddEmail(ctx, contactsdb.AddEmailParams{PersonID: d.person.ID, Email: "alex@example.test"}); err != nil {
			return fmt.Errorf("email: %w", err)
		}
		if err := q.AddPhone(ctx, contactsdb.AddPhoneParams{PersonID: d.person.ID, Number: "+17095550142", Kind: "mobile"}); err != nil {
			return fmt.Errorf("phone: %w", err)
		}
		if d.tag, err = q.CreateTag(ctx, fixtureTagName); err != nil {
			return fmt.Errorf("tag: %w", err)
		}
		if err := q.AddPersonTag(ctx, contactsdb.AddPersonTagParams{PersonID: d.person.ID, TagID: d.tag.ID}); err != nil {
			return fmt.Errorf("person tag: %w", err)
		}
		d.consent, err = q.RecordConsent(ctx, contactsdb.RecordConsentParams{
			PersonID: d.person.ID, Channel: "email", Status: "opted_in", Source: "signup_form",
			OccurredAt: time.Now(), RecordedBy: uuid.NullUUID{UUID: d.user.ID, Valid: true},
		})
		if err != nil {
			return fmt.Errorf("consent: %w", err)
		}
		if d.field, err = q.CreateField(ctx, contactsdb.CreateFieldParams{Label: "Ward", Kind: "text", Options: []string{}}); err != nil {
			return fmt.Errorf("field: %w", err)
		}
		if err := q.SetFieldValue(ctx, contactsdb.SetFieldValueParams{PersonID: d.person.ID, FieldID: d.field.ID, Value: []byte(`"Ward 7"`)}); err != nil {
			return fmt.Errorf("field value: %w", err)
		}
		if d.list, err = q.CreateList(ctx, contactsdb.CreateListParams{Name: "French speakers", Filter: []byte(`{"language":"fr"}`)}); err != nil {
			return fmt.Errorf("list: %w", err)
		}
		return q.Assign(ctx, contactsdb.AssignParams{ListID: d.list.ID, UserID: d.user.ID})
	})
	if err != nil {
		t.Fatalf("seeding a person: %v", err)
	}
}

// addInvitation has d's member invite an address, and returns the
// invitation and its token hash.
func addInvitation(t *testing.T, d tenantData, email, role string) (tenantsdb.Invitation, []byte) {
	t.Helper()
	hash := make([]byte, 32)
	_, _ = rand.Read(hash)
	var inv tenantsdb.Invitation
	err := inUserAndTenant(t, d.tenant.ID, d.user.ID, func(tx pgx.Tx) error {
		var err error
		inv, err = tenantsdb.New(tx).CreateInvitation(t.Context(), tenantsdb.CreateInvitationParams{
			TenantID: d.tenant.ID, Email: email, Role: role, TokenHash: hash, InvitedBy: d.user.ID, Delivery: "link", LifetimeDays: 7,
		})
		return err
	})
	if err != nil {
		t.Fatalf("adding an invitation: %v", err)
	}
	return inv, hash
}

func randomSuffix() string {
	return strings.ReplaceAll(uuid.NewString(), "-", "")[:12]
}

// provisionUser creates a fictional user the way a first login does.
func provisionUser(t *testing.T) authdb.User {
	t.Helper()
	suffix := randomSuffix()
	user, err := authdb.New(db.App).ProvisionUser(t.Context(), authdb.ProvisionUserParams{
		ExternalAuthID: "idp|" + suffix,
		Email:          new(suffix + "@example.test"),
		DisplayName:    "Test Person " + suffix,
		Locale:         "fr",
	})
	if err != nil {
		t.Fatalf("provisioning user: %v", err)
	}
	return user
}

// addMembership adds a user to a tenant, acting as an existing member.
func addMembership(t *testing.T, d tenantData, userID uuid.UUID, status string) tenantsdb.Membership {
	t.Helper()
	var m tenantsdb.Membership
	err := database.WithTenant(t.Context(), db.App, d.tenant.ID, d.user.ID, func(tx pgx.Tx) error {
		var err error
		m, err = tenantsdb.New(tx).CreateMembership(t.Context(), tenantsdb.CreateMembershipParams{
			TenantID: d.tenant.ID, UserID: userID, Role: "staff", Status: status,
		})
		return err
	})
	if err != nil {
		t.Fatalf("adding membership: %v", err)
	}
	return m
}

func auditEvent(tenantID, actorID uuid.UUID) auditdb.InsertAuditEventParams {
	return auditdb.InsertAuditEventParams{
		TenantID:    tenantID,
		ActorUserID: uuid.NullUUID{UUID: actorID, Valid: true},
		Action:      "membership.created",
		EntityType:  "membership",
		Metadata:    []byte(`{}`),
	}
}

// inTenant acts for a tenant as a user who has no rows of their own, so
// that what the transaction sees is decided by the tenant alone.
func inTenant(t *testing.T, tenantID uuid.UUID, fn func(tx pgx.Tx) error) error {
	t.Helper()
	return database.WithTenant(t.Context(), db.App, tenantID, uuid.New(), fn)
}

func inUser(t *testing.T, userID uuid.UUID, fn func(tx pgx.Tx) error) error {
	t.Helper()
	return database.WithUser(t.Context(), db.App, userID, fn)
}

func inUserAndTenant(t *testing.T, tenantID, userID uuid.UUID, fn func(tx pgx.Tx) error) error {
	t.Helper()
	return database.WithTenant(t.Context(), db.App, tenantID, userID, fn)
}

// allTables is every application table. TestEveryTableEnforcesRLS fails if
// a table is added without being listed here.
var allTables = []string{
	"activities", "agencies", "api_key_uses", "api_keys", "ask_conversations", "ask_messages", "ask_plan_items", "assist_settings", "assist_suggestions", "assist_usage", "audit_log", "automatic_messages", "automatic_sends", "billing_checkouts", "billing_customers",
	"billing_subscriptions", "breach_events", "breaches", "case_agents", "case_counters", "case_documents", "case_emails", "case_events", "case_mailboxes",
	"case_notes", "case_topics", "cases", "consent_events", "custom_fields", "district_sets", "electoral_districts", "email_suppressions",
	"erased_fingerprints", "error_events", "error_groups", "event_rsvps", "events", "exports", "geo_addresses", "geo_data_sets",
	"geo_postal_areas", "household_districts", "household_points", "households", "imports", "invitations", "list_assignments", "lists",
	"mail_settings", "mail_templates", "mailbox_emails", "mailboxes", "mailing_recipients", "mailings", "membership_cancellations", "membership_terms", "membership_types",
	"memberships", "organisations", "payment_accounts", "payment_checkouts", "payment_subscriptions", "payments", "people", "person_emails",
	"person_field_values", "person_memberships", "person_organisations", "person_phones", "person_relationships", "person_tags",
	"petition_signatures", "petitions", "place_scans", "platform_audit_log", "purge_runs", "security_events", "sending_domains", "shift_signups", "shifts",
	"sign_ups", "signup_forms", "signup_submissions", "social_accounts", "social_auto_replies", "social_comments", "social_media",
	"social_messages", "social_posts", "social_threads", "tags", "tasks", "tenant_ridings", "tenants", "terms_acceptances", "users",
	"volunteer_hours", "volunteer_profiles", "volunteer_skills", "webhook_deliveries", "webhook_endpoints", "worker_modes",
	"workspace_creations", "workspace_invitations",
}

// visibleRows counts the rows each table shows to q.
func visibleRows(t *testing.T, q interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}) map[string]int {
	t.Helper()
	counts := map[string]int{}
	for _, table := range allTables {
		var n int
		// The table names are the constants above, not input.
		if err := q.QueryRow(t.Context(), "SELECT count(*) FROM "+pgx.Identifier{table}.Sanitize()).Scan(&n); err != nil {
			t.Fatalf("counting %s: %v", table, err)
		}
		counts[table] = n
	}
	return counts
}

func requireNoVisibleRows(t *testing.T, q interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}) {
	t.Helper()
	for table, n := range visibleRows(t, q) {
		if n != 0 {
			t.Errorf("%s shows %d rows, want none", table, n)
		}
	}
}

func TestRolesHaveNoSuperuserOrBypassRLS(t *testing.T) {
	for _, role := range []string{"writ_app", "writ_owner"} {
		var super, bypassRLS, createRole, createDB bool
		err := db.Superuser.QueryRow(t.Context(),
			"SELECT rolsuper, rolbypassrls, rolcreaterole, rolcreatedb FROM pg_roles WHERE rolname = $1", role,
		).Scan(&super, &bypassRLS, &createRole, &createDB)
		if err != nil {
			t.Fatalf("reading role %s: %v", role, err)
		}
		if super || bypassRLS || createRole || createDB {
			t.Errorf("%s: superuser=%v bypassrls=%v createrole=%v createdb=%v, want all false",
				role, super, bypassRLS, createRole, createDB)
		}
	}

	var current string
	if err := db.App.QueryRow(t.Context(), "SELECT current_user").Scan(&current); err != nil {
		t.Fatal(err)
	}
	if current != "writ_app" {
		t.Errorf("the application pool connects as %q, want writ_app", current)
	}
}

// Guards the rule for every future table as well: every table must have
// row-level security enabled, forced, and a policy.
func TestEveryTableEnforcesRLS(t *testing.T) {
	rows, err := db.Superuser.Query(t.Context(), `
		SELECT c.relname, c.relrowsecurity, c.relforcerowsecurity,
		       (SELECT count(*) FROM pg_policy p WHERE p.polrelid = c.oid)
		FROM pg_class c
		JOIN pg_namespace n ON n.oid = c.relnamespace
		WHERE n.nspname = 'public' AND c.relkind IN ('r', 'p')
		  AND c.relname <> 'goose_db_version'
		ORDER BY c.relname`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()

	var seen []string
	for rows.Next() {
		var table string
		var enabled, forced bool
		var policies int
		if err := rows.Scan(&table, &enabled, &forced, &policies); err != nil {
			t.Fatal(err)
		}
		seen = append(seen, table)
		if !enabled || !forced || policies == 0 {
			t.Errorf("table %s: rls enabled=%v forced=%v policies=%d, want enabled, forced and at least one policy",
				table, enabled, forced, policies)
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(seen, allTables) {
		t.Errorf("tables = %v, want %v; add new tables to allTables", seen, allTables)
	}
}

func TestTenantCannotReadAnotherTenantsRows(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()

	err := inTenant(t, f.a.tenant.ID, func(tx pgx.Tx) error {
		memberships, err := tenantsdb.New(tx).ListMemberships(ctx)
		if err != nil {
			return err
		}
		if len(memberships) != 1 || memberships[0].ID != f.a.membership.ID {
			t.Errorf("tenant A lists %d memberships, want only its own", len(memberships))
		}

		events, err := auditdb.New(tx).ListAuditEvents(ctx, 100)
		if err != nil {
			return err
		}
		if len(events) != 1 || events[0].ID != f.a.event.ID {
			t.Errorf("tenant A lists %d audit events, want only its own", len(events))
		}

		// A direct lookup by tenant B's primary key finds nothing.
		if _, err := tenantsdb.New(tx).GetMembership(ctx, f.b.membership.ID); !errors.Is(err, pgx.ErrNoRows) {
			t.Errorf("tenant A reading tenant B's membership: err = %v, want pgx.ErrNoRows", err)
		}
		var n int
		if err := tx.QueryRow(ctx, "SELECT count(*) FROM audit_log WHERE id = $1", f.b.event.ID).Scan(&n); err != nil {
			return err
		}
		if n != 0 {
			t.Errorf("tenant A can see tenant B's audit event")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestTenantCannotWriteAnotherTenantsRows(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()

	t.Run("insert a membership into tenant B", func(t *testing.T) {
		err := inTenant(t, f.a.tenant.ID, func(tx pgx.Tx) error {
			_, err := tenantsdb.New(tx).CreateMembership(ctx, tenantsdb.CreateMembershipParams{
				TenantID: f.b.tenant.ID, UserID: f.a.user.ID, Role: "owner", Status: "active",
			})
			return err
		})
		requireSQLState(t, err, insufficientPrivilege)
	})

	t.Run("insert an audit event into tenant B", func(t *testing.T) {
		err := inTenant(t, f.a.tenant.ID, func(tx pgx.Tx) error {
			_, err := auditdb.New(tx).InsertAuditEvent(ctx, auditEvent(f.b.tenant.ID, f.a.user.ID))
			return err
		})
		requireSQLState(t, err, insufficientPrivilege)
	})

	t.Run("update or soft-delete tenant B's membership", func(t *testing.T) {
		err := inTenant(t, f.a.tenant.ID, func(tx pgx.Tx) error {
			q := tenantsdb.New(tx)
			n, err := q.UpdateMembershipRole(ctx, tenantsdb.UpdateMembershipRoleParams{ID: f.b.membership.ID, Role: "owner"})
			if err != nil {
				return err
			}
			if n != 0 {
				t.Errorf("tenant A changed the role on %d of tenant B's memberships", n)
			}
			n, err = q.SoftDeleteMembership(ctx, f.b.membership.ID)
			if err != nil {
				return err
			}
			if n != 0 {
				t.Errorf("tenant A soft-deleted %d of tenant B's memberships", n)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	})

	t.Run("move own membership into tenant B", func(t *testing.T) {
		err := inTenant(t, f.a.tenant.ID, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, "UPDATE memberships SET tenant_id = $1 WHERE id = $2", f.b.tenant.ID, f.a.membership.ID)
			return err
		})
		requireSQLState(t, err, insufficientPrivilege)
	})

	// Tenant B's data is exactly as it was seeded.
	err := inTenant(t, f.b.tenant.ID, func(tx pgx.Tx) error {
		memberships, err := tenantsdb.New(tx).ListMemberships(ctx)
		if err != nil {
			return err
		}
		if len(memberships) != 1 || memberships[0].Role != "staff" || memberships[0].DeletedAt != nil {
			t.Errorf("tenant B's memberships changed: %+v", memberships)
		}
		events, err := auditdb.New(tx).ListAuditEvents(ctx, 100)
		if err != nil {
			return err
		}
		if len(events) != 1 {
			t.Errorf("tenant B has %d audit events, want 1", len(events))
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestNoContextReturnsNothing(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()

	t.Run("with neither setting every table is empty", func(t *testing.T) {
		requireNoVisibleRows(t, db.App)
	})

	t.Run("an empty setting is no access, not an error", func(t *testing.T) {
		err := pgx.BeginFunc(ctx, db.App, func(tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, "SELECT set_config('app.tenant_id', '', true), set_config('app.user_id', '', true)"); err != nil {
				return err
			}
			requireNoVisibleRows(t, tx)
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	})

	t.Run("writes with neither setting are rejected", func(t *testing.T) {
		_, err := tenantsdb.New(db.App).CreateMembership(ctx, tenantsdb.CreateMembershipParams{
			TenantID: f.a.tenant.ID, UserID: f.b.user.ID, Role: "staff", Status: "active",
		})
		requireSQLState(t, err, insufficientPrivilege)

		_, err = auditdb.New(db.App).InsertAuditEvent(ctx, auditEvent(f.a.tenant.ID, f.a.user.ID))
		requireSQLState(t, err, insufficientPrivilege)

		_, err = tenantsdb.New(db.App).CreateTenant(ctx, tenantsdb.CreateTenantParams{
			ID: uuid.New(), Name: "Example Campaign", Slug: "example-" + randomSuffix(), Kind: "campaign", DefaultLocale: "en", TimeZone: "America/Toronto", BillingStatus: "comped",
		})
		requireSQLState(t, err, insufficientPrivilege)

		tag, err := db.App.Exec(ctx, "UPDATE tenants SET name = 'Changed' WHERE id = $1", f.a.tenant.ID)
		if err != nil {
			t.Fatal(err)
		}
		if tag.RowsAffected() != 0 {
			t.Errorf("renamed %d tenants with no context", tag.RowsAffected())
		}
		tag, err = db.App.Exec(ctx, "UPDATE users SET display_name = 'Changed' WHERE id = $1", f.a.user.ID)
		if err != nil {
			t.Fatal(err)
		}
		if tag.RowsAffected() != 0 {
			t.Errorf("changed %d users with no context", tag.RowsAffected())
		}
	})

	// The pooled-connection case: the same physical connection that just
	// served tenant A must not keep serving tenant A afterwards.
	t.Run("the context does not leak to the next user of a connection", func(t *testing.T) {
		conn, err := db.App.Acquire(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Release()

		// One row of everything per tenant, but two threads: the
		// conversation and the comment thread (seedSocial); and two
		// emails, one filed and one not (seedCaseEmail).
		// Organisations, relationships, automatic messages, payments,
		// mail templates, activities, tasks, memberships, shifts, petitions, events, API keys, webhooks, own mailboxes and their emails, sending domains,
		// breaches, subscriptions to Writ, terms agreed to, the admin log and errors are not in the shared fixture: their own
		// isolation tests seed and check them.
		want := map[string]int{"social_threads": 2, "case_emails": 2, "organisations": 0, "person_organisations": 0, "person_relationships": 0,
			"automatic_messages": 0, "automatic_sends": 0, "mail_templates": 0, "activities": 0, "tasks": 0, "api_keys": 0, "api_key_uses": 0, "webhook_endpoints": 0, "webhook_deliveries": 0, "mailboxes": 0, "mailbox_emails": 0, "sending_domains": 0,
			"payment_accounts": 0, "payment_subscriptions": 0, "payments": 0, "payment_checkouts": 0,
			"billing_customers": 0, "billing_subscriptions": 0, "billing_checkouts": 0,
			"membership_types": 0, "person_memberships": 0, "membership_terms": 0, "membership_cancellations": 0,
			"volunteer_skills": 0, "volunteer_profiles": 0, "shifts": 0, "shift_signups": 0, "volunteer_hours": 0,
			"petitions": 0, "petition_signatures": 0, "breaches": 0, "breach_events": 0, "ask_conversations": 0, "ask_messages": 0, "ask_plan_items": 0, "assist_settings": 0, "assist_suggestions": 0, "assist_usage": 0, "agencies": 0, "case_agents": 0, "events": 0, "event_rsvps": 0,
			"household_points": 0, "household_districts": 0, "tenant_ridings": 0, "place_scans": 0, "geo_data_sets": 0, "geo_addresses": 0,
			"geo_postal_areas": 0, "district_sets": 0, "electoral_districts": 0,
			"workspace_creations": 0, "workspace_invitations": 0, "sign_ups": 0, "terms_acceptances": 0, "platform_audit_log": 0,
			"purge_runs": 0, "worker_modes": 0, "error_groups": 0, "error_events": 0}
		err = database.WithTenant(ctx, conn, f.a.tenant.ID, f.a.user.ID, func(tx pgx.Tx) error {
			for table, n := range visibleRows(t, tx) {
				w, ok := want[table]
				if !ok {
					w = 1
				}
				if n != w {
					t.Errorf("inside the helper %s shows %d rows, want %d", table, n, w)
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		requireNoVisibleRows(t, conn)
	})

	t.Run("the owner role is subject to the policies too", func(t *testing.T) {
		requireNoVisibleRows(t, db.Owner)
	})
}

func TestUserSeesOnlyTheirOwnTenants(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()

	listTenants := func(t *testing.T, userID uuid.UUID) []uuid.UUID {
		t.Helper()
		var ids []uuid.UUID
		err := inUser(t, userID, func(tx pgx.Tx) error {
			rows, err := tenantsdb.New(tx).ListTenantsForCurrentUser(ctx, tenantsdb.ListTenantsForCurrentUserParams{PageSize: 100})
			for _, row := range rows {
				ids = append(ids, row.Tenant.ID)
			}
			if err != nil {
				return err
			}
			// The policy, not only the query, limits what is visible.
			if n := visibleRows(t, tx)["tenants"]; n != len(ids) {
				t.Errorf("tenants shows %d rows, the user's list has %d", n, len(ids))
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		return ids
	}

	t.Run("a user lists only the tenants they belong to", func(t *testing.T) {
		if got := listTenants(t, f.a.user.ID); !slices.Equal(got, []uuid.UUID{f.a.tenant.ID}) {
			t.Errorf("user A's tenants = %v, want only tenant A", got)
		}

		err := inUser(t, f.a.user.ID, func(tx pgx.Tx) error {
			if _, err := tenantsdb.New(tx).GetTenant(ctx, f.b.tenant.ID); !errors.Is(err, pgx.ErrNoRows) {
				t.Errorf("user A reading tenant B: err = %v, want pgx.ErrNoRows", err)
			}
			memberships, err := tenantsdb.New(tx).ListMemberships(ctx)
			if err != nil {
				return err
			}
			if len(memberships) != 1 || memberships[0].ID != f.a.membership.ID {
				t.Errorf("user A sees %d memberships, want only their own", len(memberships))
			}
			// Without a tenant there is no audit log to read.
			if n := visibleRows(t, tx)["audit_log"]; n != 0 {
				t.Errorf("user A sees %d audit events with no tenant set", n)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	})

	t.Run("a second active membership adds the second tenant", func(t *testing.T) {
		user := provisionUser(t)
		addMembership(t, f.a, user.ID, "active")
		addMembership(t, f.b, user.ID, "active")
		got := listTenants(t, user.ID)
		if len(got) != 2 || !slices.Contains(got, f.a.tenant.ID) || !slices.Contains(got, f.b.tenant.ID) {
			t.Errorf("tenants = %v, want tenant A and tenant B", got)
		}
	})

	t.Run("an invitation or a removed membership does not reveal the tenant", func(t *testing.T) {
		invited := provisionUser(t)
		addMembership(t, f.a, invited.ID, "invited")
		if got := listTenants(t, invited.ID); len(got) != 0 {
			t.Errorf("an invited user sees tenants %v, want none", got)
		}

		removed := provisionUser(t)
		m := addMembership(t, f.a, removed.ID, "active")
		err := inUserAndTenant(t, f.a.tenant.ID, f.a.user.ID, func(tx pgx.Tx) error {
			_, err := tenantsdb.New(tx).SoftDeleteMembership(ctx, m.ID)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		if got := listTenants(t, removed.ID); len(got) != 0 {
			t.Errorf("a removed user sees tenants %v, want none", got)
		}
	})

	t.Run("a user cannot change their own memberships", func(t *testing.T) {
		err := inUser(t, f.a.user.ID, func(tx pgx.Tx) error {
			n, err := tenantsdb.New(tx).UpdateMembershipRole(ctx, tenantsdb.UpdateMembershipRoleParams{ID: f.a.membership.ID, Role: "owner"})
			if err == nil && n != 0 {
				t.Errorf("a user changed their own role without a tenant context")
			}
			return err
		})
		if err != nil {
			requireSQLState(t, err, insufficientPrivilege)
		}

		err = inUser(t, f.a.user.ID, func(tx pgx.Tx) error {
			_, err := tenantsdb.New(tx).CreateMembership(ctx, tenantsdb.CreateMembershipParams{
				TenantID: f.b.tenant.ID, UserID: f.a.user.ID, Role: "owner", Status: "active",
			})
			return err
		})
		requireSQLState(t, err, insufficientPrivilege)
	})
}

func TestUserWithNoMembershipCannotSeeATenant(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	stranger := provisionUser(t)

	err := inUser(t, stranger.ID, func(tx pgx.Tx) error {
		var n int
		err := tx.QueryRow(ctx, "SELECT count(*) FROM tenants WHERE id = $1 OR slug = $2 OR name = $3",
			f.a.tenant.ID, f.a.tenant.Slug, f.a.tenant.Name).Scan(&n)
		if err != nil {
			return err
		}
		if n != 0 {
			t.Errorf("a user with no membership can see the tenant")
		}
		if n := visibleRows(t, tx)["tenants"]; n != 0 {
			t.Errorf("a user with no membership sees %d tenants", n)
		}

		rows, err := tenantsdb.New(tx).UpdateTenantName(ctx, tenantsdb.UpdateTenantNameParams{ID: f.a.tenant.ID, Name: "Changed"})
		if err != nil {
			return err
		}
		if rows != 0 {
			t.Errorf("a user with no membership renamed the tenant")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Run("a member sees their tenant but renames it only as the current tenant", func(t *testing.T) {
		rename := func(tx pgx.Tx, id uuid.UUID) int64 {
			n, err := tenantsdb.New(tx).UpdateTenantName(ctx, tenantsdb.UpdateTenantNameParams{ID: id, Name: "Renamed Campaign"})
			if err != nil {
				t.Fatal(err)
			}
			return n
		}
		if err := inUser(t, f.a.user.ID, func(tx pgx.Tx) error {
			if n := rename(tx, f.a.tenant.ID); n != 0 {
				t.Errorf("a member renamed the tenant without it being the current tenant")
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		if err := inUserAndTenant(t, f.a.tenant.ID, f.a.user.ID, func(tx pgx.Tx) error {
			if n := rename(tx, f.b.tenant.ID); n != 0 {
				t.Errorf("tenant A renamed tenant B")
			}
			if n := rename(tx, f.a.tenant.ID); n != 1 {
				t.Errorf("tenant A renamed %d rows of itself, want 1", n)
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	})
}

func TestUserCannotReadAnotherUserUnlessTheyShareTheCurrentTenant(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()

	canRead := func(t *testing.T, tx pgx.Tx, id uuid.UUID) bool {
		t.Helper()
		_, err := authdb.New(tx).GetUser(ctx, id)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			t.Fatal(err)
		}
		return err == nil
	}

	t.Run("users in different tenants cannot read each other", func(t *testing.T) {
		if err := inUser(t, f.a.user.ID, func(tx pgx.Tx) error {
			if !canRead(t, tx, f.a.user.ID) {
				t.Error("user A cannot read their own row")
			}
			if canRead(t, tx, f.b.user.ID) {
				t.Error("user A can read user B with no tenant set")
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		if err := inUserAndTenant(t, f.a.tenant.ID, f.a.user.ID, func(tx pgx.Tx) error {
			if canRead(t, tx, f.b.user.ID) {
				t.Error("user A can read user B, who is not in tenant A")
			}
			if n := visibleRows(t, tx)["users"]; n != 1 {
				t.Errorf("tenant A shows %d users, want 1", n)
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("sharing the current tenant makes the other user readable there only", func(t *testing.T) {
		shared := provisionUser(t)
		addMembership(t, f.a, shared.ID, "active")
		addMembership(t, f.b, shared.ID, "active")

		if err := inUserAndTenant(t, f.a.tenant.ID, f.a.user.ID, func(tx pgx.Tx) error {
			if !canRead(t, tx, shared.ID) {
				t.Error("user A cannot read a fellow member of tenant A")
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		// Without the tenant, sharing one is not enough.
		if err := inUser(t, f.a.user.ID, func(tx pgx.Tx) error {
			if canRead(t, tx, shared.ID) {
				t.Error("user A can read a fellow member with no tenant set")
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		// The shared user's other tenant does not bring user B into view
		// while tenant A is current.
		if err := inUserAndTenant(t, f.a.tenant.ID, shared.ID, func(tx pgx.Tx) error {
			if canRead(t, tx, f.b.user.ID) {
				t.Error("a member of A and B can read B's users while acting in tenant A")
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("a user can update only their own profile", func(t *testing.T) {
		shared := provisionUser(t)
		addMembership(t, f.a, shared.ID, "active")

		err := inUserAndTenant(t, f.a.tenant.ID, f.a.user.ID, func(tx pgx.Tx) error {
			tag, err := tx.Exec(ctx, "UPDATE users SET display_name = 'Changed' WHERE id = $1", shared.ID)
			if err != nil {
				return err
			}
			if tag.RowsAffected() != 0 {
				t.Error("user A changed a fellow member's profile")
			}
			n, err := authdb.New(tx).UpdateCurrentUserProfile(ctx, authdb.UpdateCurrentUserProfileParams{DisplayName: "Renamed Person", Locale: "en"})
			if err != nil {
				return err
			}
			if n != 1 {
				t.Errorf("user A updated %d rows of their own profile, want 1", n)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}

		err = inUser(t, f.a.user.ID, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, "UPDATE users SET external_auth_id = 'idp|someone-else' WHERE id = $1", f.a.user.ID)
			return err
		})
		requireSQLState(t, err, insufficientPrivilege)

		err = inUser(t, f.a.user.ID, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, "INSERT INTO users (external_auth_id, email) VALUES ('idp|direct', 'direct@example.test')")
			return err
		})
		requireSQLState(t, err, insufficientPrivilege)
	})
}

func TestCreateTenantWithFirstOwnerInOneTransaction(t *testing.T) {
	ctx := t.Context()
	user := provisionUser(t)
	tenantID := uuid.Must(uuid.NewV7())
	params := tenantsdb.CreateTenantParams{
		ID: tenantID, Name: "Example Riding Association", Slug: "example-" + randomSuffix(), Kind: "campaign", DefaultLocale: "fr", TimeZone: "America/Halifax", BillingStatus: "comped",
	}

	err := inUserAndTenant(t, tenantID, user.ID, func(tx pgx.Tx) error {
		tenant, err := tenantsdb.New(tx).CreateTenant(ctx, params)
		if err != nil {
			return fmt.Errorf("creating the tenant: %w", err)
		}
		membership, err := tenantsdb.New(tx).CreateMembership(ctx, tenantsdb.CreateMembershipParams{
			TenantID: tenant.ID, UserID: user.ID, Role: "owner", Status: "active",
		})
		if err != nil {
			return fmt.Errorf("creating the owner membership: %w", err)
		}
		event := auditEvent(tenant.ID, user.ID)
		event.Action, event.EntityType = "tenant.created", "tenant"
		event.EntityID = uuid.NullUUID{UUID: tenant.ID, Valid: true}
		if _, err := auditdb.New(tx).InsertAuditEvent(ctx, event); err != nil {
			return fmt.Errorf("recording the audit event: %w", err)
		}
		if membership.Role != "owner" {
			t.Errorf("role = %q, want owner", membership.Role)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	err = inUser(t, user.ID, func(tx pgx.Tx) error {
		tenants, err := tenantsdb.New(tx).ListTenantsForCurrentUser(ctx, tenantsdb.ListTenantsForCurrentUserParams{PageSize: 100})
		if err != nil {
			return err
		}
		if len(tenants) != 1 || tenants[0].Tenant.ID != tenantID || tenants[0].Role != "owner" {
			t.Errorf("the new owner lists %d tenants, want the one just created", len(tenants))
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	// Without the new id as the current tenant the row cannot be read
	// back, so the statement fails rather than half-working.
	t.Run("creating a tenant in a user-only context is rejected", func(t *testing.T) {
		err := inUser(t, user.ID, func(tx pgx.Tx) error {
			p := params
			p.ID, p.Slug = uuid.Must(uuid.NewV7()), "example-"+randomSuffix()
			_, err := tenantsdb.New(tx).CreateTenant(ctx, p)
			return err
		})
		requireSQLState(t, err, insufficientPrivilege)
	})
}

// The kind tells office data from campaign data (migration 00011; charity
// and business since migration 00046). Every
// tenant must name it, and nobody can change it afterwards, not even a
// superuser.
func TestTenantKindIsRequiredAndNeverChanges(t *testing.T) {
	const (
		notNullViolation = "23502"
		checkViolation   = "23514"
	)
	ctx := t.Context()
	d := seedTenant(t)

	t.Run("the application role cannot change it", func(t *testing.T) {
		err := inUserAndTenant(t, d.tenant.ID, d.user.ID, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, "UPDATE tenants SET kind = 'office' WHERE id = $1", d.tenant.ID)
			return err
		})
		requireSQLState(t, err, insufficientPrivilege)
	})

	t.Run("the owner role cannot change it", func(t *testing.T) {
		err := database.WithTenant(ctx, db.Owner, d.tenant.ID, d.user.ID, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, "UPDATE tenants SET kind = 'office' WHERE id = $1", d.tenant.ID)
			return err
		})
		requireSQLState(t, err, insufficientPrivilege)
	})

	t.Run("a superuser cannot change it", func(t *testing.T) {
		_, err := db.Superuser.Exec(ctx, "UPDATE tenants SET kind = 'advocacy' WHERE id = $1", d.tenant.ID)
		requireSQLState(t, err, insufficientPrivilege)
	})

	t.Run("other changes still work and leave it as it was", func(t *testing.T) {
		var kind string
		err := inUserAndTenant(t, d.tenant.ID, d.user.ID, func(tx pgx.Tx) error {
			return tx.QueryRow(ctx,
				"UPDATE tenants SET name = 'Renamed Campaign', kind = kind WHERE id = $1 RETURNING kind",
				d.tenant.ID).Scan(&kind)
		})
		if err != nil {
			t.Fatal(err)
		}
		if kind != "campaign" {
			t.Errorf("kind = %q after renaming, want campaign", kind)
		}
	})

	t.Run("a charity or a business cannot become anything else", func(t *testing.T) {
		for _, kind := range []string{"charity", "business"} {
			var id uuid.UUID
			err := db.Superuser.QueryRow(ctx,
				"INSERT INTO tenants (name, slug, kind) VALUES ('Example Organisation', $1, $2) RETURNING id",
				"example-"+randomSuffix(), kind).Scan(&id)
			if err != nil {
				t.Fatalf("creating a %s: %v", kind, err)
			}
			_, err = db.Superuser.Exec(ctx, "UPDATE tenants SET kind = 'campaign' WHERE id = $1", id)
			requireSQLState(t, err, insufficientPrivilege)
		}
	})

	t.Run("it is required and must be one of the five", func(t *testing.T) {
		_, err := db.Superuser.Exec(ctx,
			"INSERT INTO tenants (name, slug) VALUES ('Example Campaign', $1)", "example-"+randomSuffix())
		requireSQLState(t, err, notNullViolation)

		for _, kind := range []string{"", "party", "Office", "nonprofit"} {
			_, err := db.Superuser.Exec(ctx,
				"INSERT INTO tenants (name, slug, kind) VALUES ('Example Campaign', $1, $2)", "example-"+randomSuffix(), kind)
			requireSQLState(t, err, checkViolation)
		}
	})
}

// auth.People is how other modules show users. Inside a tenant it shows
// that tenant's members and nobody else; with no context, nobody.
func TestPeopleShowsOnlyTheCurrentTenantsMembers(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	ids := []uuid.UUID{f.a.user.ID, f.b.user.ID, uuid.New()}

	err := inUserAndTenant(t, f.a.tenant.ID, f.a.user.ID, func(tx pgx.Tx) error {
		people, err := auth.People(ctx, tx, ids)
		if err != nil {
			return err
		}
		if _, ok := people[f.a.user.ID]; !ok || len(people) != 1 {
			t.Errorf("tenant A sees %d people, want only its own member", len(people))
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	tx, err := db.App.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	people, err := auth.People(ctx, tx, ids)
	if err != nil {
		t.Fatal(err)
	}
	if len(people) != 0 {
		t.Errorf("with no context, %d people are visible, want none", len(people))
	}
}

// invitations is tenant-scoped: one tenant can neither read nor write
// another's invitations.
func TestTenantCannotReadOrWriteAnotherTenantsInvitations(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()

	err := inUserAndTenant(t, f.a.tenant.ID, f.a.user.ID, func(tx pgx.Tx) error {
		q := tenantsdb.New(tx)
		list, err := q.ListPendingInvitations(ctx, tenantsdb.ListPendingInvitationsParams{PageSize: 100})
		if err != nil {
			return err
		}
		if len(list) != 1 || list[0].ID != f.a.invitation.ID {
			t.Errorf("tenant A lists %d invitations, want only its own", len(list))
		}
		// Row-level security alone, with no filter in the query.
		var n int
		if err := tx.QueryRow(ctx, "SELECT count(*) FROM invitations WHERE id = $1", f.b.invitation.ID).Scan(&n); err != nil {
			return err
		}
		if n != 0 {
			t.Error("tenant A can see tenant B's invitation")
		}
		if _, err := q.GetPendingInvitationForUpdate(ctx, f.b.invitation.ID); !errors.Is(err, pgx.ErrNoRows) {
			t.Errorf("tenant A reading tenant B's invitation: err = %v, want pgx.ErrNoRows", err)
		}
		revoked, err := q.RevokeInvitation(ctx, f.b.invitation.ID)
		if err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, "UPDATE invitations SET role = 'owner' WHERE id = $1", f.b.invitation.ID)
		if err != nil {
			return err
		}
		if revoked != 0 || tag.RowsAffected() != 0 {
			t.Errorf("tenant A changed %d and %d of tenant B's invitations", revoked, tag.RowsAffected())
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Run("insert an invitation into tenant B", func(t *testing.T) {
		err := inUserAndTenant(t, f.a.tenant.ID, f.a.user.ID, func(tx pgx.Tx) error {
			_, err := tenantsdb.New(tx).CreateInvitation(ctx, tenantsdb.CreateInvitationParams{
				TenantID: f.b.tenant.ID, Email: "taken-over@example.test", Role: "owner",
				TokenHash: make([]byte, 32), InvitedBy: f.a.user.ID, Delivery: "link", LifetimeDays: 7,
			})
			return err
		})
		requireSQLState(t, err, insufficientPrivilege)
	})

	t.Run("move tenant A's invitation into tenant B", func(t *testing.T) {
		err := inUserAndTenant(t, f.a.tenant.ID, f.a.user.ID, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, "UPDATE invitations SET tenant_id = $1 WHERE id = $2", f.b.tenant.ID, f.a.invitation.ID)
			return err
		})
		requireSQLState(t, err, insufficientPrivilege)
	})

	t.Run("no hard deletes", func(t *testing.T) {
		err := inUserAndTenant(t, f.a.tenant.ID, f.a.user.ID, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, "DELETE FROM invitations WHERE id = $1", f.a.invitation.ID)
			return err
		})
		requireSQLState(t, err, insufficientPrivilege)
	})

	t.Run("one open invitation per address, whatever its case", func(t *testing.T) {
		hash := make([]byte, 32)
		_, _ = rand.Read(hash)
		err := inUserAndTenant(t, f.a.tenant.ID, f.a.user.ID, func(tx pgx.Tx) error {
			_, err := tenantsdb.New(tx).CreateInvitation(ctx, tenantsdb.CreateInvitationParams{
				TenantID: f.a.tenant.ID, Email: strings.ToUpper(f.a.invitation.Email), Role: "staff",
				TokenHash: hash, InvitedBy: f.a.user.ID, Delivery: "link", LifetimeDays: 7,
			})
			return err
		})
		requireSQLState(t, err, "23505")
	})
}

// Before they are a member, the invited person sees their own pending
// invitations, and the names of the tenants that sent them, and nothing
// else.
func TestInviteeSeesOnlyTheirOwnPendingInvitations(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	invitee := provisionUser(t)

	seen := func(t *testing.T, userID uuid.UUID) map[string]int {
		t.Helper()
		var counts map[string]int
		if err := inUser(t, userID, func(tx pgx.Tx) error {
			counts = visibleRows(t, tx)
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		return counts
	}

	// The address in other case, as someone might type it.
	inv, hash := addInvitation(t, f.a, strings.ToUpper(*invitee.Email), "admin")

	err := inUser(t, invitee.ID, func(tx pgx.Tx) error {
		counts := visibleRows(t, tx)
		if counts["invitations"] != 1 || counts["tenants"] != 1 || counts["memberships"] != 0 || counts["audit_log"] != 0 {
			t.Errorf("the invitee sees %v, want one invitation and its tenant", counts)
		}
		row, err := tenantsdb.New(tx).FindInvitationForInvitee(ctx, tenantsdb.FindInvitationForInviteeParams{
			TokenHash: hash, Email: *invitee.Email,
		})
		if err != nil {
			return err
		}
		if row.Invitation.ID != inv.ID || row.TenantName != f.a.tenant.Name || row.TenantKind != "campaign" {
			t.Errorf("found %+v, want the invitation from tenant A", row)
		}
		// Read only.
		tag, err := tx.Exec(ctx, "UPDATE invitations SET role = 'owner' WHERE id = $1", inv.ID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 0 {
			t.Error("the invitee changed their own invitation")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Run("someone else sees none of it", func(t *testing.T) {
		if counts := seen(t, provisionUser(t).ID); counts["invitations"] != 0 || counts["tenants"] != 0 {
			t.Errorf("another user sees %v", counts)
		}
	})

	t.Run("a user with no address sees no invitation", func(t *testing.T) {
		nobody, err := authdb.New(db.App).ProvisionUser(ctx, authdb.ProvisionUserParams{
			ExternalAuthID: "idp|" + randomSuffix(), DisplayName: "", Locale: "en",
		})
		if err != nil {
			t.Fatal(err)
		}
		if counts := seen(t, nobody.ID); counts["invitations"] != 0 || counts["tenants"] != 0 {
			t.Errorf("a user with no address sees %v", counts)
		}
	})

	for name, change := range map[string]string{
		"revoked":  "UPDATE invitations SET revoked_at = now() WHERE id = $1",
		"expired":  "UPDATE invitations SET expires_at = now() - interval '1 minute' WHERE id = $1",
		"accepted": "UPDATE invitations SET accepted_at = now(), accepted_by = $2 WHERE id = $1",
	} {
		t.Run("an invitation "+name+" is gone", func(t *testing.T) {
			d := seedTenant(t)
			someone := provisionUser(t)
			inv, _ := addInvitation(t, d, *someone.Email, "staff")
			err := inUserAndTenant(t, d.tenant.ID, d.user.ID, func(tx pgx.Tx) error {
				args := []any{inv.ID}
				if name == "accepted" {
					args = append(args, someone.ID)
				}
				_, err := tx.Exec(ctx, change, args...)
				return err
			})
			if err != nil {
				t.Fatal(err)
			}
			if counts := seen(t, someone.ID); counts["invitations"] != 0 || counts["tenants"] != 0 {
				t.Errorf("after the invitation was %s the invitee sees %v", name, counts)
			}
		})
	}
}

func TestProvisionUser(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	q := authdb.New(db.App)

	t.Run("finds the existing user and leaves it unchanged", func(t *testing.T) {
		again, err := q.ProvisionUser(ctx, authdb.ProvisionUserParams{
			ExternalAuthID: f.a.user.ExternalAuthID,
			Email:          new("changed@example.test"),
			DisplayName:    "Changed",
			Locale:         "en",
		})
		if err != nil {
			t.Fatal(err)
		}
		if again.ID != f.a.user.ID || *again.Email != *f.a.user.Email ||
			again.DisplayName != f.a.user.DisplayName || again.Locale != f.a.user.Locale ||
			!again.UpdatedAt.Equal(f.a.user.UpdatedAt) {
			t.Errorf("second call returned a changed row for user %s", again.ID)
		}
	})

	t.Run("cannot be used to read arbitrary users", func(t *testing.T) {
		for name, id := range map[string]string{
			"empty":        "",
			"wildcard":     "%",
			"prefix":       "idp|%",
			"sql":          "' OR ''='",
			"other casing": strings.ToUpper(f.a.user.ExternalAuthID),
		} {
			got, err := q.ProvisionUser(ctx, authdb.ProvisionUserParams{
				ExternalAuthID: id, Email: new(randomSuffix() + "@example.test"), Locale: "en",
			})
			if id == "" {
				if !errors.Is(err, pgx.ErrNoRows) {
					t.Errorf("%s: err = %v, want pgx.ErrNoRows", name, err)
				}
				continue
			}
			if err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			// The identifier is matched exactly, so each of these is that
			// identifier's own user, never someone else's row.
			if got.ExternalAuthID != id || got.ID == f.a.user.ID || got.ID == f.b.user.ID {
				t.Errorf("%s: returned another user's row", name)
			}
		}
	})

	t.Run("calling it opens no access to the users table", func(t *testing.T) {
		err := pgx.BeginFunc(ctx, db.App, func(tx pgx.Tx) error {
			if _, err := authdb.New(tx).ProvisionUser(ctx, authdb.ProvisionUserParams{
				ExternalAuthID: f.a.user.ExternalAuthID, Locale: "en",
			}); err != nil {
				return err
			}
			if n := visibleRows(t, tx)["users"]; n != 0 {
				t.Errorf("after provisioning, the transaction sees %d users directly, want none", n)
			}
			// The setting the function uses means nothing to writ_app.
			if _, err := tx.Exec(ctx, "SELECT set_config('app.provisioning_external_auth_id', $1, true)", f.b.user.ExternalAuthID); err != nil {
				return err
			}
			if n := visibleRows(t, tx)["users"]; n != 0 {
				t.Errorf("writ_app sees %d users by setting the provisioning setting itself", n)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	})

	t.Run("is locked down", func(t *testing.T) {
		var owner string
		var securityDefiner, appCanExecute, publicCanExecute bool
		var config []string
		err := db.Superuser.QueryRow(ctx, `
			SELECT pg_get_userbyid(p.proowner), p.prosecdef, p.proconfig,
			       has_function_privilege('writ_app', p.oid, 'EXECUTE'),
			       EXISTS (SELECT 1 FROM aclexplode(p.proacl) a WHERE a.grantee = 0)
			FROM pg_proc p
			WHERE p.oid = 'public.provision_user(text, text, text, text)'::regprocedure`,
		).Scan(&owner, &securityDefiner, &config, &appCanExecute, &publicCanExecute)
		if err != nil {
			t.Fatal(err)
		}
		if owner != "writ_owner" || !securityDefiner || !appCanExecute || publicCanExecute {
			t.Errorf("owner=%s security definer=%v writ_app execute=%v public execute=%v",
				owner, securityDefiner, appCanExecute, publicCanExecute)
		}
		if !slices.Contains(config, "search_path=pg_catalog, pg_temp") {
			t.Errorf("function settings = %v, want a fixed search_path", config)
		}

		// The only other SECURITY DEFINER functions in the schema are
		// set_account_disabled, find_unsubscribe, find_signup_form,
		// find_signup, find_social_account, social_page_in_use,
		// social_account_held_elsewhere and find_case_mailbox, locked down
		// the same way
		// (TestCaseMailboxLookupIsLockedDown, TestSetAccountDisabledIsLockedDown,
		// TestFindUnsubscribeIsLockedDown, TestSignupLookupsAreLockedDown,
		// TestSocialAccountLookupIsLockedDown,
		// TestSocialPageInUseIsLockedDown and
		// TestSocialAccountHeldElsewhereIsLockedDown), and the automatic
		// messages' automatic_messages_on and find_automatic_unsubscribe
		// (TestTenantCannotReadOrWriteAnotherTenantsAutomaticMessages), and
		// find_api_key (TestAPIKeyLookupIsLockedDown); shifts'
		// find_volunteer_shift and find_shift_signup
		// (TestShiftLookupsAreLockedDown); petitions' find_petition and
		// find_petition_signature (TestPetitionLookupsAreLockedDown);
		// events' find_event, find_event_rsvp and events_starting_between
		// (TestEventLookupsAreLockedDown);
		// has_workspace_invitation, use_workspace_invitation and
		// workspace_invitation_is_to
		// (TestWorkspaceInvitationsAreForPlatformAdministrators);
		// find_invitation (TestInvitationLookupIsLockedDown); and the trial's
		// set_tenant_billing and tenants_on_trial
		// (TestTenantBillingIsLockedDown); and billing's
		// find_billing_customer
		// (TestTenantCannotReadOrWriteAnotherTenantsSubscription) and
		// set_tenant_subscription (TestSubscriptionStatusIsLockedDown); and
		// the admin panel's is_platform_admin, platform_workspace_counts,
		// platform_tenant_names, platform_account_counts and
		// platform_user_names (TestPlatformAuditLogIsForAdminsAndAppendOnly),
		// and set_tenant_suspended, platform_workspaces, platform_workspace,
		// platform_people_count and platform_mailings_sent
		// (TestWorkspaceSuspensionIsLockedDown), and the account functions
		// of migration 00090 (TestAccountAdminIsLockedDown).
		var names []string
		err = db.Superuser.QueryRow(ctx, `
			SELECT array_agg(p.proname::text ORDER BY p.proname)
			FROM pg_proc p JOIN pg_namespace n ON n.oid = p.pronamespace
			WHERE n.nspname = 'public' AND p.prosecdef`).Scan(&names)
		if err != nil {
			t.Fatal(err)
		}
		want := []string{"assistants_on", "automatic_messages_on", "close_account", "events_starting_between", "find_api_key", "find_automatic_unsubscribe", "find_billing_customer", "find_case_mailbox", "find_event", "find_event_rsvp", "find_invitation", "find_petition", "find_petition_signature", "find_shift_signup", "find_signup", "find_signup_form", "find_social_account", "find_unsubscribe", "find_volunteer_shift", "has_workspace_invitation", "is_platform_admin", "live_tenants", "mailings_in_review", "platform_account", "platform_account_counts", "platform_account_creations", "platform_account_events", "platform_account_terms", "platform_account_workspaces", "platform_accounts", "platform_admin_ids", "platform_email_health", "platform_job", "platform_job_counts", "platform_jobs", "platform_mailings_sent", "platform_people_count", "platform_tenant_names", "platform_user_names", "platform_worker_running", "platform_workspace", "platform_workspace_counts", "platform_workspaces", "provision_user", "record_error", "record_worker_modes", "review_mailing", "sending_domains_due", "set_account_disabled", "set_account_locked", "set_tenant_billing", "set_tenant_subscription", "set_tenant_suspended", "social_account_held_elsewhere", "social_page_in_use", "take_error_alerts", "tenants_on_trial", "use_workspace_invitation", "workspace_invitation_is_to"}
		if !slices.Equal(names, want) {
			t.Errorf("SECURITY DEFINER functions in public = %v, want %v", names, want)
		}
	})
}

func TestSetAccountDisabledIsLockedDown(t *testing.T) {
	ctx := t.Context()
	var owner string
	var securityDefiner, appCanExecute, publicCanExecute bool
	var config []string
	err := db.Superuser.QueryRow(ctx, `
		SELECT pg_get_userbyid(p.proowner), p.prosecdef, p.proconfig,
		       has_function_privilege('writ_app', p.oid, 'EXECUTE'),
		       EXISTS (SELECT 1 FROM aclexplode(p.proacl) a WHERE a.grantee = 0)
		FROM pg_proc p
		WHERE p.oid = 'public.set_account_disabled(text, boolean, text)'::regprocedure`,
	).Scan(&owner, &securityDefiner, &config, &appCanExecute, &publicCanExecute)
	if err != nil {
		t.Fatal(err)
	}
	if owner != "writ_owner" || !securityDefiner || !appCanExecute || publicCanExecute {
		t.Errorf("owner=%s security definer=%v writ_app execute=%v public execute=%v",
			owner, securityDefiner, appCanExecute, publicCanExecute)
	}
	if !slices.Contains(config, "search_path=pg_catalog, pg_temp") {
		t.Errorf("function settings = %v, want a fixed search_path", config)
	}

	// The lookup policy it uses shows writ_app nothing, even with the
	// setting it reads set by hand.
	user := provisionUser(t)
	err = database.WithUser(ctx, db.App, uuid.New(), func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SELECT set_config('app.account_lookup_email', $1, true)", user.Email); err != nil {
			return err
		}
		if n := visibleRows(t, tx)["users"]; n != 0 {
			t.Errorf("writ_app sees %d users by setting the lookup setting itself", n)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestAuditLogIsAppendOnly(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()

	statements := map[string]string{
		"update": "UPDATE audit_log SET action = 'tampered' WHERE id = $1",
		"delete": "DELETE FROM audit_log WHERE id = $1",
	}
	for name, sql := range statements {
		t.Run("application role cannot "+name, func(t *testing.T) {
			err := inTenant(t, f.a.tenant.ID, func(tx pgx.Tx) error {
				_, err := tx.Exec(ctx, sql, f.a.event.ID)
				return err
			})
			requireSQLState(t, err, insufficientPrivilege)
		})

		// The owner has the table privilege, but no row-level security
		// policy permits the statement, so it matches no rows.
		t.Run("owner role cannot "+name, func(t *testing.T) {
			err := database.WithTenant(ctx, db.Owner, f.a.tenant.ID, f.a.user.ID, func(tx pgx.Tx) error {
				tag, err := tx.Exec(ctx, sql, f.a.event.ID)
				if err == nil && tag.RowsAffected() != 0 {
					t.Errorf("the owner role changed %d audit_log rows", tag.RowsAffected())
				}
				return err
			})
			if err != nil {
				requireSQLState(t, err, insufficientPrivilege)
			}
		})

		// A superuser bypasses privileges and row-level security; the
		// trigger still refuses.
		t.Run("superuser cannot "+name, func(t *testing.T) {
			_, err := db.Superuser.Exec(ctx, sql, f.a.event.ID)
			requireSQLState(t, err, insufficientPrivilege)
		})
	}

	t.Run("nobody can truncate", func(t *testing.T) {
		_, err := db.App.Exec(ctx, "TRUNCATE audit_log")
		requireSQLState(t, err, insufficientPrivilege)
		_, err = db.Superuser.Exec(ctx, "TRUNCATE audit_log")
		requireSQLState(t, err, insufficientPrivilege)
	})

	var action string
	err := db.Superuser.QueryRow(ctx, "SELECT action FROM audit_log WHERE id = $1", f.a.event.ID).Scan(&action)
	if err != nil {
		t.Fatalf("the audit event is gone: %v", err)
	}
	if action != "membership.created" {
		t.Errorf("the audit event was changed: action = %q", action)
	}
}

func TestTermsAcceptancesBelongToOneUserAndAreAppendOnly(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	var id uuid.UUID
	err := inUser(t, f.a.user.ID, func(tx pgx.Tx) error {
		row, err := authdb.New(tx).InsertTermsAcceptance(ctx, authdb.InsertTermsAcceptanceParams{Version: "2026-12-12", AcceptedAt: time.Now()})
		id = row.ID
		return err
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Run("a user cannot read another user's, even in a shared tenant", func(t *testing.T) {
		addMembership(t, f.a, f.b.user.ID, "active")
		err := inUserAndTenant(t, f.a.tenant.ID, f.b.user.ID, func(tx pgx.Tx) error {
			var n int
			if err := tx.QueryRow(ctx, "SELECT count(*) FROM terms_acceptances WHERE id = $1 OR user_id = $2", id, f.a.user.ID).Scan(&n); err != nil {
				return err
			}
			if n != 0 {
				t.Errorf("user B can see user A's terms")
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	})

	t.Run("a user cannot record one for another user", func(t *testing.T) {
		err := inUser(t, f.b.user.ID, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, "INSERT INTO terms_acceptances (user_id, version, accepted_at) VALUES ($1, '2026-12-12', now())", f.a.user.ID)
			return err
		})
		requireSQLState(t, err, insufficientPrivilege)
	})

	t.Run("a version must be a date", func(t *testing.T) {
		err := inUser(t, f.a.user.ID, func(tx pgx.Tx) error {
			_, err := authdb.New(tx).InsertTermsAcceptance(ctx, authdb.InsertTermsAcceptanceParams{Version: "v2", AcceptedAt: time.Now()})
			return err
		})
		requireSQLState(t, err, "23514") // check_violation
	})

	for name, sql := range map[string]string{
		"update": "UPDATE terms_acceptances SET version = '2027-01-01' WHERE id = $1",
		"delete": "DELETE FROM terms_acceptances WHERE id = $1",
	} {
		t.Run("the user cannot "+name+" their own", func(t *testing.T) {
			err := inUser(t, f.a.user.ID, func(tx pgx.Tx) error {
				_, err := tx.Exec(ctx, sql, id)
				return err
			})
			requireSQLState(t, err, insufficientPrivilege)
		})
		t.Run("a superuser cannot "+name, func(t *testing.T) {
			_, err := db.Superuser.Exec(ctx, sql, id)
			requireSQLState(t, err, insufficientPrivilege)
		})
	}
	_, err = db.Superuser.Exec(ctx, "TRUNCATE terms_acceptances")
	requireSQLState(t, err, insufficientPrivilege)
}

func TestSecurityEventsBelongToOneUserAndAreAppendOnly(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()

	// Provisioning recorded one event for each user.
	var eventA uuid.UUID
	err := inUser(t, f.a.user.ID, func(tx pgx.Tx) error {
		events, err := authdb.New(tx).ListSecurityEventsForCurrentUser(ctx, 100)
		if err != nil {
			return err
		}
		if len(events) != 1 || events[0].UserID != f.a.user.ID || events[0].EventType != "user.provisioned" {
			t.Fatalf("user A sees %d events, want their own user.provisioned", len(events))
		}
		eventA = events[0].ID
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Run("a user cannot read another user's events, even in a shared tenant", func(t *testing.T) {
		addMembership(t, f.a, f.b.user.ID, "active")
		err := inUserAndTenant(t, f.a.tenant.ID, f.b.user.ID, func(tx pgx.Tx) error {
			var n int
			if err := tx.QueryRow(ctx, "SELECT count(*) FROM security_events WHERE id = $1 OR user_id = $2", eventA, f.a.user.ID).Scan(&n); err != nil {
				return err
			}
			if n != 0 {
				t.Errorf("user B can see user A's security events")
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	})

	t.Run("a user cannot write an event for another user", func(t *testing.T) {
		err := inUser(t, f.b.user.ID, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, "INSERT INTO security_events (user_id, event_type) VALUES ($1, 'profile.email_changed')", f.a.user.ID)
			return err
		})
		requireSQLState(t, err, insufficientPrivilege)
	})

	t.Run("a user can record an event for themselves", func(t *testing.T) {
		err := inUser(t, f.b.user.ID, func(tx pgx.Tx) error {
			event, err := authdb.New(tx).InsertSecurityEvent(ctx, authdb.InsertSecurityEventParams{
				EventType: "auth.mfa_required", Metadata: []byte(`{}`),
			})
			if err == nil && event.UserID != f.b.user.ID {
				t.Errorf("the event belongs to %s, want the current user", event.UserID)
			}
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	})

	t.Run("unknown event types are refused", func(t *testing.T) {
		err := inUser(t, f.a.user.ID, func(tx pgx.Tx) error {
			_, err := authdb.New(tx).InsertSecurityEvent(ctx, authdb.InsertSecurityEventParams{
				EventType: "something.else", Metadata: []byte(`{}`),
			})
			return err
		})
		requireSQLState(t, err, "23514") // check_violation
	})

	for name, sql := range map[string]string{
		"update": "UPDATE security_events SET event_type = 'auth.mfa_required' WHERE id = $1",
		"delete": "DELETE FROM security_events WHERE id = $1",
	} {
		t.Run("the user cannot "+name+" their own event", func(t *testing.T) {
			err := inUser(t, f.a.user.ID, func(tx pgx.Tx) error {
				_, err := tx.Exec(ctx, sql, eventA)
				return err
			})
			requireSQLState(t, err, insufficientPrivilege)
		})
		t.Run("a superuser cannot "+name, func(t *testing.T) {
			_, err := db.Superuser.Exec(ctx, sql, eventA)
			requireSQLState(t, err, insufficientPrivilege)
		})
	}
	_, err = db.Superuser.Exec(ctx, "TRUNCATE security_events")
	requireSQLState(t, err, insufficientPrivilege)
}

func TestWorkspaceCreationsBelongToOneUserAndAreAppendOnly(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()

	// User A records creating their own tenant, inside it, as the tenants
	// module does.
	var id uuid.UUID
	err := inUserAndTenant(t, f.a.tenant.ID, f.a.user.ID, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, "INSERT INTO workspace_creations (user_id, tenant_id, trial) VALUES ($1, $2, true) RETURNING id",
			f.a.user.ID, f.a.tenant.ID).Scan(&id)
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Run("another user cannot read it, even in the same tenant", func(t *testing.T) {
		addMembership(t, f.a, f.b.user.ID, "active")
		err := inUserAndTenant(t, f.a.tenant.ID, f.b.user.ID, func(tx pgx.Tx) error {
			var n int
			if err := tx.QueryRow(ctx, "SELECT count(*) FROM workspace_creations").Scan(&n); err != nil {
				return err
			}
			if n != 0 {
				t.Errorf("user B sees %d of user A's workspace creations", n)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	})

	t.Run("another user cannot record one for them", func(t *testing.T) {
		err := inUserAndTenant(t, f.b.tenant.ID, f.b.user.ID, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, "INSERT INTO workspace_creations (user_id, tenant_id, trial) VALUES ($1, $2, false)", f.a.user.ID, f.b.tenant.ID)
			return err
		})
		requireSQLState(t, err, insufficientPrivilege)
	})

	for name, sql := range map[string]string{
		"update": "UPDATE workspace_creations SET trial = false WHERE id = $1",
		"delete": "DELETE FROM workspace_creations WHERE id = $1",
	} {
		t.Run("the user cannot "+name+" their own", func(t *testing.T) {
			err := inUser(t, f.a.user.ID, func(tx pgx.Tx) error {
				_, err := tx.Exec(ctx, sql, id)
				return err
			})
			requireSQLState(t, err, insufficientPrivilege)
		})
		t.Run("a superuser cannot "+name, func(t *testing.T) {
			_, err := db.Superuser.Exec(ctx, sql, id)
			requireSQLState(t, err, insufficientPrivilege)
		})
	}
}

func TestDisablingAnAccount(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()

	eventTypes := func(t *testing.T, userID uuid.UUID) []string {
		t.Helper()
		var types []string
		err := inUser(t, userID, func(tx pgx.Tx) error {
			events, err := authdb.New(tx).ListSecurityEventsForCurrentUser(ctx, 100)
			for _, e := range events {
				types = append(types, e.EventType)
			}
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		slices.Reverse(types)
		return types
	}
	asOwnerFor := func(userID uuid.UUID, sql string, args ...any) (int64, error) {
		var n int64
		err := database.WithUser(ctx, db.Owner, userID, func(tx pgx.Tx) error {
			tag, err := tx.Exec(ctx, sql, args...)
			n = tag.RowsAffected()
			return err
		})
		return n, err
	}

	t.Run("the application role cannot set or clear it, even on its own row", func(t *testing.T) {
		for _, sql := range []string{
			"UPDATE users SET disabled_at = now() WHERE id = $1",
			"UPDATE users SET disabled_at = NULL WHERE id = $1",
		} {
			err := inUser(t, f.a.user.ID, func(tx pgx.Tx) error {
				_, err := tx.Exec(ctx, sql, f.a.user.ID)
				return err
			})
			requireSQLState(t, err, insufficientPrivilege)
		}
	})

	t.Run("an operator can only change the user they act for", func(t *testing.T) {
		n, err := asOwnerFor(f.a.user.ID, "UPDATE users SET disabled_at = now() WHERE id = $1", f.b.user.ID)
		if err != nil {
			t.Fatal(err)
		}
		if n != 0 {
			t.Errorf("disabled %d other users", n)
		}
		// With no user context at all, nothing matches either.
		tag, err := db.Owner.Exec(ctx, "UPDATE users SET disabled_at = now()")
		if err != nil {
			t.Fatal(err)
		}
		if tag.RowsAffected() != 0 {
			t.Errorf("disabled %d users with no context", tag.RowsAffected())
		}
	})

	t.Run("each change of state records one event", func(t *testing.T) {
		id := f.a.user.ID
		steps := []string{
			"UPDATE users SET disabled_at = now() WHERE id = $1",
			// Already disabled: moving the timestamp is not a new event.
			"UPDATE users SET disabled_at = now() + interval '1 hour' WHERE id = $1",
			// Another column: not an event.
			"UPDATE users SET locale = 'en' WHERE id = $1",
			"UPDATE users SET disabled_at = NULL WHERE id = $1",
			// Already enabled.
			"UPDATE users SET disabled_at = NULL WHERE id = $1",
		}
		for _, sql := range steps {
			if n, err := asOwnerFor(id, sql, id); err != nil || n != 1 {
				t.Fatalf("%s: %d rows, err = %v", sql, n, err)
			}
		}
		want := []string{"user.provisioned", "account.disabled", "account.enabled"}
		if got := eventTypes(t, id); !slices.Equal(got, want) {
			t.Errorf("security events = %v, want %v", got, want)
		}
		if got := eventTypes(t, f.b.user.ID); !slices.Equal(got, []string{"user.provisioned"}) {
			t.Errorf("another user's events = %v, want only user.provisioned", got)
		}
	})

	t.Run("a change that is rolled back leaves no event", func(t *testing.T) {
		id := f.b.user.ID
		boom := errors.New("boom")
		err := database.WithUser(ctx, db.Owner, id, func(tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, "UPDATE users SET disabled_at = now() WHERE id = $1", id); err != nil {
				return err
			}
			return boom
		})
		if !errors.Is(err, boom) {
			t.Fatal(err)
		}
		if got := eventTypes(t, id); !slices.Equal(got, []string{"user.provisioned"}) {
			t.Errorf("security events = %v, want only user.provisioned", got)
		}
	})
}

func TestPlatformAdminFlag(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	id := f.a.user.ID

	asOwnerFor := func(userID uuid.UUID, sql string, args ...any) (int64, error) {
		var n int64
		err := database.WithUser(ctx, db.Owner, userID, func(tx pgx.Tx) error {
			tag, err := tx.Exec(ctx, sql, args...)
			n = tag.RowsAffected()
			return err
		})
		return n, err
	}
	eventTypes := func(userID uuid.UUID) []string {
		var types []string
		err := inUser(t, userID, func(tx pgx.Tx) error {
			events, err := authdb.New(tx).ListSecurityEventsForCurrentUser(ctx, 100)
			for _, e := range events {
				types = append(types, e.EventType)
			}
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		slices.Reverse(types)
		return types
	}

	t.Run("nobody is one by default", func(t *testing.T) {
		if f.a.user.PlatformAdmin || f.b.user.PlatformAdmin {
			t.Error("a newly provisioned user is a platform admin")
		}
	})

	t.Run("the application role cannot grant it, even to its own user", func(t *testing.T) {
		err := inUser(t, id, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, "UPDATE users SET platform_admin = true WHERE id = $1", id)
			return err
		})
		requireSQLState(t, err, insufficientPrivilege)
	})

	t.Run("an operator grants and revokes it, and each change is recorded once", func(t *testing.T) {
		for _, sql := range []string{
			"UPDATE users SET platform_admin = true WHERE id = $1",
			"UPDATE users SET platform_admin = true WHERE id = $1", // no change, no event
			"UPDATE users SET platform_admin = false WHERE id = $1",
		} {
			if n, err := asOwnerFor(id, sql, id); err != nil || n != 1 {
				t.Fatalf("%s: %d rows, err = %v", sql, n, err)
			}
		}
		want := []string{"user.provisioned", "platform_admin.granted", "platform_admin.revoked"}
		if got := eventTypes(id); !slices.Equal(got, want) {
			t.Errorf("security events = %v, want %v", got, want)
		}
	})

	// The flag is in no policy: a platform admin with no membership sees
	// exactly what any other stranger sees of a tenant, which is nothing.
	t.Run("it gives no access to any tenant", func(t *testing.T) {
		admin := provisionUser(t)
		if n, err := asOwnerFor(admin.ID, "UPDATE users SET platform_admin = true WHERE id = $1", admin.ID); err != nil || n != 1 {
			t.Fatalf("granting: %d rows, err = %v", n, err)
		}
		err := inUser(t, admin.ID, func(tx pgx.Tx) error {
			counts := visibleRows(t, tx)
			if counts["tenants"] != 0 || counts["memberships"] != 0 || counts["audit_log"] != 0 {
				t.Errorf("a platform admin with no membership sees %v", counts)
			}
			if counts["users"] != 1 {
				t.Errorf("a platform admin sees %d users, want only themselves", counts["users"])
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	})
}

// contactsTables are the contacts module's tables (migration 00013).
var contactsTables = []string{
	"custom_fields", "households", "list_assignments", "lists", "people", "person_emails", "person_field_values",
	"person_phones", "person_tags", "tags",
}

func TestTenantCannotReadOrWriteAnotherTenantsPeople(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()

	t.Run("reads", func(t *testing.T) {
		err := inUserAndTenant(t, f.a.tenant.ID, f.a.user.ID, func(tx pgx.Tx) error {
			q := contactsdb.New(tx)
			people, err := q.ListPeople(ctx, contactsdb.ListPeopleParams{PageSize: 100})
			if err != nil {
				return err
			}
			if len(people) != 1 || people[0].ID != f.a.person.ID {
				t.Errorf("tenant A lists %d people, want only its own", len(people))
			}
			tags, err := q.ListTags(ctx, contactsdb.ListTagsParams{PageSize: 100})
			if err != nil {
				return err
			}
			if len(tags) != 1 || tags[0].ID != f.a.tag.ID {
				t.Errorf("tenant A lists %d tags, want only its own", len(tags))
			}
			if _, err := q.GetPerson(ctx, f.b.person.ID); !errors.Is(err, pgx.ErrNoRows) {
				t.Errorf("tenant A reading tenant B's person: err = %v, want pgx.ErrNoRows", err)
			}
			if _, err := q.GetHousehold(ctx, f.b.household.ID); !errors.Is(err, pgx.ErrNoRows) {
				t.Errorf("tenant A reading tenant B's household: err = %v, want pgx.ErrNoRows", err)
			}
			emails, err := q.ListEmailsOf(ctx, []uuid.UUID{f.b.person.ID})
			if err != nil {
				return err
			}
			phones, err := q.ListPhonesOf(ctx, []uuid.UUID{f.b.person.ID})
			if err != nil {
				return err
			}
			personTags, err := q.ListTagsOf(ctx, []uuid.UUID{f.b.person.ID})
			if err != nil {
				return err
			}
			if len(emails)+len(phones)+len(personTags) != 0 {
				t.Errorf("tenant A sees %d emails, %d phones and %d tags of tenant B's person", len(emails), len(phones), len(personTags))
			}
			// The same address finds tenant A's own household, never B's.
			h, err := q.FindHouseholdByKey(ctx, fixtureAddressKey)
			if err != nil || h.ID != f.a.household.ID {
				t.Errorf("finding the address = %v, %v; want tenant A's household", h.ID, err)
			}
			// Row-level security alone, with no filter in the queries.
			for _, table := range contactsTables {
				var n int
				err := tx.QueryRow(ctx, "SELECT count(*) FROM "+pgx.Identifier{table}.Sanitize()+" WHERE tenant_id = $1", f.b.tenant.ID).Scan(&n)
				if err != nil {
					return err
				}
				if n != 0 {
					t.Errorf("tenant A sees %d of tenant B's rows in %s", n, table)
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	})

	t.Run("updates", func(t *testing.T) {
		err := inUserAndTenant(t, f.a.tenant.ID, f.a.user.ID, func(tx pgx.Tx) error {
			q := contactsdb.New(tx)
			if _, err := q.UpdatePerson(ctx, contactsdb.UpdatePersonParams{ID: f.b.person.ID, FirstName: "Changed"}); !errors.Is(err, pgx.ErrNoRows) {
				t.Errorf("tenant A changing tenant B's person: err = %v, want pgx.ErrNoRows", err)
			}
			if n, err := q.DeletePerson(ctx, f.b.person.ID); err != nil || n != 0 {
				t.Errorf("tenant A deleting tenant B's person: %d rows, err = %v", n, err)
			}
			if n, err := q.DeleteTag(ctx, f.b.tag.ID); err != nil || n != 0 {
				t.Errorf("tenant A deleting tenant B's tag: %d rows, err = %v", n, err)
			}
			for _, table := range contactsTables {
				tag, err := tx.Exec(ctx, "UPDATE "+pgx.Identifier{table}.Sanitize()+" SET updated_at = now() WHERE tenant_id = $1", f.b.tenant.ID)
				if err != nil {
					return err
				}
				if tag.RowsAffected() != 0 {
					t.Errorf("tenant A changed %d of tenant B's rows in %s", tag.RowsAffected(), table)
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	})

	inA := func(t *testing.T, sql string, args ...any) error {
		t.Helper()
		return inUserAndTenant(t, f.a.tenant.ID, f.a.user.ID, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, sql, args...)
			return err
		})
	}
	b := f.b

	t.Run("inserts into tenant B", func(t *testing.T) {
		inserts := map[string]struct {
			sql  string
			args []any
		}{
			"households": {"INSERT INTO households (tenant_id, line1, city, region, country, address_key) VALUES ($1, '1 Example St', 'Ottawa', 'ON', 'CA', 'other')", []any{b.tenant.ID}},
			"people":     {"INSERT INTO people (tenant_id, first_name) VALUES ($1, 'Sam')", []any{b.tenant.ID}},
			"person_emails": {"INSERT INTO person_emails (tenant_id, person_id, email, ordinal) VALUES ($1, $2, 'sam@example.test', 1)",
				[]any{b.tenant.ID, b.person.ID}},
			"person_phones": {"INSERT INTO person_phones (tenant_id, person_id, number, kind, ordinal) VALUES ($1, $2, '+16135550199', 'home', 1)",
				[]any{b.tenant.ID, b.person.ID}},
			"tags":          {"INSERT INTO tags (tenant_id, name) VALUES ($1, 'Other')", []any{b.tenant.ID}},
			"person_tags":   {"INSERT INTO person_tags (tenant_id, person_id, tag_id) VALUES ($1, $2, $3)", []any{b.tenant.ID, b.person.ID, b.tag.ID}},
			"custom_fields": {"INSERT INTO custom_fields (tenant_id, label, kind) VALUES ($1, 'Other', 'text')", []any{b.tenant.ID}},
			"lists":         {"INSERT INTO lists (tenant_id, name) VALUES ($1, 'Other')", []any{b.tenant.ID}},
			"list_assignments": {"INSERT INTO list_assignments (tenant_id, list_id, user_id) VALUES ($1, $2, $3)",
				[]any{b.tenant.ID, b.list.ID, f.a.user.ID}},
			"person_field_values": {"INSERT INTO person_field_values (tenant_id, person_id, field_id, value) VALUES ($1, $2, $3, '\"x\"')",
				[]any{b.tenant.ID, b.person.ID, b.field.ID}},
		}
		for _, table := range contactsTables {
			insert := inserts[table]
			t.Run(table, func(t *testing.T) {
				requireSQLState(t, inA(t, insert.sql, insert.args...), insufficientPrivilege)
			})
		}
	})

	t.Run("moving tenant A's rows into tenant B", func(t *testing.T) {
		for _, table := range contactsTables {
			t.Run(table, func(t *testing.T) {
				err := inA(t, "UPDATE "+pgx.Identifier{table}.Sanitize()+" SET tenant_id = $1", b.tenant.ID)
				requireSQLState(t, err, insufficientPrivilege)
			})
		}
	})

	// Rows of tenant A that point at tenant B's rows: the foreign keys
	// carry tenant_id, so there is no such row to point at.
	t.Run("links to tenant B's rows", func(t *testing.T) {
		const foreignKeyViolation = "23503"
		links := map[string]struct {
			sql  string
			args []any
		}{
			"a person in tenant B's household": {"INSERT INTO people (tenant_id, household_id, first_name) VALUES ($1, $2, 'Sam')",
				[]any{f.a.tenant.ID, b.household.ID}},
			"moving a person into tenant B's household": {"UPDATE people SET household_id = $1 WHERE id = $2",
				[]any{b.household.ID, f.a.person.ID}},
			"an email address on tenant B's person": {"INSERT INTO person_emails (tenant_id, person_id, email, ordinal) VALUES ($1, $2, 'sam@example.test', 1)",
				[]any{f.a.tenant.ID, b.person.ID}},
			"a phone number on tenant B's person": {"INSERT INTO person_phones (tenant_id, person_id, number, kind, ordinal) VALUES ($1, $2, '+16135550199', 'home', 1)",
				[]any{f.a.tenant.ID, b.person.ID}},
			"tenant B's tag on tenant A's person": {"INSERT INTO person_tags (tenant_id, person_id, tag_id) VALUES ($1, $2, $3)",
				[]any{f.a.tenant.ID, f.a.person.ID, b.tag.ID}},
			"tenant A's tag on tenant B's person": {"INSERT INTO person_tags (tenant_id, person_id, tag_id) VALUES ($1, $2, $3)",
				[]any{f.a.tenant.ID, b.person.ID, f.a.tag.ID}},
			"a value in tenant B's field": {"INSERT INTO person_field_values (tenant_id, person_id, field_id, value) VALUES ($1, $2, $3, 'true')",
				[]any{f.a.tenant.ID, f.a.person.ID, b.field.ID}},
			"a value on tenant B's person": {"INSERT INTO person_field_values (tenant_id, person_id, field_id, value) VALUES ($1, $2, $3, 'true')",
				[]any{f.a.tenant.ID, b.person.ID, f.a.field.ID}},
			"a person merged into tenant B's person": {"UPDATE people SET deleted_at = now(), merged_into = $1 WHERE id = $2",
				[]any{b.person.ID, f.a.person.ID}},
			"an assignment to tenant B's list": {"INSERT INTO list_assignments (tenant_id, list_id, user_id) VALUES ($1, $2, $3)",
				[]any{f.a.tenant.ID, b.list.ID, f.a.user.ID}},
		}
		for name, link := range links {
			t.Run(name, func(t *testing.T) {
				requireSQLState(t, inA(t, link.sql, link.args...), foreignKeyViolation)
			})
		}
	})

	t.Run("no hard deletes", func(t *testing.T) {
		for _, table := range contactsTables {
			t.Run(table, func(t *testing.T) {
				err := inA(t, "DELETE FROM "+pgx.Identifier{table}.Sanitize()+" WHERE tenant_id = $1", f.a.tenant.ID)
				requireSQLState(t, err, insufficientPrivilege)
			})
		}
	})
}

// organisationTables are the tables of organisations and relationships
// (migration 00047, decision 0049).
var organisationTables = []string{"organisations", "person_organisations", "person_relationships"}

func TestTenantCannotReadOrWriteAnotherTenantsOrganisations(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	const foreignKeyViolation = "23503"

	// Each tenant gets an organisation, a second person, a link and a
	// relationship, written as the superuser.
	type seeded struct{ org, other, link, rel uuid.UUID }
	seed := func(tenantID, personID uuid.UUID) seeded {
		t.Helper()
		var s seeded
		if err := db.Superuser.QueryRow(ctx, "INSERT INTO organisations (tenant_id, name) VALUES ($1, 'Example Food Bank') RETURNING id", tenantID).Scan(&s.org); err != nil {
			t.Fatal(err)
		}
		if err := db.Superuser.QueryRow(ctx, "INSERT INTO people (tenant_id, first_name) VALUES ($1, 'Robin') RETURNING id", tenantID).Scan(&s.other); err != nil {
			t.Fatal(err)
		}
		if err := db.Superuser.QueryRow(ctx, "INSERT INTO person_organisations (tenant_id, person_id, organisation_id) VALUES ($1, $2, $3) RETURNING id",
			tenantID, personID, s.org).Scan(&s.link); err != nil {
			t.Fatal(err)
		}
		if err := db.Superuser.QueryRow(ctx, "INSERT INTO person_relationships (tenant_id, person_id, other_id, kind) VALUES ($1, $2, $3, 'parent') RETURNING id",
			tenantID, personID, s.other).Scan(&s.rel); err != nil {
			t.Fatal(err)
		}
		return s
	}
	a, b := seed(f.a.tenant.ID, f.a.person.ID), seed(f.b.tenant.ID, f.b.person.ID)

	inA := func(t *testing.T, sql string, args ...any) error {
		t.Helper()
		return inUserAndTenant(t, f.a.tenant.ID, f.a.user.ID, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, sql, args...)
			return err
		})
	}

	t.Run("reads", func(t *testing.T) {
		err := inUserAndTenant(t, f.a.tenant.ID, f.a.user.ID, func(tx pgx.Tx) error {
			q := contactsdb.New(tx)
			orgs, err := q.ListOrganisations(ctx, contactsdb.ListOrganisationsParams{PageSize: 100})
			if err != nil {
				return err
			}
			if len(orgs) != 1 || orgs[0].ID != a.org {
				t.Errorf("tenant A lists %d organisations, want only its own", len(orgs))
			}
			if _, err := q.GetOrganisation(ctx, b.org); !errors.Is(err, pgx.ErrNoRows) {
				t.Errorf("tenant A reading tenant B's organisation: err = %v, want pgx.ErrNoRows", err)
			}
			links, err := q.ListOrganisationsOf(ctx, []uuid.UUID{f.b.person.ID})
			if err != nil {
				return err
			}
			rels, err := q.ListRelationshipsOf(ctx, f.b.person.ID)
			if err != nil {
				return err
			}
			if len(links)+len(rels) != 0 {
				t.Errorf("tenant A sees %d links and %d relationships of tenant B's person", len(links), len(rels))
			}
			for _, table := range organisationTables {
				var n int
				if err := tx.QueryRow(ctx, "SELECT count(*) FROM "+pgx.Identifier{table}.Sanitize()+" WHERE tenant_id = $1", f.b.tenant.ID).Scan(&n); err != nil {
					return err
				}
				if n != 0 {
					t.Errorf("tenant A sees %d of tenant B's rows in %s", n, table)
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	})

	t.Run("updates", func(t *testing.T) {
		err := inUserAndTenant(t, f.a.tenant.ID, f.a.user.ID, func(tx pgx.Tx) error {
			q := contactsdb.New(tx)
			if n, err := q.DeleteOrganisation(ctx, b.org); err != nil || n != 0 {
				t.Errorf("tenant A deleting tenant B's organisation: %d rows, err = %v", n, err)
			}
			if n, err := q.UnlinkPerson(ctx, contactsdb.UnlinkPersonParams{ID: b.link, PersonID: f.b.person.ID}); err != nil || n != 0 {
				t.Errorf("tenant A unlinking tenant B's person: %d rows, err = %v", n, err)
			}
			if n, err := q.EndRelationship(ctx, contactsdb.EndRelationshipParams{ID: b.rel, Person: f.b.person.ID}); err != nil || n != 0 {
				t.Errorf("tenant A ending tenant B's relationship: %d rows, err = %v", n, err)
			}
			for _, table := range organisationTables {
				tag, err := tx.Exec(ctx, "UPDATE "+pgx.Identifier{table}.Sanitize()+" SET updated_at = now() WHERE tenant_id = $1", f.b.tenant.ID)
				if err != nil {
					return err
				}
				if tag.RowsAffected() != 0 {
					t.Errorf("tenant A changed %d of tenant B's rows in %s", tag.RowsAffected(), table)
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	})

	t.Run("inserts into tenant B", func(t *testing.T) {
		for table, insert := range map[string]struct {
			sql  string
			args []any
		}{
			"organisations": {"INSERT INTO organisations (tenant_id, name) VALUES ($1, 'Other')", []any{f.b.tenant.ID}},
			"person_organisations": {"INSERT INTO person_organisations (tenant_id, person_id, organisation_id) VALUES ($1, $2, $3)",
				[]any{f.b.tenant.ID, b.other, b.org}},
			"person_relationships": {"INSERT INTO person_relationships (tenant_id, person_id, other_id, kind) VALUES ($1, $2, $3, 'caregiver')",
				[]any{f.b.tenant.ID, f.b.person.ID, b.other}},
		} {
			t.Run(table, func(t *testing.T) {
				requireSQLState(t, inA(t, insert.sql, insert.args...), insufficientPrivilege)
			})
		}
	})

	t.Run("moving tenant A's rows into tenant B", func(t *testing.T) {
		for _, table := range organisationTables {
			t.Run(table, func(t *testing.T) {
				requireSQLState(t, inA(t, "UPDATE "+pgx.Identifier{table}.Sanitize()+" SET tenant_id = $1", f.b.tenant.ID), insufficientPrivilege)
			})
		}
	})

	t.Run("links to tenant B's rows", func(t *testing.T) {
		for name, link := range map[string]struct {
			sql  string
			args []any
		}{
			"tenant A's person at tenant B's organisation": {"INSERT INTO person_organisations (tenant_id, person_id, organisation_id) VALUES ($1, $2, $3)",
				[]any{f.a.tenant.ID, f.a.person.ID, b.org}},
			"tenant B's person at tenant A's organisation": {"INSERT INTO person_organisations (tenant_id, person_id, organisation_id) VALUES ($1, $2, $3)",
				[]any{f.a.tenant.ID, f.b.person.ID, a.org}},
			"tenant A's person related to tenant B's": {"INSERT INTO person_relationships (tenant_id, person_id, other_id, kind) VALUES ($1, $2, $3, 'parent')",
				[]any{f.a.tenant.ID, f.a.person.ID, f.b.person.ID}},
			"tenant B's person related to tenant A's": {"INSERT INTO person_relationships (tenant_id, person_id, other_id, kind) VALUES ($1, $2, $3, 'parent')",
				[]any{f.a.tenant.ID, f.b.person.ID, f.a.person.ID}},
		} {
			t.Run(name, func(t *testing.T) {
				requireSQLState(t, inA(t, link.sql, link.args...), foreignKeyViolation)
			})
		}
	})

	t.Run("no hard deletes", func(t *testing.T) {
		for _, table := range organisationTables {
			t.Run(table, func(t *testing.T) {
				requireSQLState(t, inA(t, "DELETE FROM "+pgx.Identifier{table}.Sanitize()+" WHERE tenant_id = $1", f.a.tenant.ID), insufficientPrivilege)
			})
		}
	})

	t.Run("a relationship is between two people, and one that reads both ways is stored once", func(t *testing.T) {
		const checkViolation = "23514"
		requireSQLState(t, inA(t, "INSERT INTO person_relationships (tenant_id, person_id, other_id, kind) VALUES ($1, $2, $2, 'parent')",
			f.a.tenant.ID, f.a.person.ID), checkViolation)
		low, high := f.a.person.ID, a.other
		if bytes.Compare(low[:], high[:]) > 0 {
			low, high = high, low
		}
		requireSQLState(t, inA(t, "INSERT INTO person_relationships (tenant_id, person_id, other_id, kind) VALUES ($1, $2, $3, 'sibling')",
			f.a.tenant.ID, high, low), checkViolation)
	})
}

// Consent history is append-only, like audit_log, and per tenant.
func TestConsentHistoryIsAppendOnlyAndPerTenant(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	inA := func(t *testing.T, sql string, args ...any) error {
		t.Helper()
		return inUserAndTenant(t, f.a.tenant.ID, f.a.user.ID, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, sql, args...)
			return err
		})
	}

	err := inUserAndTenant(t, f.a.tenant.ID, f.a.user.ID, func(tx pgx.Tx) error {
		q := contactsdb.New(tx)
		current, err := q.CurrentConsentOf(ctx, []uuid.UUID{f.a.person.ID, f.b.person.ID})
		if err != nil {
			return err
		}
		if len(current) != 1 || current[0].PersonID != f.a.person.ID || current[0].Status != "opted_in" {
			t.Errorf("tenant A sees consent %+v, want only its own person's", current)
		}
		history, err := q.ListConsentHistory(ctx, contactsdb.ListConsentHistoryParams{PersonID: f.b.person.ID, PageSize: 10})
		if err != nil {
			return err
		}
		if len(history) != 0 {
			t.Errorf("tenant A sees %d of tenant B's consent changes", len(history))
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	insert := "INSERT INTO consent_events (tenant_id, person_id, channel, status, source, occurred_at) VALUES ($1, $2, 'sms', 'opted_in', 'other', now())"
	t.Run("insert into tenant B", func(t *testing.T) {
		requireSQLState(t, inA(t, insert, f.b.tenant.ID, f.b.person.ID), insufficientPrivilege)
	})
	t.Run("point at tenant B's person", func(t *testing.T) {
		requireSQLState(t, inA(t, insert, f.a.tenant.ID, f.b.person.ID), "23503")
	})
	t.Run("no updates", func(t *testing.T) {
		requireSQLState(t, inA(t, "UPDATE consent_events SET status = 'opted_out' WHERE id = $1", f.a.consent.ID), insufficientPrivilege)
	})
	t.Run("no deletes", func(t *testing.T) {
		requireSQLState(t, inA(t, "DELETE FROM consent_events WHERE id = $1", f.a.consent.ID), insufficientPrivilege)
	})
	t.Run("not in the future", func(t *testing.T) {
		requireSQLState(t, inA(t, "INSERT INTO consent_events (tenant_id, person_id, channel, status, source, occurred_at) VALUES ($1, $2, 'sms', 'opted_in', 'other', now() + interval '1 day')",
			f.a.tenant.ID, f.a.person.ID), "23514")
	})
	t.Run("the latest by when it happened wins", func(t *testing.T) {
		// Opted out yesterday, then a paper form from last week is typed
		// in: the person is still opted out.
		err := inUserAndTenant(t, f.a.tenant.ID, f.a.user.ID, func(tx pgx.Tx) error {
			q := contactsdb.New(tx)
			for _, c := range []struct {
				status string
				ago    time.Duration
			}{{"opted_out", 24 * time.Hour}, {"opted_in", 7 * 24 * time.Hour}} {
				if _, err := q.RecordConsent(ctx, contactsdb.RecordConsentParams{
					PersonID: f.a.person.ID, Channel: "mail", Status: c.status, Source: "letter",
					OccurredAt: time.Now().Add(-c.ago),
				}); err != nil {
					return err
				}
			}
			current, err := q.CurrentConsentOf(ctx, []uuid.UUID{f.a.person.ID})
			if err != nil {
				return err
			}
			for _, row := range current {
				if row.Channel == "mail" && row.Status != "opted_out" {
					t.Errorf("mail = %s, want opted_out", row.Status)
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	})
}

func TestTenantCannotReadOrWriteAnotherTenantsCases(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	a, b := f.a, f.b
	tables := []string{"case_counters", "case_events", "case_notes", "case_topics", "cases"}
	inA := func(t *testing.T, sql string, args ...any) error {
		t.Helper()
		return inUserAndTenant(t, a.tenant.ID, a.user.ID, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, sql, args...)
			return err
		})
	}

	t.Run("reads", func(t *testing.T) {
		err := inUserAndTenant(t, a.tenant.ID, a.user.ID, func(tx pgx.Tx) error {
			q := casesdb.New(tx)
			list, err := q.ListCases(ctx, casesdb.ListCasesParams{QuietDays: 14, PageSize: 100})
			if err != nil {
				return err
			}
			if len(list) != 1 || list[0].ID != a.caseRow.ID {
				t.Errorf("tenant A lists %d cases, want only its own", len(list))
			}
			if _, err := q.GetCase(ctx, b.caseRow.ID); !errors.Is(err, pgx.ErrNoRows) {
				t.Errorf("tenant A reading tenant B's case: err = %v", err)
			}
			notes, err := q.ListCaseNotes(ctx, casesdb.ListCaseNotesParams{CaseID: b.caseRow.ID, PageSize: 10})
			if err != nil {
				return err
			}
			events, err := q.ListCaseEvents(ctx, casesdb.ListCaseEventsParams{CaseID: b.caseRow.ID, PageSize: 10})
			if err != nil {
				return err
			}
			if len(notes)+len(events) != 0 {
				t.Errorf("tenant A sees %d notes and %d events of tenant B's case", len(notes), len(events))
			}
			for _, table := range tables {
				var n int
				if err := tx.QueryRow(ctx, "SELECT count(*) FROM "+pgx.Identifier{table}.Sanitize()+" WHERE tenant_id = $1", b.tenant.ID).Scan(&n); err != nil {
					return err
				}
				if n != 0 {
					t.Errorf("tenant A sees %d of tenant B's rows in %s", n, table)
				}
			}
			// Both tenants have a case number 1, each its own.
			if n, err := q.NextCaseNumber(ctx); err != nil || n != 2 {
				t.Errorf("tenant A's next number = %d, %v; want 2", n, err)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	})

	t.Run("updates", func(t *testing.T) {
		for _, table := range []string{"case_counters", "case_notes", "case_topics", "cases"} {
			err := inUserAndTenant(t, a.tenant.ID, a.user.ID, func(tx pgx.Tx) error {
				tag, err := tx.Exec(ctx, "UPDATE "+pgx.Identifier{table}.Sanitize()+" SET updated_at = now() WHERE tenant_id = $1", b.tenant.ID)
				if err == nil && tag.RowsAffected() != 0 {
					t.Errorf("tenant A changed %d of tenant B's rows in %s", tag.RowsAffected(), table)
				}
				return err
			})
			if err != nil {
				t.Fatal(err)
			}
		}
	})

	t.Run("inserts into tenant B", func(t *testing.T) {
		for name, insert := range map[string]struct {
			sql  string
			args []any
		}{
			"case_counters": {"INSERT INTO case_counters (tenant_id, last_number) VALUES ($1, 99)", []any{b.tenant.ID}},
			"case_topics":   {"INSERT INTO case_topics (tenant_id, name) VALUES ($1, 'Other')", []any{b.tenant.ID}},
			"cases": {"INSERT INTO cases (tenant_id, number, person_id, summary) VALUES ($1, 99, $2, 'x')",
				[]any{b.tenant.ID, b.person.ID}},
			"case_notes": {"INSERT INTO case_notes (tenant_id, case_id, body) VALUES ($1, $2, 'x')", []any{b.tenant.ID, b.caseRow.ID}},
			"case_events": {"INSERT INTO case_events (tenant_id, case_id, action) VALUES ($1, $2, 'changed')",
				[]any{b.tenant.ID, b.caseRow.ID}},
		} {
			t.Run(name, func(t *testing.T) {
				requireSQLState(t, inA(t, insert.sql, insert.args...), insufficientPrivilege)
			})
		}
	})

	t.Run("links to tenant B's rows", func(t *testing.T) {
		for name, link := range map[string]struct {
			sql  string
			args []any
		}{
			"a case for tenant B's person": {"INSERT INTO cases (tenant_id, number, person_id, summary) VALUES ($1, 99, $2, 'x')",
				[]any{a.tenant.ID, b.person.ID}},
			"a case under tenant B's topic": {"INSERT INTO cases (tenant_id, number, person_id, topic_id, summary) VALUES ($1, 99, $2, $3, 'x')",
				[]any{a.tenant.ID, a.person.ID, b.topic.ID}},
			"a note on tenant B's case": {"INSERT INTO case_notes (tenant_id, case_id, body) VALUES ($1, $2, 'x')",
				[]any{a.tenant.ID, b.caseRow.ID}},
			"history of tenant B's case": {"INSERT INTO case_events (tenant_id, case_id, action) VALUES ($1, $2, 'changed')",
				[]any{a.tenant.ID, b.caseRow.ID}},
		} {
			t.Run(name, func(t *testing.T) {
				requireSQLState(t, inA(t, link.sql, link.args...), "23503")
			})
		}
	})

	t.Run("moving tenant A's rows into tenant B", func(t *testing.T) {
		for _, table := range []string{"case_counters", "case_notes", "case_topics", "cases"} {
			requireSQLState(t, inA(t, "UPDATE "+pgx.Identifier{table}.Sanitize()+" SET tenant_id = $1", b.tenant.ID), insufficientPrivilege)
		}
	})

	t.Run("history is append-only, and nothing is hard deleted", func(t *testing.T) {
		requireSQLState(t, inA(t, "UPDATE case_events SET action = 'deleted'"), insufficientPrivilege)
		for _, table := range tables {
			requireSQLState(t, inA(t, "DELETE FROM "+pgx.Identifier{table}.Sanitize()+" WHERE tenant_id = $1", a.tenant.ID), insufficientPrivilege)
		}
	})

	t.Run("constraints", func(t *testing.T) {
		requireSQLState(t, inA(t, "INSERT INTO cases (tenant_id, number, person_id, summary) VALUES ($1, 1, $2, 'x')",
			a.tenant.ID, a.person.ID), "23505")
		requireSQLState(t, inA(t, "INSERT INTO case_topics (tenant_id, name) VALUES ($1, 'PASSPORTS')", a.tenant.ID), "23505")
		requireSQLState(t, inA(t, "UPDATE cases SET status = 'closed' WHERE id = $1", a.caseRow.ID), "23514")
		requireSQLState(t, inA(t, "UPDATE cases SET consent_to_act = 'verbal' WHERE id = $1", a.caseRow.ID), "23514")
		requireSQLState(t, inA(t, "UPDATE cases SET summary = '' WHERE id = $1", a.caseRow.ID), "23514")
	})
}

func TestTenantCannotReadOrWriteAnotherTenantsImports(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	inA := func(t *testing.T, sql string, args ...any) error {
		t.Helper()
		return inUserAndTenant(t, f.a.tenant.ID, f.a.user.ID, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, sql, args...)
			return err
		})
	}
	err := inUserAndTenant(t, f.a.tenant.ID, f.a.user.ID, func(tx pgx.Tx) error {
		if _, err := importsdb.New(tx).GetImport(ctx, f.b.imported.ID); !errors.Is(err, pgx.ErrNoRows) {
			t.Errorf("tenant A reading tenant B's import: err = %v", err)
		}
		tag, err := tx.Exec(ctx, "UPDATE imports SET status = 'failed' WHERE tenant_id = $1", f.b.tenant.ID)
		if err == nil && tag.RowsAffected() != 0 {
			t.Errorf("tenant A changed %d of tenant B's imports", tag.RowsAffected())
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	insert := "INSERT INTO imports (id, tenant_id, status, file_key, delimiter, columns, row_count, created_by) VALUES ($1, $2, 'uploaded', $3, ',', '[]', 1, $4)"
	otherID := uuid.Must(uuid.NewV7())
	requireSQLState(t, inA(t, insert, otherID, f.b.tenant.ID, files.ImportKey(f.b.tenant.ID, otherID), f.a.user.ID), insufficientPrivilege)
	// A row points only at its own file in its own tenant's folder.
	ownID := uuid.Must(uuid.NewV7())
	requireSQLState(t, inA(t, insert, ownID, f.a.tenant.ID, files.ImportKey(f.b.tenant.ID, ownID), f.a.user.ID), "23514")
	requireSQLState(t, inA(t, insert, ownID, f.a.tenant.ID, files.ImportKey(f.a.tenant.ID, f.a.imported.ID), f.a.user.ID), "23514")
	requireSQLState(t, inA(t, insert, ownID, f.a.tenant.ID, files.ExportKey(f.a.tenant.ID, ownID), f.a.user.ID), "23514")
	requireSQLState(t, inA(t, "UPDATE imports SET file_key = $1 WHERE id = $2", files.ImportKey(f.b.tenant.ID, f.a.imported.ID), f.a.imported.ID), "23514")
	requireSQLState(t, inA(t, "UPDATE imports SET file_key = NULL WHERE id = $1", f.a.imported.ID), "23514")
	requireSQLState(t, inA(t, "UPDATE imports SET tenant_id = $1", f.b.tenant.ID), insufficientPrivilege)
	requireSQLState(t, inA(t, "DELETE FROM imports WHERE tenant_id = $1", f.a.tenant.ID), insufficientPrivilege)
	// A person cannot claim to come from another tenant's import.
	requireSQLState(t, inA(t, "UPDATE people SET import_id = $1 WHERE id = $2", f.b.imported.ID, f.a.person.ID), "23503")
	// Limits the database keeps.
	requireSQLState(t, inA(t, "UPDATE imports SET status = 'lost' WHERE id = $1", f.a.imported.ID), "23514")
	requireSQLState(t, inA(t, "UPDATE imports SET row_count = 10001 WHERE id = $1", f.a.imported.ID), "23514")
}

func TestTenantCannotReadOrWriteAnotherTenantsExports(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	inA := func(t *testing.T, sql string, args ...any) error {
		t.Helper()
		return inUserAndTenant(t, f.a.tenant.ID, f.a.user.ID, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, sql, args...)
			return err
		})
	}
	err := inUserAndTenant(t, f.a.tenant.ID, f.a.user.ID, func(tx pgx.Tx) error {
		if _, err := exportsdb.New(tx).GetExport(ctx, f.b.exported.ID); !errors.Is(err, pgx.ErrNoRows) {
			t.Errorf("tenant A reading tenant B's export: err = %v", err)
		}
		if _, err := exportsdb.New(tx).GetExportFile(ctx, f.b.exported.ID); !errors.Is(err, pgx.ErrNoRows) {
			t.Errorf("tenant A reading tenant B's file: err = %v", err)
		}
		tag, err := tx.Exec(ctx, "UPDATE exports SET status = 'failed', failure = 'error' WHERE tenant_id = $1", f.b.tenant.ID)
		if err == nil && tag.RowsAffected() != 0 {
			t.Errorf("tenant A changed %d of tenant B's exports", tag.RowsAffected())
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	insert := "INSERT INTO exports (tenant_id, status, language, created_by) VALUES ($1, 'preparing', 'en', $2)"
	requireSQLState(t, inA(t, insert, f.b.tenant.ID, f.a.user.ID), insufficientPrivilege)
	requireSQLState(t, inA(t, "UPDATE exports SET tenant_id = $1", f.b.tenant.ID), insufficientPrivilege)
	requireSQLState(t, inA(t, "DELETE FROM exports WHERE tenant_id = $1", f.a.tenant.ID), insufficientPrivilege)
	// An export cannot name another tenant's list.
	requireSQLState(t, inA(t, "UPDATE exports SET list_id = $1 WHERE id = $2", f.b.list.ID, f.a.exported.ID), "23503")
	// Limits the database keeps: only a ready export holds a file, its
	// own in its tenant's folder, and only a failed one a reason.
	requireSQLState(t, inA(t, "UPDATE exports SET file_key = $1 WHERE id = $2", files.ExportKey(f.a.tenant.ID, f.a.exported.ID), f.a.exported.ID), "23514")
	requireSQLState(t, inA(t, "UPDATE exports SET status = 'ready', ready_at = now(), expires_at = now() + interval '1 day', people_count = 0, size_bytes = 1, file_key = $1 WHERE id = $2",
		files.ExportKey(f.b.tenant.ID, f.a.exported.ID), f.a.exported.ID), "23514")
	requireSQLState(t, inA(t, "UPDATE exports SET status = 'ready', ready_at = now(), expires_at = now() + interval '1 day', people_count = 0, size_bytes = 1, file_key = $1 WHERE id = $2",
		files.ImportKey(f.a.tenant.ID, f.a.exported.ID), f.a.exported.ID), "23514")
	requireSQLState(t, inA(t, "UPDATE exports SET status = 'ready' WHERE id = $1", f.a.exported.ID), "23514")
	requireSQLState(t, inA(t, "UPDATE exports SET status = 'failed' WHERE id = $1", f.a.exported.ID), "23514")
	requireSQLState(t, inA(t, "UPDATE exports SET language = 'de' WHERE id = $1", f.a.exported.ID), "23514")
}

func TestPeopleConstraints(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	inA := func(t *testing.T, sql string, args ...any) error {
		t.Helper()
		return inUserAndTenant(t, f.a.tenant.ID, f.a.user.ID, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, sql, args...)
			return err
		})
	}
	const (
		uniqueViolation = "23505"
		checkViolation  = "23514"
	)

	t.Run("one household per address in a tenant", func(t *testing.T) {
		err := inUserAndTenant(t, f.a.tenant.ID, f.a.user.ID, func(tx pgx.Tx) error {
			_, err := contactsdb.New(tx).CreateHousehold(ctx, contactsdb.CreateHouseholdParams{
				Line1: "100 EXAMPLE ST", City: "St Johns", Country: "CA", AddressKey: fixtureAddressKey,
				Region: &[]string{"NL"}[0],
			})
			return err
		})
		if !errors.Is(err, pgx.ErrNoRows) {
			t.Errorf("a second household at the address: err = %v, want no row (the existing one is used)", err)
		}
	})

	t.Run("a field's kind never changes", func(t *testing.T) {
		requireSQLState(t, inA(t, "UPDATE custom_fields SET kind = 'number' WHERE id = $1", f.a.field.ID), insufficientPrivilege)
	})

	t.Run("field labels are unique in a tenant, ignoring case", func(t *testing.T) {
		requireSQLState(t, inA(t, "INSERT INTO custom_fields (tenant_id, label, kind) VALUES ($1, 'WARD', 'text')", f.a.tenant.ID), uniqueViolation)
	})

	t.Run("list names are unique in a tenant, ignoring case", func(t *testing.T) {
		requireSQLState(t, inA(t, "INSERT INTO lists (tenant_id, name) VALUES ($1, 'FRENCH SPEAKERS')", f.a.tenant.ID), uniqueViolation)
		requireSQLState(t, inA(t, "INSERT INTO list_assignments (tenant_id, list_id, user_id) VALUES ($1, $2, $3)",
			f.a.tenant.ID, f.a.list.ID, f.a.user.ID), uniqueViolation)
	})

	t.Run("tag names are unique in a tenant, ignoring case", func(t *testing.T) {
		requireSQLState(t, inA(t, "INSERT INTO tags (tenant_id, name) VALUES ($1, $2)", f.a.tenant.ID, strings.ToUpper(fixtureTagName)), uniqueViolation)
	})

	t.Run("one live row per address, number and tag on a person", func(t *testing.T) {
		requireSQLState(t, inA(t, "INSERT INTO person_emails (tenant_id, person_id, email, ordinal) VALUES ($1, $2, 'ALEX@example.test', 1)",
			f.a.tenant.ID, f.a.person.ID), uniqueViolation)
		requireSQLState(t, inA(t, "INSERT INTO person_phones (tenant_id, person_id, number, kind, ordinal) VALUES ($1, $2, '+17095550142', 'home', 1)",
			f.a.tenant.ID, f.a.person.ID), uniqueViolation)
		requireSQLState(t, inA(t, "INSERT INTO person_tags (tenant_id, person_id, tag_id) VALUES ($1, $2, $3)",
			f.a.tenant.ID, f.a.person.ID, f.a.tag.ID), uniqueViolation)
		// Two rows in the same place in a list.
		requireSQLState(t, inA(t, "INSERT INTO person_emails (tenant_id, person_id, email, ordinal) VALUES ($1, $2, 'other@example.test', 0)",
			f.a.tenant.ID, f.a.person.ID), uniqueViolation)
	})

	t.Run("checks", func(t *testing.T) {
		checks := map[string]struct {
			sql  string
			args []any
		}{
			"a phone number not in E.164 form": {"INSERT INTO person_phones (tenant_id, person_id, number, kind, ordinal) VALUES ($1, $2, '613-555-0199', 'home', 1)",
				[]any{f.a.tenant.ID, f.a.person.ID}},
			"a sixth email address": {"INSERT INTO person_emails (tenant_id, person_id, email, ordinal) VALUES ($1, $2, 'sixth@example.test', 5)",
				[]any{f.a.tenant.ID, f.a.person.ID}},
			"an unknown language":          {"UPDATE people SET language = 'de' WHERE id = $1", []any{f.a.person.ID}},
			"a name with spaces around it": {"UPDATE people SET first_name = ' Alex' WHERE id = $1", []any{f.a.person.ID}},
			"a Canadian address with no province": {"INSERT INTO households (tenant_id, line1, city, country, address_key) VALUES ($1, '1 Example St', 'Ottawa', 'CA', 'k1')",
				[]any{f.a.tenant.ID}},
			"options on a text field": {"INSERT INTO custom_fields (tenant_id, label, kind, options) VALUES ($1, 'Odd', 'text', '{a}')",
				[]any{f.a.tenant.ID}},
			"a choice field with no options": {"INSERT INTO custom_fields (tenant_id, label, kind) VALUES ($1, 'Odd', 'choice')",
				[]any{f.a.tenant.ID}},
			"a live person merged into another": {"UPDATE people SET merged_into = id WHERE id = $1", []any{f.a.person.ID}},
			"a value that is a list":            {"UPDATE person_field_values SET value = '[1]' WHERE field_id = $1", []any{f.a.field.ID}},
			"a Canadian postal code in the wrong form": {"INSERT INTO households (tenant_id, line1, city, region, postal_code, country, address_key) VALUES ($1, '1 Example St', 'Ottawa', 'ON', 'k1a0b1', 'CA', 'k2')",
				[]any{f.a.tenant.ID}},
		}
		for name, check := range checks {
			t.Run(name, func(t *testing.T) {
				requireSQLState(t, inA(t, check.sql, check.args...), checkViolation)
			})
		}
	})
}

func TestApplicationRoleCannotHardDelete(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()

	err := inTenant(t, f.a.tenant.ID, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, "DELETE FROM memberships WHERE id = $1", f.a.membership.ID)
		return err
	})
	requireSQLState(t, err, insufficientPrivilege)

	_, err = db.App.Exec(ctx, "DELETE FROM tenants WHERE id = $1", f.a.tenant.ID)
	requireSQLState(t, err, insufficientPrivilege)

	_, err = db.App.Exec(ctx, "DELETE FROM users WHERE id = $1", f.a.user.ID)
	requireSQLState(t, err, insufficientPrivilege)
}

func TestWithTenantAndWithUser(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()

	settings := func(tx pgx.Tx) (tenant, user string) {
		err := tx.QueryRow(ctx, "SELECT current_setting('app.tenant_id'), current_setting('app.user_id')").Scan(&tenant, &user)
		if err != nil {
			t.Fatal(err)
		}
		return tenant, user
	}

	t.Run("reject a zero ID without running fn", func(t *testing.T) {
		fn := func(pgx.Tx) error {
			t.Error("fn ran without a full context")
			return nil
		}
		if err := database.WithTenant(ctx, db.App, uuid.Nil, f.a.user.ID, fn); !errors.Is(err, database.ErrNoTenant) {
			t.Errorf("WithTenant with no tenant: err = %v, want ErrNoTenant", err)
		}
		if err := database.WithTenant(ctx, db.App, f.a.tenant.ID, uuid.Nil, fn); !errors.Is(err, database.ErrNoUser) {
			t.Errorf("WithTenant with no user: err = %v, want ErrNoUser", err)
		}
		if err := database.WithUser(ctx, db.App, uuid.Nil, fn); !errors.Is(err, database.ErrNoUser) {
			t.Errorf("WithUser with no user: err = %v, want ErrNoUser", err)
		}
	})

	t.Run("WithTenant sets both settings", func(t *testing.T) {
		err := inUserAndTenant(t, f.a.tenant.ID, f.a.user.ID, func(tx pgx.Tx) error {
			tenant, user := settings(tx)
			if tenant != f.a.tenant.ID.String() || user != f.a.user.ID.String() {
				t.Errorf("app.tenant_id = %q, app.user_id = %q", tenant, user)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	})

	t.Run("WithUser sets the user and no tenant", func(t *testing.T) {
		err := inUser(t, f.a.user.ID, func(tx pgx.Tx) error {
			tenant, user := settings(tx)
			if tenant != "" || user != f.a.user.ID.String() {
				t.Errorf("app.tenant_id = %q, app.user_id = %q", tenant, user)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	})

	t.Run("rolls back when fn returns an error", func(t *testing.T) {
		boom := errors.New("boom")
		err := inTenant(t, f.a.tenant.ID, func(tx pgx.Tx) error {
			if _, err := auditdb.New(tx).InsertAuditEvent(ctx, auditEvent(f.a.tenant.ID, f.a.user.ID)); err != nil {
				return err
			}
			return boom
		})
		if !errors.Is(err, boom) {
			t.Fatalf("err = %v, want boom", err)
		}
		if n := countAuditEvents(ctx, t, f.a.tenant.ID); n != 1 {
			t.Errorf("tenant A has %d audit events after a rollback, want 1", n)
		}
	})

	t.Run("commits when fn returns nil", func(t *testing.T) {
		err := inTenant(t, f.a.tenant.ID, func(tx pgx.Tx) error {
			_, err := auditdb.New(tx).InsertAuditEvent(ctx, auditEvent(f.a.tenant.ID, f.a.user.ID))
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		if n := countAuditEvents(ctx, t, f.a.tenant.ID); n != 2 {
			t.Errorf("tenant A has %d audit events after a commit, want 2", n)
		}
	})
}

func countAuditEvents(ctx context.Context, t *testing.T, tenantID uuid.UUID) int {
	t.Helper()
	var n int
	err := database.WithTenant(ctx, db.App, tenantID, uuid.New(), func(tx pgx.Tx) error {
		events, err := auditdb.New(tx).ListAuditEvents(ctx, 100)
		n = len(events)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func TestOpenDoesNotLeakTheURL(t *testing.T) {
	_, err := database.Open(t.Context(), "postgres://writ_app:hunter2@localhost:5432/writ?pool_max_conns=many")
	if err == nil {
		t.Fatal("Open() error = nil, want an error for an invalid URL")
	}
	if strings.Contains(err.Error(), "hunter2") {
		t.Errorf("the error leaks the password: %v", err)
	}
}

// TestPlatformAuditLogIsForAdminsAndAppendOnly checks the admin panel's
// record (decision 0076): only platform administrators read it, they
// write only as themselves, nobody changes it, and the panel's counting
// and naming functions refuse everyone else.
func TestPlatformAuditLogIsForAdminsAndAppendOnly(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	admin := f.a.user.ID
	if _, err := db.Superuser.Exec(ctx, "UPDATE users SET platform_admin = true WHERE id = $1", admin); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = db.Superuser.Exec(context.Background(), "UPDATE users SET platform_admin = false WHERE id = $1", admin)
	})

	insert := func(actor uuid.UUID) error {
		return inUser(t, actor, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, "INSERT INTO platform_audit_log (actor_user_id, action, target_type, target_id, tenant_id) VALUES ($1, 'workspace.billing_set', 'tenant', $2, $2)", actor, f.b.tenant.ID)
			return err
		})
	}
	count := func(user uuid.UUID) int {
		var n int
		if err := inUser(t, user, func(tx pgx.Tx) error {
			return tx.QueryRow(ctx, "SELECT count(*) FROM platform_audit_log WHERE tenant_id = $1", f.b.tenant.ID).Scan(&n)
		}); err != nil {
			t.Fatal(err)
		}
		return n
	}

	t.Run("an administrator records and reads", func(t *testing.T) {
		if err := insert(admin); err != nil {
			t.Fatal(err)
		}
		if n := count(admin); n != 1 {
			t.Fatalf("the administrator sees %d rows, want 1", n)
		}
	})
	t.Run("anyone else neither records nor reads", func(t *testing.T) {
		requireSQLState(t, insert(f.b.user.ID), insufficientPrivilege)
		if n := count(f.b.user.ID); n != 0 {
			t.Fatalf("a user who is not an administrator sees %d rows", n)
		}
	})
	t.Run("an administrator records only as themselves", func(t *testing.T) {
		err := inUser(t, admin, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, "INSERT INTO platform_audit_log (actor_user_id, action, target_type, target_id) VALUES ($1, 'account.locked', 'user', $1)", f.b.user.ID)
			return err
		})
		requireSQLState(t, err, insufficientPrivilege)
	})
	t.Run("a locked administrator neither records nor reads", func(t *testing.T) {
		if _, err := db.Superuser.Exec(ctx, "UPDATE users SET disabled_at = now() WHERE id = $1", admin); err != nil {
			t.Fatal(err)
		}
		defer func() {
			if _, err := db.Superuser.Exec(ctx, "UPDATE users SET disabled_at = NULL WHERE id = $1", admin); err != nil {
				t.Fatal(err)
			}
		}()
		requireSQLState(t, insert(admin), insufficientPrivilege)
		if n := count(admin); n != 0 {
			t.Fatalf("a locked administrator sees %d rows", n)
		}
	})

	for name, sql := range map[string]string{
		"update": "UPDATE platform_audit_log SET reason = 'changed' WHERE tenant_id = $1",
		"delete": "DELETE FROM platform_audit_log WHERE tenant_id = $1",
	} {
		t.Run("an administrator cannot "+name, func(t *testing.T) {
			err := inUser(t, admin, func(tx pgx.Tx) error {
				_, err := tx.Exec(ctx, sql, f.b.tenant.ID)
				return err
			})
			requireSQLState(t, err, insufficientPrivilege)
		})
		t.Run("a superuser cannot "+name, func(t *testing.T) {
			_, err := db.Superuser.Exec(ctx, sql, f.b.tenant.ID)
			requireSQLState(t, err, insufficientPrivilege)
		})
	}
	t.Run("nobody truncates it", func(t *testing.T) {
		_, err := db.Superuser.Exec(ctx, "TRUNCATE platform_audit_log")
		requireSQLState(t, err, insufficientPrivilege)
	})

	queries := map[string][]any{
		"workspace counts": {"SELECT count(*) FROM platform_workspace_counts(now() - interval '7 days', now() + interval '7 days')"},
		"workspace names":  {"SELECT count(*) FROM platform_tenant_names(ARRAY[$1::uuid])", f.b.tenant.ID},
		"account counts":   {"SELECT count(*) FROM platform_account_counts(now() - interval '7 days')"},
		"account names":    {"SELECT count(*) FROM platform_user_names(ARRAY[$1::uuid])", f.b.user.ID},
	}
	for name, q := range queries {
		sql, args := q[0].(string), q[1:]
		t.Run(name+" are for administrators only", func(t *testing.T) {
			var n int
			err := inUser(t, f.b.user.ID, func(tx pgx.Tx) error {
				return tx.QueryRow(ctx, sql, args...).Scan(&n)
			})
			requireSQLState(t, err, insufficientPrivilege)
			if err := inUser(t, admin, func(tx pgx.Tx) error {
				return tx.QueryRow(ctx, sql, args...).Scan(&n)
			}); err != nil {
				t.Fatal(err)
			}
			if n < 1 {
				t.Fatalf("the administrator got %d rows", n)
			}
		})
	}
}

func TestWorkspaceSuspensionIsLockedDown(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	admin := f.a.user.ID
	if _, err := db.Superuser.Exec(ctx, "UPDATE users SET platform_admin = true WHERE id = $1", admin); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		bg := context.Background()
		_, _ = db.Superuser.Exec(bg, "UPDATE users SET platform_admin = false WHERE id = $1", admin)
		_, _ = db.Superuser.Exec(bg, "UPDATE tenants SET suspended_at = NULL WHERE id = $1", f.b.tenant.ID)
	})

	suspend := func(user, tenant uuid.UUID, on bool) (found, changed bool, err error) {
		err = inUser(t, user, func(tx pgx.Tx) error {
			return tx.QueryRow(ctx, "SELECT found, changed FROM set_tenant_suspended($1, $2)", tenant, on).Scan(&found, &changed)
		})
		return found, changed, err
	}

	t.Run("the API role cannot set suspended_at itself", func(t *testing.T) {
		err := inUserAndTenant(t, f.a.tenant.ID, f.a.user.ID, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, "UPDATE tenants SET suspended_at = now() WHERE id = $1", f.a.tenant.ID)
			return err
		})
		requireSQLState(t, err, insufficientPrivilege)
	})

	t.Run("anyone but an administrator is refused", func(t *testing.T) {
		user := f.b.user.ID
		_, _, err := suspend(user, f.a.tenant.ID, true)
		requireSQLState(t, err, insufficientPrivilege)
		for _, q := range []string{
			"SELECT count(*) FROM platform_workspaces(NULL, NULL, NULL, NULL, NULL, 10)",
			"SELECT count(*) FROM platform_workspace('" + f.a.tenant.ID.String() + "')",
			"SELECT platform_people_count('" + f.a.tenant.ID.String() + "')",
			"SELECT mailings FROM platform_mailings_sent('" + f.a.tenant.ID.String() + "', now() - interval '30 days')",
		} {
			err := inUser(t, user, func(tx pgx.Tx) error {
				var n int64
				return tx.QueryRow(ctx, q).Scan(&n)
			})
			requireSQLState(t, err, insufficientPrivilege)
		}
	})

	t.Run("an administrator suspends once, recorded in the workspace", func(t *testing.T) {
		found, changed, err := suspend(admin, f.b.tenant.ID, true)
		if err != nil || !found || !changed {
			t.Fatalf("found=%v changed=%v err=%v", found, changed, err)
		}
		if _, changed, err = suspend(admin, f.b.tenant.ID, true); err != nil || changed {
			t.Fatalf("suspending twice: changed=%v err=%v", changed, err)
		}
		if found, _, err = suspend(admin, uuid.New(), true); err != nil || found {
			t.Fatalf("an unknown workspace: found=%v err=%v", found, err)
		}
		var n int
		if err := db.Superuser.QueryRow(ctx, "SELECT count(*) FROM audit_log WHERE tenant_id = $1 AND action = 'tenant.suspended' AND actor_user_id = $2",
			f.b.tenant.ID, admin).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n != 1 {
			t.Errorf("audit events = %d, want 1", n)
		}
	})

	t.Run("an administrator sees facts and counts, and the tenant setting is put back", func(t *testing.T) {
		var wantPeople int64
		if err := db.Superuser.QueryRow(ctx, "SELECT count(*) FROM people WHERE tenant_id = $1 AND deleted_at IS NULL", f.b.tenant.ID).Scan(&wantPeople); err != nil {
			t.Fatal(err)
		}
		err := inUser(t, admin, func(tx pgx.Tx) error {
			var suspended bool
			var staff int64
			if err := tx.QueryRow(ctx, "SELECT suspended_at IS NOT NULL, staff FROM platform_workspace($1)", f.b.tenant.ID).Scan(&suspended, &staff); err != nil {
				return err
			}
			if !suspended || staff != 1 {
				t.Errorf("suspended=%v staff=%d", suspended, staff)
			}
			var people int64
			if err := tx.QueryRow(ctx, "SELECT platform_people_count($1)", f.b.tenant.ID).Scan(&people); err != nil {
				return err
			}
			if people != wantPeople {
				t.Errorf("people = %d, want %d", people, wantPeople)
			}
			var listed int
			if err := tx.QueryRow(ctx, "SELECT count(*) FROM platform_workspaces(NULL, NULL, NULL, true, NULL, 100) WHERE id = $1", f.b.tenant.ID).Scan(&listed); err != nil {
				return err
			}
			if listed != 1 {
				t.Errorf("the suspended filter listed it %d times", listed)
			}
			var tenant string
			if err := tx.QueryRow(ctx, "SELECT coalesce(current_setting('app.tenant_id', true), '')").Scan(&tenant); err != nil {
				return err
			}
			if tenant != "" {
				t.Errorf("app.tenant_id = %q after the calls, want it put back", tenant)
			}
			// Nothing else of the workspace is readable as the caller.
			var leaked int
			if err := tx.QueryRow(ctx, "SELECT count(*) FROM people WHERE tenant_id = $1", f.b.tenant.ID).Scan(&leaked); err != nil {
				return err
			}
			if leaked != 0 {
				t.Errorf("the administrator reads %d of the workspace's people directly", leaked)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	})
}

func TestAccountAdminIsLockedDown(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	admin := f.a.user.ID
	other := provisionUser(t).ID
	if _, err := db.Superuser.Exec(ctx, "UPDATE users SET platform_admin = true WHERE id = ANY($1)", []uuid.UUID{admin, other}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = db.Superuser.Exec(context.Background(), "UPDATE users SET platform_admin = false WHERE id = ANY($1)", []uuid.UUID{admin, other})
	})
	target := provisionUser(t)

	locked := func(user, account uuid.UUID, on bool, reason string) (found, changed bool, err error) {
		err = inUser(t, user, func(tx pgx.Tx) error {
			return tx.QueryRow(ctx, "SELECT found, changed FROM set_account_locked($1, $2, $3)", account, on, reason).Scan(&found, &changed)
		})
		return found, changed, err
	}
	closeAs := func(user, account uuid.UUID, reason string) (result string, err error) {
		err = inUser(t, user, func(tx pgx.Tx) error {
			return tx.QueryRow(ctx, "SELECT close_account($1, $2)", account, reason).Scan(&result)
		})
		return result, err
	}
	events := func(account uuid.UUID, kind string) int {
		var n int
		if err := db.Superuser.QueryRow(ctx, "SELECT count(*) FROM security_events WHERE user_id = $1 AND event_type = $2", account, kind).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}

	t.Run("the API role cannot set closed_at itself", func(t *testing.T) {
		err := inUser(t, target.ID, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, "UPDATE users SET closed_at = now() WHERE id = $1", target.ID)
			return err
		})
		requireSQLState(t, err, insufficientPrivilege)
	})

	t.Run("anyone but an administrator is refused", func(t *testing.T) {
		user := f.b.user.ID
		_, _, err := locked(user, target.ID, true, "ticket 1")
		requireSQLState(t, err, insufficientPrivilege)
		_, err = closeAs(user, target.ID, "ticket 1")
		requireSQLState(t, err, insufficientPrivilege)
		id := "'" + target.ID.String() + "'"
		for _, q := range []string{
			"SELECT count(*) FROM platform_accounts(NULL, NULL, NULL, NULL, NULL, 10)",
			"SELECT count(*) FROM platform_account(" + id + ")",
			"SELECT count(*) FROM platform_account_workspaces(" + id + ")",
			"SELECT count(*) FROM platform_account_events(" + id + ", 10)",
			"SELECT count(*) FROM platform_account_terms(" + id + ")",
			"SELECT count(*) FROM platform_account_creations(" + id + ")",
		} {
			err := inUser(t, user, func(tx pgx.Tx) error {
				var n int64
				return tx.QueryRow(ctx, q).Scan(&n)
			})
			requireSQLState(t, err, insufficientPrivilege)
		}
	})

	t.Run("an administrator reads accounts and their workspaces, and the user setting is put back", func(t *testing.T) {
		err := inUser(t, admin, func(tx pgx.Tx) error {
			var n, workspaces int64
			if err := tx.QueryRow(ctx, "SELECT count(*), max(workspaces) FROM platform_accounts($1, 'active', false, true, NULL, 10)", *target.Email).Scan(&n, &workspaces); err != nil {
				return err
			}
			if n != 1 || workspaces != 0 {
				t.Errorf("listed %d with %d workspaces, want 1 with 0", n, workspaces)
			}
			var tenant uuid.UUID
			if err := tx.QueryRow(ctx, "SELECT tenant_id FROM platform_account_workspaces($1)", f.b.user.ID).Scan(&tenant); err != nil {
				return err
			}
			if tenant != f.b.tenant.ID {
				t.Errorf("workspace = %v, want %v", tenant, f.b.tenant.ID)
			}
			var provisioned int
			if err := tx.QueryRow(ctx, "SELECT count(*) FROM platform_account_events($1, 10) WHERE event_type = 'user.provisioned'", target.ID).Scan(&provisioned); err != nil {
				return err
			}
			if provisioned != 1 {
				t.Errorf("user.provisioned events = %d, want 1", provisioned)
			}
			var user string
			if err := tx.QueryRow(ctx, "SELECT current_setting('app.user_id')").Scan(&user); err != nil {
				return err
			}
			if user != admin.String() {
				t.Errorf("app.user_id = %q after the calls, want the caller", user)
			}
			// Nothing else of the account is readable as the caller.
			var leaked int
			if err := tx.QueryRow(ctx, "SELECT count(*) FROM security_events WHERE user_id = $1", target.ID).Scan(&leaked); err != nil {
				return err
			}
			if leaked != 0 {
				t.Errorf("the administrator reads %d of the account's events directly", leaked)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	})

	t.Run("an administrator locks and unlocks by id, recorded as the account's", func(t *testing.T) {
		_, _, err := locked(admin, target.ID, true, " ")
		requireSQLState(t, err, "23514")
		_, _, err = locked(admin, admin, true, "ticket 2")
		requireSQLState(t, err, "WRT01")
		if found, changed, err := locked(admin, target.ID, true, "ticket 2"); err != nil || !found || !changed {
			t.Fatalf("locking: found=%v changed=%v err=%v", found, changed, err)
		}
		if _, changed, err := locked(admin, target.ID, true, "ticket 2"); err != nil || changed {
			t.Fatalf("locking twice: changed=%v err=%v", changed, err)
		}
		if found, _, err := locked(admin, uuid.New(), true, "ticket 2"); err != nil || found {
			t.Fatalf("an unknown account: found=%v err=%v", found, err)
		}
		var by string
		if err := db.Superuser.QueryRow(ctx, "SELECT metadata->>'by' FROM security_events WHERE user_id = $1 AND event_type = 'account.disabled'", target.ID).Scan(&by); err != nil {
			t.Fatal(err)
		}
		if by != admin.String() {
			t.Errorf("locked by %q, want the administrator", by)
		}
		if _, changed, err := locked(admin, target.ID, false, "ticket 3"); err != nil || !changed {
			t.Fatalf("unlocking: changed=%v err=%v", changed, err)
		}
	})

	t.Run("closing waits for no workspace and spares administrators", func(t *testing.T) {
		if r, err := closeAs(admin, f.b.user.ID, "ticket 4"); err != nil || r != "on_a_workspace" {
			t.Fatalf("on a workspace: %q, %v", r, err)
		}
		if r, err := closeAs(admin, other, "ticket 4"); err != nil || r != "platform_admin" {
			t.Fatalf("an administrator: %q, %v", r, err)
		}
		if r, err := closeAs(admin, uuid.New(), "ticket 4"); err != nil || r != "not_found" {
			t.Fatalf("unknown: %q, %v", r, err)
		}
		_, err := closeAs(admin, admin, "ticket 4")
		requireSQLState(t, err, "WRT01")
		_, err = closeAs(admin, target.ID, "")
		requireSQLState(t, err, "23514")
	})

	t.Run("closing blanks the account, locks it and records it once", func(t *testing.T) {
		if r, err := closeAs(admin, target.ID, "ticket 5"); err != nil || r != "closed" {
			t.Fatalf("closing: %q, %v", r, err)
		}
		var email *string
		var name string
		var closed, disabled bool
		if err := db.Superuser.QueryRow(ctx, "SELECT email, display_name, closed_at IS NOT NULL, disabled_at IS NOT NULL FROM users WHERE id = $1", target.ID).
			Scan(&email, &name, &closed, &disabled); err != nil {
			t.Fatal(err)
		}
		if email != nil || name != "" || !closed || !disabled {
			t.Errorf("after closing: email=%v name=%q closed=%v disabled=%v", email, name, closed, disabled)
		}
		if n := events(target.ID, "account.closed"); n != 1 {
			t.Errorf("account.closed events = %d, want 1", n)
		}
		if n := events(target.ID, "account.disabled"); n != 2 {
			t.Errorf("account.disabled events = %d, want 2 (locked, then closed)", n)
		}
		if r, err := closeAs(admin, target.ID, "ticket 5"); err != nil || r != "already_closed" {
			t.Fatalf("closing twice: %q, %v", r, err)
		}
		if _, changed, err := locked(admin, target.ID, false, "ticket 6"); err != nil || changed {
			t.Fatalf("unlocking a closed account: changed=%v err=%v", changed, err)
		}
		var listed int
		err := inUser(t, admin, func(tx pgx.Tx) error {
			return tx.QueryRow(ctx, "SELECT count(*) FROM platform_accounts(NULL, 'closed', NULL, NULL, NULL, 100) WHERE id = $1", target.ID).Scan(&listed)
		})
		if err != nil || listed != 1 {
			t.Fatalf("the closed filter listed it %d times: %v", listed, err)
		}
	})
}
