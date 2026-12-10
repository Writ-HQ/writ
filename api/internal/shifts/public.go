package shifts

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/audit"
	"github.com/Writ-HQ/writ/api/internal/contacts"
	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/events"
	"github.com/Writ-HQ/writ/api/internal/linktoken"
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
	Key string
	ShiftDetails
	TimeZone     string
	PlacesLeft   int
	Organisation Organisation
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
	err := s.inShift(ctx, key, false, func(p page) error {
		row, settings := p.shift, p.settings
		out = PublicShift{
			Key: key, ShiftDetails: detailsOf(row), TimeZone: p.zone, PlacesLeft: max(int(row.Spots-row.Taken), 0),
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
	err = s.inShift(ctx, key, true, func(p page) error {
		tx, shift := p.tx, p.shift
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
		_, err = s.inserter.InsertTx(ctx, tx, LinkArgs{TenantID: p.tenantID, SignupID: hold.ID}, nil)
		return err
	})
	return wrap("asking for a place", err)
}

// workspace is what a public page needs of the workspace it belongs to:
// its mail settings, which say who is asking, and its time zone.
type workspace struct {
	settings messaging.Settings
	zone     string
}

// publicWorkspace returns the workspace tx works in, if it has the
// nonprofit pack and its mail settings; otherwise ErrNotFound, as for a
// key or a token that does not exist.
func publicWorkspace(ctx context.Context, tx pgx.Tx) (workspace, error) {
	kind, err := tenants.KindOf(ctx, tx)
	if err != nil {
		return workspace{}, err
	}
	if !kind.Has(tenants.PackNonprofit) {
		return workspace{}, ErrNotFound
	}
	settings, err := messaging.SettingsFor(ctx, tx)
	if err != nil {
		return workspace{}, err
	}
	if settings == nil {
		return workspace{}, ErrNotFound
	}
	loc, err := tenants.LocationOf(ctx, tx)
	if err != nil {
		return workspace{}, err
	}
	return workspace{settings: *settings, zone: loc.String()}, nil
}

// page is a public shift found by its page's key, inside its tenant.
type page struct {
	workspace
	tx       pgx.Tx
	tenantID uuid.UUID
	shift    shiftsdb.GetShiftRow
}

// inShift finds a public shift not yet over by key, in a workspace
// publicWorkspace allows, and runs fn inside its tenant; lock locks the
// shift for the transaction.
func (s *Service) inShift(ctx context.Context, key string, lock bool, fn func(page) error) error {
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
		w, err := publicWorkspace(ctx, tx)
		if err != nil {
			return err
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
		return fn(page{workspace: w, tx: tx, tenantID: found.TenantID, shift: row})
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
	hash := linktoken.Hash(token)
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
		place, err := q.GetAnySignupForUpdate(ctx, found.SignupID)
		if err != nil {
			return notFoundIfNoRows(err)
		}
		w, err := publicWorkspace(ctx, tx)
		if err != nil {
			return err
		}
		shift, err := q.GetAnyShift(ctx, place.ShiftID)
		if err != nil {
			return err
		}
		// A request waiting to be confirmed can no longer be once its
		// hold has run out, or its shift is deleted or over.
		waiting := SignupStatus(place.Status) == held
		if waiting && (!place.HeldUntil.After(s.now()) || shift.DeletedAt != nil || !shift.EndsAt.After(s.now())) {
			return ErrNotFound
		}
		language := "en"
		if place.Language != nil {
			language = *place.Language
		}
		out = Confirmation{
			OrganisationName: w.settings.FromName, Title: title(shift.TitleEn, shift.TitleFr, language), Place: shift.Place,
			StartsAt: shift.StartsAt, EndsAt: shift.EndsAt, TimeZone: w.zone, Language: language, Confirmed: !waiting,
		}
		if !apply || !waiting {
			return nil
		}
		person, err := contacts.CheckSignup(deref(place.FirstName), deref(place.LastName), deref(place.Email), "", contacts.Language(language))
		if err != nil {
			return wrapContacts("checking a held place", err)
		}
		personID, added, err := contacts.AddFromSignup(ctx, tx, contacts.Signup{
			Person: person, Note: "Volunteer shift: " + title(shift.TitleEn, shift.TitleFr, "en"), At: s.now(),
			WithoutConsent: !place.KeepInformed, Source: contacts.SourceVolunteerShift,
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
		if err := q.ConfirmHold(ctx, shiftsdb.ConfirmHoldParams{ID: place.ID, Status: string(status), PersonID: someone(personID)}); err != nil {
			return err
		}
		out.Confirmed = true
		if added {
			if err := events.Publish(ctx, s.events, tx, events.About(events.PersonCreated, personID)); err != nil {
				return err
			}
		}
		return audit.Record(ctx, tx, audit.Event{
			TenantID: found.TenantID, Action: "shift_signup.confirmed", EntityType: "shift_signup", EntityID: place.ID,
			Metadata: map[string]any{"shift_id": shift.ID, "person_id": personID, "added": added, "keep_informed": place.KeepInformed},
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
