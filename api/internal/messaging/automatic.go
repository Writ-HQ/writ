package messaging

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/audit"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/contacts"
	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/jobs"
	"github.com/Writ-HQ/writ/api/internal/messaging/messagingdb"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

// Automatic messages are what Writ sends by itself once a switch is on
// (decision 0051): a welcome when someone confirms a signup form, a
// birthday email, and a reminder to whoever is assigned a case that has
// gone quiet; and, for the nonprofit pack, a reminder to a member whose
// membership is ending (decision 0062). Every switch starts off. Owners and admins turn them on and
// write their text (mail_settings.manage).

// AutomaticKind names a switch.
type AutomaticKind string

// The switches.
const (
	AutomaticWelcome   AutomaticKind = "welcome"
	AutomaticBirthday  AutomaticKind = "birthday"
	AutomaticCaseQuiet AutomaticKind = "case_quiet"
	// AutomaticMembershipEnding emails a member 30 days before their
	// membership's last day and on the day.
	AutomaticMembershipEnding AutomaticKind = "membership_ending"
)

// AutomaticKinds are every switch, in the order the settings page shows
// them.
var AutomaticKinds = []AutomaticKind{AutomaticWelcome, AutomaticBirthday, AutomaticCaseQuiet, AutomaticMembershipEnding}

// inPack says whether a tenant of the kind has the switch: the membership
// reminder is the nonprofit pack's.
func (k AutomaticKind) inPack(kind tenants.Kind) bool {
	return k != AutomaticMembershipEnding || kind.Has(tenants.PackNonprofit)
}

// writesOwnText says whether the tenant writes the switch's message. The
// case reminder's words are Writ's.
func (k AutomaticKind) writesOwnText() bool { return k != AutomaticCaseQuiet }

func (k AutomaticKind) valid() bool {
	for _, kind := range AutomaticKinds {
		if k == kind {
			return true
		}
	}
	return false
}

// MaxAutomaticBodyRunes bounds an automatic message's text.
const MaxAutomaticBodyRunes = 20000

// FirstNameField is replaced, in an automatic message's subject and text,
// by the person's first name, or by nothing when it is not known.
const FirstNameField = "{first_name}"

// MembershipField and EndDateField are replaced, in the membership
// reminder, by the membership type's name and its last day, written in
// the message's language.
const (
	MembershipField = "{membership}"
	EndDateField    = "{end_date}"
)

// AutomaticMessage is a switch and what it sends.
type AutomaticMessage struct {
	Kind    AutomaticKind
	Enabled bool
	// EN and FR are the message's text in each language, nil when it is
	// not written in that language. Always nil for the case reminder.
	EN, FR *Content
	// BirthdayFieldID is the date field that holds birthdays, for the
	// birthday switch.
	BirthdayFieldID *uuid.UUID
	// SentLast30Days counts the messages the switch sent in 30 days.
	SentLast30Days int
	// UpdatedAt is nil for a switch never saved.
	UpdatedAt *time.Time
}

// AutomaticInput replaces a switch's settings whole.
type AutomaticInput struct {
	Enabled         bool
	EN, FR          *Content
	BirthdayFieldID *uuid.UUID
}

// ListAutomaticMessages returns every switch, those never saved as off.
func (s *Service) ListAutomaticMessages(ctx context.Context, user auth.User, m tenants.Membership) ([]AutomaticMessage, error) {
	if err := allowed(m, tenants.MailSettingsManage); err != nil {
		return nil, err
	}
	var out []AutomaticMessage
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := messagingdb.New(tx)
		rows, err := q.ListAutomaticMessages(ctx)
		if err != nil {
			return err
		}
		counts, err := q.CountAutomaticSends(ctx, ptr(time.Now().Add(-30*24*time.Hour)))
		if err != nil {
			return err
		}
		saved := make(map[AutomaticKind]messagingdb.AutomaticMessage, len(rows))
		for _, r := range rows {
			saved[AutomaticKind(r.Kind)] = r
		}
		sent := make(map[AutomaticKind]int, len(counts))
		for _, c := range counts {
			sent[AutomaticKind(c.Kind)] = int(c.Sent)
		}
		out = make([]AutomaticMessage, 0, len(AutomaticKinds))
		for _, kind := range AutomaticKinds {
			if !kind.inPack(m.Tenant.Kind) {
				continue
			}
			a := AutomaticMessage{Kind: kind}
			if r, ok := saved[kind]; ok {
				a = toAutomatic(r)
			}
			a.SentLast30Days = sent[kind]
			out = append(out, a)
		}
		return nil
	})
	return out, wrap("listing automatic messages", err)
}

// PutAutomaticMessage saves a switch. Turning on a switch that emails
// people needs the tenant's mail settings and a message in at least one
// language; the birthday switch also needs a live date field.
func (s *Service) PutAutomaticMessage(ctx context.Context, user auth.User, m tenants.Membership, kind AutomaticKind, in AutomaticInput) (AutomaticMessage, error) {
	if err := allowed(m, tenants.MailSettingsManage); err != nil {
		return AutomaticMessage{}, err
	}
	if !kind.valid() || !kind.inPack(m.Tenant.Kind) {
		return AutomaticMessage{}, ErrNotFound
	}
	if err := validAutomatic(kind, &in); err != nil {
		return AutomaticMessage{}, err
	}
	if in.Enabled && !s.mailOn {
		return AutomaticMessage{}, ErrMailOff
	}
	var out AutomaticMessage
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		if in.Enabled && kind.writesOwnText() {
			settings, err := SettingsFor(ctx, tx)
			if err != nil {
				return err
			}
			if settings == nil {
				return ErrNoSettings
			}
		}
		if in.BirthdayFieldID != nil {
			defs, err := contacts.FieldDefs(ctx, tx, []uuid.UUID{*in.BirthdayFieldID})
			if err != nil {
				return err
			}
			if def, ok := defs[*in.BirthdayFieldID]; !ok || def.Kind != contacts.FieldDate {
				return invalid("birthday_field_id", "birthday_field_id is not one of this tenant's date fields.")
			}
		}
		params := messagingdb.PutAutomaticMessageParams{
			Kind: string(kind), Enabled: in.Enabled, BirthdayFieldID: nullID(in.BirthdayFieldID),
			UpdatedBy: uuid.NullUUID{UUID: user.ID, Valid: true},
		}
		if in.EN != nil {
			params.SubjectEn, params.BodyEn = &in.EN.Subject, &in.EN.Body
		}
		if in.FR != nil {
			params.SubjectFr, params.BodyFr = &in.FR.Subject, &in.FR.Body
		}
		row, err := messagingdb.New(tx).PutAutomaticMessage(ctx, params)
		if err != nil {
			return err
		}
		out = toAutomatic(row)
		return audit.Record(ctx, tx, audit.Event{
			TenantID: m.Tenant.ID, ActorUserID: user.ID, Action: "automatic_message.updated",
			EntityType: "automatic_message", EntityID: row.ID,
			Metadata: map[string]any{"kind": string(kind), "enabled": in.Enabled},
		})
	})
	return out, wrap("saving an automatic message", err)
}

func validAutomatic(kind AutomaticKind, in *AutomaticInput) error {
	if !kind.writesOwnText() {
		if in.EN != nil || in.FR != nil {
			return invalid("en", "The case reminder's words are Writ's: send neither en nor fr.")
		}
		if in.BirthdayFieldID != nil {
			return invalid("birthday_field_id", "birthday_field_id is only for the birthday switch.")
		}
		return nil
	}
	for field, c := range map[string]*Content{"en": in.EN, "fr": in.FR} {
		if c == nil {
			continue
		}
		c.Subject = strings.TrimSpace(c.Subject)
		c.Body = strings.TrimSpace(normalise(c.Body))
		if c.Subject == "" || utf8.RuneCountInString(c.Subject) > MaxSubjectRunes || hasControl(c.Subject) {
			return invalid(field+".subject", field+".subject must be 1 to 200 characters on one line.")
		}
		if c.Body == "" || utf8.RuneCountInString(c.Body) > MaxAutomaticBodyRunes {
			return invalid(field+".body", field+".body must be 1 to 20000 characters.")
		}
	}
	if in.Enabled && in.EN == nil && in.FR == nil {
		return invalid("en", "Write the message in English, French or both before turning it on.")
	}
	if kind != AutomaticBirthday && in.BirthdayFieldID != nil {
		return invalid("birthday_field_id", "birthday_field_id is only for the birthday switch.")
	}
	if kind == AutomaticBirthday && in.Enabled && in.BirthdayFieldID == nil {
		return invalid("birthday_field_id", "Choose the date field that holds birthdays before turning this on.")
	}
	return nil
}

func toAutomatic(r messagingdb.AutomaticMessage) AutomaticMessage {
	a := AutomaticMessage{Kind: AutomaticKind(r.Kind), Enabled: r.Enabled, UpdatedAt: &r.UpdatedAt}
	if r.SubjectEn != nil && r.BodyEn != nil {
		a.EN = &Content{Subject: *r.SubjectEn, Body: *r.BodyEn}
	}
	if r.SubjectFr != nil && r.BodyFr != nil {
		a.FR = &Content{Subject: *r.SubjectFr, Body: *r.BodyFr}
	}
	if r.BirthdayFieldID.Valid {
		a.BirthdayFieldID = &r.BirthdayFieldID.UUID
	}
	return a
}

func nullID(id *uuid.UUID) uuid.NullUUID {
	if id == nil {
		return uuid.NullUUID{}
	}
	return uuid.NullUUID{UUID: *id, Valid: true}
}

// QueueWelcome enqueues the welcome for someone who has just confirmed a
// signup form, inside the confirmation's own transaction for the tenant,
// when the welcome switch is on. submissionID is what makes it once.
func QueueWelcome(ctx context.Context, tx pgx.Tx, inserter jobs.Inserter, tenantID, personID, submissionID uuid.UUID) error {
	row, err := messagingdb.New(tx).GetAutomaticMessage(ctx, string(AutomaticWelcome))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return wrap("reading the welcome switch", err)
	}
	if !row.Enabled {
		return nil
	}
	_, err = inserter.InsertTx(ctx, tx, WelcomeArgs{TenantID: tenantID, PersonID: personID, SubmissionID: submissionID}, nil)
	return wrap("queueing a welcome", err)
}
