package shifts

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/audit"
	"github.com/Writ-HQ/writ/api/internal/contacts"
	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/events"
	"github.com/Writ-HQ/writ/api/internal/messaging"
	"github.com/Writ-HQ/writ/api/internal/shifts/shiftsdb"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

// This file is the public side: a shift's page, asking for a place, and
// following the link. No one is signed in. Each request finds the tenant
// from the key or token alone, through a database function (migration
// 00069), and then works inside that tenant as Writ itself
// (database.WithSystem).

// Organisation is who is asking, as the page must say.
type Organisation struct {
	Name          string
	PostalAddress string
	Email         string
}

// PublicShift is what a shift's page shows.
type PublicShift struct {
	Key                          string
	TitleEN, TitleFR             *string
	DescriptionEN, DescriptionFR string
	Place                        string
	StartsAt, EndsAt             time.Time
	TimeZone                     string
	PlacesLeft                   int
	Organisation                 Organisation
}

// Request is what someone typed into a shift's page.
type Request struct {
	FirstName, LastName, Email string
	// Language is the page's, "en" or "fr".
	Language string
	// KeepInformed is the box agreeing to get the workspace's email.
	KeepInformed bool
	// Website is a field people do not see; programs filling in pages
	// do, and their request is dropped.
	Website string
}

// Confirmation is what a confirmation link's page shows. It never says
// who the person is.
type Confirmation struct {
	OrganisationName string
	Title            string
	Place            string
	StartsAt, EndsAt time.Time
	TimeZone         string
	Language         string
	Confirmed        bool
}

// PublicShift returns a public shift not yet over by its key.
func (s *Service) PublicShift(ctx context.Context, key string) (PublicShift, error) {
	var out PublicShift
	err := s.inShift(ctx, key, false, func(_ pgx.Tx, _ uuid.UUID, row shiftsdb.GetShiftRow, settings messaging.Settings, zone string) error {
		out = PublicShift{
			Key: key, TitleEN: row.TitleEn, TitleFR: row.TitleFr, DescriptionEN: row.DescriptionEn, DescriptionFR: row.DescriptionFr,
			Place: row.Place, StartsAt: row.StartsAt, EndsAt: row.EndsAt, TimeZone: zone, PlacesLeft: max(int(row.Spots-row.Taken), 0),
			Organisation: Organisation{Name: settings.FromName, PostalAddress: settings.PostalAddress, Email: settings.ReplyTo},
		}
		return nil
	})
	return out, wrap("reading a public shift", err)
}

// SignUp asks for a place on a shift: the place is held for 24 hours and
// the link to confirm it is sent. It says nothing about whether the
// address is known. A second request from the same address for the same
// shift within a day sends nothing more, so a page cannot be used to
// flood someone's inbox.
func (s *Service) SignUp(ctx context.Context, key string, r Request) error {
	if !s.mailOn {
		return ErrMailOff
	}
	if r.Language != "en" && r.Language != "fr" {
		return invalid("language", "language must be en or fr.")
	}
	person, err := contacts.CheckSignup(r.FirstName, r.LastName, r.Email, "", contacts.Language(r.Language))
	if err != nil {
		return wrapContacts("checking a request for a place", err)
	}
	if r.Website != "" {
		return nil
	}
	first, last := person.Names()
	email := person.Emails()[0]
	err = s.inShift(ctx, key, true, func(tx pgx.Tx, tenantID uuid.UUID, shift shiftsdb.GetShiftRow, _ messaging.Settings, _ string) error {
		if !shift.StartsAt.After(s.now()) {
			return conflict("The shift has started.")
		}
		q := shiftsdb.New(tx)
		asked, err := q.RecentlyHeld(ctx, shiftsdb.RecentlyHeldParams{ShiftID: shift.ID, Email: email})
		if err != nil || asked {
			return err
		}
		if shift.Taken >= shift.Spots {
			return ErrFull
		}
		hold, err := q.CreateHold(ctx, shiftsdb.CreateHoldParams{
			ShiftID: shift.ID, Language: &r.Language, FirstName: &first, LastName: &last, Email: &email, KeepInformed: r.KeepInformed,
		})
		if err != nil {
			return err
		}
		_, err = s.inserter.InsertTx(ctx, tx, LinkArgs{TenantID: tenantID, SignupID: hold.ID}, nil)
		return err
	})
	return wrap("asking for a place", err)
}

// inShift finds a public shift not yet over by key, in a workspace with
// the nonprofit pack and mail settings, and runs fn inside its tenant with
// the tenant, the shift, the settings and the tenant's time zone; lock
// locks the shift for the transaction.
func (s *Service) inShift(ctx context.Context, key string, lock bool, fn func(pgx.Tx, uuid.UUID, shiftsdb.GetShiftRow, messaging.Settings, string) error) error {
	var found shiftsdb.FindPublicShiftRow
	err := database.WithSystem(ctx, s.db, uuid.Nil, func(tx pgx.Tx) error {
		var err error
		found, err = shiftsdb.New(tx).FindPublicShift(ctx, key)
		return notFoundIfNoRows(err)
	})
	if err != nil {
		return err
	}
	return database.WithSystem(ctx, s.db, found.TenantID, func(tx pgx.Tx) error {
		kind, err := tenants.KindOf(ctx, tx)
		if err != nil {
			return err
		}
		if !kind.Has(tenants.PackNonprofit) {
			return ErrNotFound
		}
		q := shiftsdb.New(tx)
		if lock {
			if _, err := q.GetShiftForUpdate(ctx, found.ShiftID); err != nil {
				return notFoundIfNoRows(err)
			}
		}
		row, err := q.GetShift(ctx, found.ShiftID)
		if err != nil {
			return notFoundIfNoRows(err)
		}
		if !row.Public || !row.EndsAt.After(s.now()) {
			return ErrNotFound
		}
		settings, err := messaging.SettingsFor(ctx, tx)
		if err != nil {
			return err
		}
		if settings == nil {
			return ErrNotFound
		}
		loc, err := tenants.LocationOf(ctx, tx)
		if err != nil {
			return err
		}
		return fn(tx, found.TenantID, row, *settings, loc.String())
	})
}

// LookUpConfirmation says what a confirmation link is for, without
// changing anything. A link unknown, or whose hold ran out, is
// ErrNotFound.
func (s *Service) LookUpConfirmation(ctx context.Context, token string) (Confirmation, error) {
	return s.confirm(ctx, token, false)
}

// Confirm follows a confirmation link: the person is found by address or
// added, and put on the shift. Their consent to email is recorded only
// if they ticked keep_informed. Following it again changes nothing.
func (s *Service) Confirm(ctx context.Context, token string) (Confirmation, error) {
	return s.confirm(ctx, token, true)
}

func (s *Service) confirm(ctx context.Context, token string, apply bool) (Confirmation, error) {
	hash := tokenHash(token)
	if hash == nil {
		return Confirmation{}, ErrNotFound
	}
	var found shiftsdb.FindSignupByTokenRow
	err := database.WithSystem(ctx, s.db, uuid.Nil, func(tx pgx.Tx) error {
		var err error
		found, err = shiftsdb.New(tx).FindSignupByToken(ctx, hash)
		return notFoundIfNoRows(err)
	})
	if err != nil {
		return Confirmation{}, wrap("finding a confirmation link", err)
	}
	var out Confirmation
	err = database.WithSystem(ctx, s.db, found.TenantID, func(tx pgx.Tx) error {
		q := shiftsdb.New(tx)
		sign, err := q.GetAnySignupForUpdate(ctx, found.SignupID)
		if err != nil {
			return notFoundIfNoRows(err)
		}
		waiting := SignupStatus(sign.Status) == held
		if waiting && !sign.HeldUntil.After(s.now()) {
			return ErrNotFound
		}
		shift, err := q.GetAnyShift(ctx, sign.ShiftID)
		if err != nil {
			return err
		}
		if waiting && shift.DeletedAt != nil {
			return ErrNotFound
		}
		settings, err := messaging.SettingsFor(ctx, tx)
		if err != nil {
			return err
		}
		if settings == nil {
			return ErrNotFound
		}
		loc, err := tenants.LocationOf(ctx, tx)
		if err != nil {
			return err
		}
		language := "en"
		if sign.Language != nil {
			language = *sign.Language
		}
		out = Confirmation{
			OrganisationName: settings.FromName, Title: title(shift.TitleEn, shift.TitleFr, language), Place: shift.Place,
			StartsAt: shift.StartsAt, EndsAt: shift.EndsAt, TimeZone: loc.String(), Language: language, Confirmed: !waiting,
		}
		if !apply || !waiting {
			return nil
		}
		person, err := contacts.CheckSignup(deref(sign.FirstName), deref(sign.LastName), deref(sign.Email), "", contacts.Language(language))
		if err != nil {
			return wrapContacts("checking a held place", err)
		}
		personID, added, err := contacts.AddFromSignup(ctx, tx, contacts.Signup{
			Person: person, Note: "Volunteer shift: " + title(shift.TitleEn, shift.TitleFr, "en"), At: s.now(),
			WithoutConsent: !sign.KeepInformed,
		})
		if err != nil {
			return err
		}
		on, err := q.PersonOnShift(ctx, shiftsdb.PersonOnShiftParams{ShiftID: shift.ID, PersonID: someone(personID)})
		if err != nil {
			return err
		}
		status := Confirmed
		if on {
			// Already on it: the request is done with, and the place
			// they hold is the one they had.
			status = Cancelled
		}
		if err := q.ConfirmHold(ctx, shiftsdb.ConfirmHoldParams{ID: sign.ID, Status: string(status), PersonID: someone(personID)}); err != nil {
			return err
		}
		out.Confirmed = true
		if added {
			if err := events.Publish(ctx, s.events, tx, events.About(events.PersonCreated, personID)); err != nil {
				return err
			}
		}
		return audit.Record(ctx, tx, audit.Event{
			TenantID: found.TenantID, Action: "shift_signup.confirmed", EntityType: "shift_signup", EntityID: sign.ID,
			Metadata: map[string]any{"shift_id": shift.ID, "person_id": personID, "added": added, "keep_informed": sign.KeepInformed},
		})
	})
	return out, wrap("confirming a place", err)
}

func wrapContacts(doing string, err error) error {
	var inv *contacts.InvalidError
	if errors.As(err, &inv) {
		return &InvalidError{Field: inv.Field, Required: inv.Required, Message: inv.Message}
	}
	return wrap(doing, err)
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
