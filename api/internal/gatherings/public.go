package gatherings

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
	"github.com/Writ-HQ/writ/api/internal/gatherings/gatheringsdb"
	"github.com/Writ-HQ/writ/api/internal/linktoken"
	"github.com/Writ-HQ/writ/api/internal/messaging"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

// This file is the public side: an event's page, answering it, and
// following the link. No one is signed in. Each request finds the tenant
// from the key or token alone, through a database function (migration
// 00083), and then works inside that tenant as Writ itself
// (database.WithSystem).

// Organisation is who is asking, as the page must say.
type Organisation struct {
	Name          string
	PostalAddress string
	Email         string
}

// PublicEvent is what an event's page shows. It never holds the online
// link: that goes only to those going, by email.
type PublicEvent struct {
	Key string
	Details
	Online   bool
	TimeZone string
	// PlacesLeft is nil for no limit; 0 when full.
	PlacesLeft   *int
	Cancelled    bool
	Organisation Organisation
}

// Request is what someone typed into an event's page.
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
	// Status is pending until the link is followed; for someone who had
	// already answered, their earlier answer's.
	Status Status
}

// PublicEvent returns a public event not yet over by its key, cancelled
// or not.
func (s *Service) PublicEvent(ctx context.Context, key string) (PublicEvent, error) {
	var out PublicEvent
	err := s.inEvent(ctx, key, false, func(p page) error {
		row, settings := p.event, p.settings
		out = PublicEvent{
			Key: key, Details: detailsOf(row), Online: row.OnlineUrl != "", TimeZone: p.zone, Cancelled: row.CancelledAt != nil,
			Organisation: Organisation{Name: settings.FromName, PostalAddress: settings.PostalAddress, Email: settings.ReplyTo},
		}
		if c := capacityFrom(row.Capacity); c != nil {
			left := max(*c-int(row.Going), 0)
			out.PlacesLeft = &left
		}
		return nil
	})
	return out, wrap("reading a public event", err)
}

// RSVP answers an event: the link to confirm is sent, and the answer
// counts once it is followed. It says nothing about whether the address
// is known, or whether a place is left. A second answer from the same
// address for the same event within a day sends nothing more, so a page
// cannot be used to flood someone's inbox.
func (s *Service) RSVP(ctx context.Context, key string, r Request) error {
	if !s.mailOn {
		return ErrMailOff
	}
	if r.Language != "en" && r.Language != "fr" {
		return invalid("language", "language must be en or fr.")
	}
	person, err := contacts.CheckSignup(r.FirstName, r.LastName, r.Email, "", contacts.Language(r.Language))
	if err != nil {
		return wrapContacts("checking an answer", err)
	}
	if r.Website != "" {
		return nil
	}
	first, last := person.Names()
	email := person.Emails()[0]
	err = s.inEvent(ctx, key, true, func(p page) error {
		tx, event := p.tx, p.event
		if event.CancelledAt != nil {
			return conflict("The event is cancelled.")
		}
		if !event.StartsAt.After(s.now()) {
			return conflict("The event has started.")
		}
		q := gatheringsdb.New(tx)
		asked, err := q.RecentlyPending(ctx, gatheringsdb.RecentlyPendingParams{EventID: event.ID, Email: email})
		if err != nil || asked {
			return err
		}
		row, err := q.CreatePending(ctx, gatheringsdb.CreatePendingParams{
			EventID: event.ID, Language: &r.Language, FirstName: &first, LastName: &last, Email: &email, KeepInformed: r.KeepInformed,
		})
		if err != nil {
			return err
		}
		_, err = s.inserter.InsertTx(ctx, tx, LinkArgs{TenantID: p.tenantID, RSVPID: row.ID}, nil)
		return err
	})
	return wrap("answering an event", err)
}

// workspace is what a public page needs of the workspace it belongs to:
// its mail settings, which say who is asking, and its time zone.
type workspace struct {
	settings messaging.Settings
	zone     string
}

// publicWorkspace returns the workspace tx works in, if it has its mail
// settings; otherwise ErrNotFound, as for a key or a token that does not
// exist. Every kind of workspace has events.
func publicWorkspace(ctx context.Context, tx pgx.Tx) (workspace, error) {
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

// page is a public event found by its page's key, inside its tenant.
type page struct {
	workspace
	tx       pgx.Tx
	tenantID uuid.UUID
	event    gatheringsdb.GetEventRow
}

// inEvent finds a public event not yet over by key, in a workspace
// publicWorkspace allows, and runs fn inside its tenant; lock locks the
// event for the transaction.
func (s *Service) inEvent(ctx context.Context, key string, lock bool, fn func(page) error) error {
	var found gatheringsdb.FindPublicEventRow
	err := database.WithSystem(ctx, s.db, uuid.Nil, func(tx pgx.Tx) error {
		var err error
		found, err = gatheringsdb.New(tx).FindPublicEvent(ctx, key)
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
		q := gatheringsdb.New(tx)
		if lock {
			if _, err := q.GetEventForUpdate(ctx, found.EventID); err != nil {
				return notFoundIfNoRows(err)
			}
		}
		row, err := q.GetEvent(ctx, found.EventID)
		if err != nil {
			return notFoundIfNoRows(err)
		}
		if !row.Public || !row.EndsAt.After(s.now()) {
			return ErrNotFound
		}
		return fn(page{workspace: w, tx: tx, tenantID: found.TenantID, event: row})
	})
}

// LookUpConfirmation says what a confirmation link is for, without
// changing anything. A link unknown, or that can no longer be followed,
// is ErrNotFound.
func (s *Service) LookUpConfirmation(ctx context.Context, token string) (Confirmation, error) {
	return s.confirm(ctx, token, false)
}

// Confirm follows a confirmation link: the person is found by address or
// added, and is going if a place is left, otherwise on the waitlist.
// Their consent to email is recorded only if they ticked keep_informed.
// Following it again changes nothing.
func (s *Service) Confirm(ctx context.Context, token string) (Confirmation, error) {
	return s.confirm(ctx, token, true)
}

func (s *Service) confirm(ctx context.Context, token string, apply bool) (Confirmation, error) {
	hash := linktoken.Hash(token)
	if hash == nil {
		return Confirmation{}, ErrNotFound
	}
	var found gatheringsdb.FindRsvpByTokenRow
	err := database.WithSystem(ctx, s.db, uuid.Nil, func(tx pgx.Tx) error {
		var err error
		found, err = gatheringsdb.New(tx).FindRsvpByToken(ctx, hash)
		return notFoundIfNoRows(err)
	})
	if err != nil {
		return Confirmation{}, wrap("finding a confirmation link", err)
	}
	var out Confirmation
	err = database.WithSystem(ctx, s.db, found.TenantID, func(tx pgx.Tx) error {
		q := gatheringsdb.New(tx)
		answer, err := q.GetAnyRsvp(ctx, found.RsvpID)
		if err != nil {
			return notFoundIfNoRows(err)
		}
		w, err := publicWorkspace(ctx, tx)
		if err != nil {
			return err
		}
		event, err := q.GetAnyEvent(ctx, answer.EventID)
		if err != nil {
			return err
		}
		waiting := Status(answer.Status) == pending
		// An answer waiting to be confirmed can no longer be once its
		// link is too old, or its event is cancelled, deleted or over.
		if waiting && (!answer.PendingUntil.After(s.now()) || event.DeletedAt != nil || event.CancelledAt != nil || !event.EndsAt.After(s.now())) {
			return ErrNotFound
		}
		language := "en"
		if answer.Language != nil {
			language = *answer.Language
		}
		out = Confirmation{
			OrganisationName: w.settings.FromName, Title: title(event.TitleEn, event.TitleFr, language), Place: event.Place,
			StartsAt: event.StartsAt, EndsAt: event.EndsAt, TimeZone: w.zone, Language: language, Status: Status(answer.Status),
		}
		if !waiting {
			if Status(answer.Status) == Cancelled && answer.PersonID.Valid {
				// A request made by someone who had already answered:
				// show where their answer stands.
				if other, err := q.PersonAnswer(ctx, gatheringsdb.PersonAnswerParams{EventID: event.ID, PersonID: answer.PersonID}); err == nil {
					out.Status = Status(other.Status)
				}
			}
			return nil
		}
		if !apply {
			return nil
		}
		// Lock the event, then the answer, as the team's changes do.
		locked, err := lockEvent(ctx, q, event.ID)
		if err != nil {
			return err
		}
		if answer, err = q.GetAnyRsvpForUpdate(ctx, answer.ID); err != nil {
			return err
		}
		if Status(answer.Status) != pending {
			out.Status = Status(answer.Status)
			return nil
		}
		person, err := contacts.CheckSignup(deref(answer.FirstName), deref(answer.LastName), deref(answer.Email), "", contacts.Language(language))
		if err != nil {
			return wrapContacts("checking a pending answer", err)
		}
		personID, added, err := contacts.AddFromSignup(ctx, tx, contacts.Signup{
			Person: person, Note: "Event: " + title(event.TitleEn, event.TitleFr, "en"), At: s.now(),
			WithoutConsent: !answer.KeepInformed, Source: contacts.SourceEvent,
		})
		if err != nil {
			return err
		}
		status := Going
		if locked.full() {
			status = Waitlisted
		}
		other, err := q.PersonAnswer(ctx, gatheringsdb.PersonAnswerParams{EventID: event.ID, PersonID: someone(personID)})
		already := err == nil
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		stored := status
		if already {
			// Already answered: this request is done with, and their
			// answer is the one they had.
			stored, status = Cancelled, Status(other.Status)
		}
		if err := q.ConfirmPending(ctx, gatheringsdb.ConfirmPendingParams{ID: answer.ID, Status: string(stored), PersonID: someone(personID)}); err != nil {
			return err
		}
		out.Status = status
		if added {
			if err := events.Publish(ctx, s.events, tx, events.About(events.PersonCreated, personID)); err != nil {
				return err
			}
		}
		if !already {
			about := NoticeGoing
			if status == Waitlisted {
				about = NoticeWaitlisted
			}
			if _, err := s.inserter.InsertTx(ctx, tx, NoticeArgs{TenantID: found.TenantID, RSVPID: answer.ID, About: about}, nil); err != nil {
				return err
			}
		}
		return audit.Record(ctx, tx, audit.Event{
			TenantID: found.TenantID, Action: "event_rsvp.confirmed", EntityType: "event_rsvp", EntityID: answer.ID,
			Metadata: map[string]any{"event_id": event.ID, "person_id": personID, "added": added, "keep_informed": answer.KeepInformed, "status": stored},
		})
	})
	return out, wrap("confirming an answer", err)
}

func wrapContacts(doing string, err error) error {
	var inv *contacts.InvalidError
	if errors.As(err, &inv) {
		return &InvalidError{Field: inv.Field, Required: inv.Required, Message: inv.Message}
	}
	return wrap(doing, err)
}
