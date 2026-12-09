package forms

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/audit"
	"github.com/Writ-HQ/writ/api/internal/contacts"
	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/events"
	"github.com/Writ-HQ/writ/api/internal/forms/formsdb"
	"github.com/Writ-HQ/writ/api/internal/messaging"
)

// This file is the public side: the form's page, asking to join, and
// following the link. No one is signed in. Each request finds the tenant
// from the key or token alone, through a database function (migration
// 00025), and then works inside that tenant as Writ itself
// (database.WithSystem).

// Organisation is who is asking for consent, as the page must say.
type Organisation struct {
	Name          string
	PostalAddress string
	Email         string
}

// PublicForm is what a form's page shows.
type PublicForm struct {
	Key          string
	EN, FR       Content
	AskPhone     bool
	Picture      *Picture
	Organisation Organisation
}

// Request is what someone typed into a form.
type Request struct {
	FirstName, LastName, Email, Phone string
	// Language is the page's, "en" or "fr".
	Language string
	// Consent is the box agreeing to get email, which must be ticked.
	Consent bool
	// Website is a field people do not see; programs filling in forms
	// do, and their request is dropped.
	Website string
}

// Confirmation is what a confirmation link's page shows. It never says
// who the person is.
type Confirmation struct {
	OrganisationName string
	Title            string
	// Thanks is the form's thank-you message in the person's language;
	// "" for the usual words.
	Thanks    string
	Language  string
	Confirmed bool
}

// LinkLifetime is how long a confirmation link works.
const LinkLifetime = 7 * 24 * time.Hour

// PublicForm returns an open form by its key.
func (s *Service) PublicForm(ctx context.Context, key string) (PublicForm, error) {
	var out PublicForm
	err := s.inForm(ctx, key, func(_ pgx.Tx, form formsdb.SignupForm, settings messaging.Settings) error {
		out = PublicForm{
			Key: form.PublicKey, EN: Content{Title: form.TitleEn, Intro: form.IntroEn, PictureAlt: form.PictureAltEn},
			FR: Content{Title: form.TitleFr, Intro: form.IntroFr, PictureAlt: form.PictureAltFr}, AskPhone: form.AskPhone,
			Picture:      pictureOf(form),
			Organisation: Organisation{Name: settings.FromName, PostalAddress: settings.PostalAddress, Email: settings.ReplyTo},
		}
		return nil
	})
	return out, wrap("reading a public form", err)
}

// SignUp records a request to join and sends the link to confirm it. It
// says nothing about whether the address is known. A second request from
// the same address through the same form within a day sends nothing more,
// so a form cannot be used to flood someone's inbox.
func (s *Service) SignUp(ctx context.Context, key string, r Request) error {
	if !s.mailOn {
		return ErrMailOff
	}
	if r.Language != "en" && r.Language != "fr" {
		return invalid("language", "language must be en or fr.")
	}
	if !r.Consent {
		return invalid("consent", "consent must be true: the person agrees to get email.")
	}
	r.Phone = strings.TrimSpace(r.Phone)
	// Checked before the form is found, so that a bad request is told so
	// whatever the key.
	person, err := contacts.CheckSignup(r.FirstName, r.LastName, r.Email, r.Phone, contacts.Language(r.Language))
	if err != nil {
		return wrap("checking a signup", err)
	}
	if r.Website != "" {
		return nil
	}
	first, last := person.Names()
	email := person.Emails()[0]
	err = s.inForm(ctx, key, func(tx pgx.Tx, form formsdb.SignupForm, _ messaging.Settings) error {
		q := formsdb.New(tx)
		asked, err := q.RecentlyAsked(ctx, formsdb.RecentlyAskedParams{FormID: form.ID, Email: email})
		if err != nil || asked {
			return err
		}
		var phone *string
		if form.AskPhone && len(person.Phones()) > 0 {
			phone = &person.Phones()[0].Number
		}
		sub, err := q.CreateSubmission(ctx, formsdb.CreateSubmissionParams{
			FormID: form.ID, Language: r.Language, FirstName: &first, LastName: &last, Email: &email, Phone: phone,
		})
		if err != nil {
			return err
		}
		_, err = s.inserter.InsertTx(ctx, tx, LinkArgs{TenantID: form.TenantID, SubmissionID: sub.ID}, nil)
		return err
	})
	return wrap("signing up", err)
}

// inForm finds an open form by key and runs fn inside its tenant.
func (s *Service) inForm(ctx context.Context, key string, fn func(pgx.Tx, formsdb.SignupForm, messaging.Settings) error) error {
	var found formsdb.FindFormRow
	err := database.WithSystem(ctx, s.db, uuid.Nil, func(tx pgx.Tx) error {
		var err error
		found, err = formsdb.New(tx).FindForm(ctx, key)
		return notFoundIfNoRows(err)
	})
	if err != nil {
		return err
	}
	return database.WithSystem(ctx, s.db, found.TenantID, func(tx pgx.Tx) error {
		form, err := formsdb.New(tx).GetForm(ctx, found.FormID)
		if err != nil {
			return notFoundIfNoRows(err)
		}
		if Status(form.Status) != StatusOpen {
			return ErrNotFound
		}
		settings, err := messaging.SettingsFor(ctx, tx)
		if err != nil {
			return err
		}
		if settings == nil {
			return ErrNotFound
		}
		return fn(tx, form, *settings)
	})
}

// LookUpConfirmation says what a confirmation link is for, without
// changing anything. A link unknown or expired is ErrNotFound.
func (s *Service) LookUpConfirmation(ctx context.Context, token string) (Confirmation, error) {
	return s.confirm(ctx, token, false)
}

// Confirm follows a confirmation link: the person is added or found, their
// consent to email recorded and the form's tags given. Following it again
// changes nothing.
func (s *Service) Confirm(ctx context.Context, token string) (Confirmation, error) {
	return s.confirm(ctx, token, true)
}

func (s *Service) confirm(ctx context.Context, token string, apply bool) (Confirmation, error) {
	hash := tokenHash(token)
	if hash == nil {
		return Confirmation{}, ErrNotFound
	}
	var found formsdb.FindSubmissionRow
	err := database.WithSystem(ctx, s.db, uuid.Nil, func(tx pgx.Tx) error {
		var err error
		found, err = formsdb.New(tx).FindSubmission(ctx, hash)
		return notFoundIfNoRows(err)
	})
	if err != nil {
		return Confirmation{}, wrap("finding a confirmation link", err)
	}
	var out Confirmation
	err = database.WithSystem(ctx, s.db, found.TenantID, func(tx pgx.Tx) error {
		q := formsdb.New(tx)
		sub, err := q.GetSubmissionForUpdate(ctx, found.SubmissionID)
		if err != nil {
			return notFoundIfNoRows(err)
		}
		confirmed := sub.Status == "confirmed"
		if !confirmed && !sub.ExpiresAt.After(time.Now()) {
			return ErrNotFound
		}
		form, err := q.GetAnyForm(ctx, sub.FormID)
		if err != nil {
			return err
		}
		settings, err := messaging.SettingsFor(ctx, tx)
		if err != nil {
			return err
		}
		if settings == nil {
			return ErrNotFound
		}
		out = Confirmation{OrganisationName: settings.FromName, Title: form.TitleEn, Thanks: form.ThanksEn, Language: sub.Language, Confirmed: confirmed}
		if sub.Language == "fr" {
			out.Title, out.Thanks = form.TitleFr, form.ThanksFr
		}
		if !apply || confirmed {
			return nil
		}
		person, err := contacts.CheckSignup(deref(sub.FirstName), deref(sub.LastName), deref(sub.Email), deref(sub.Phone),
			contacts.Language(sub.Language))
		if err != nil {
			return err
		}
		personID, added, err := contacts.AddFromSignup(ctx, tx, contacts.Signup{
			Person: person, Note: "Signup form: " + form.Name, TagIDs: form.TagIds, At: time.Now(),
		})
		if err != nil {
			return err
		}
		if err := q.Confirm(ctx, formsdb.ConfirmParams{ID: sub.ID, PersonID: uuid.NullUUID{UUID: personID, Valid: true}}); err != nil {
			return err
		}
		out.Confirmed = true
		if err := messaging.QueueWelcome(ctx, tx, s.inserter, found.TenantID, personID, sub.ID); err != nil {
			return err
		}
		if added {
			if err := events.Publish(ctx, s.events, tx, events.About(events.PersonCreated, personID)); err != nil {
				return err
			}
		}
		if err := events.Publish(ctx, s.events, tx, events.Event{
			Type: events.SignupConfirmed, PersonID: personID, Data: map[string]string{"signup_form_id": form.ID.String()},
		}); err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.Event{
			TenantID: found.TenantID, Action: "signup.confirmed", EntityType: "person", EntityID: personID,
			Metadata: map[string]any{"form_id": form.ID, "added": added},
		})
	})
	return out, wrap("confirming a signup", err)
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// newToken returns a confirmation token and the hash that is kept.
func newToken() (string, []byte, error) {
	var raw [32]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", nil, err
	}
	sum := sha256.Sum256(raw[:])
	return base64.RawURLEncoding.EncodeToString(raw[:]), sum[:], nil
}

// tokenHash returns the hash of a token from a link, or nil if it is not
// one Writ could have made.
func tokenHash(token string) []byte {
	raw, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil || len(raw) != 32 {
		return nil
	}
	sum := sha256.Sum256(raw)
	return sum[:]
}

var errNoMailer = errors.New("forms: this worker has no mail provider (MAIL_FROM)")
