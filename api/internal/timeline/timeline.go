// Package timeline builds a person's timeline (decision 0054): their
// activities, the milestones of their cases, the mailings they were sent,
// their consent changes, their social conversations, the terms and
// cancellations of their memberships, and the petitions they signed,
// newest first. It owns no tables; it
// reads each module through that module's Go functions, in one
// transaction.
//
// Each source is shown only to a role that may see it elsewhere. A page
// asks every source shown for one item more than the page holds and
// merges them. The cursor names the last item by its source and id, never
// a time: the time is read from the source again.
package timeline

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/Writ-HQ/writ/api/internal/activities"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/cases"
	"github.com/Writ-HQ/writ/api/internal/contacts"
	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/gatherings"
	"github.com/Writ-HQ/writ/api/internal/memberships"
	"github.com/Writ-HQ/writ/api/internal/messaging"
	"github.com/Writ-HQ/writ/api/internal/oapi"
	"github.com/Writ-HQ/writ/api/internal/petitions"
	"github.com/Writ-HQ/writ/api/internal/social"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

// Page sizes.
const (
	DefaultPageSize = 25
	MaxPageSize     = 100
)

var (
	// ErrNotFound means the person does not exist in the tenant, or has
	// been deleted.
	ErrNotFound = errors.New("timeline: not found")
	// ErrForbidden means the caller's role may not see people.
	ErrForbidden = errors.New("timeline: not allowed")
	// ErrInvalidCursor means the cursor was not one this service issued
	// for this person and these sources, or its item is gone.
	ErrInvalidCursor = errors.New("timeline: invalid cursor")
)

// Source is a kind of thing the timeline shows. Its order breaks ties
// between items of the same time.
type Source byte

// The sources, in their order.
const (
	Activities Source = iota + 1
	Cases
	Mailings
	Consent
	Conversations
	Memberships
	Petitions
	Events
)

// Sources lists every source in order.
var Sources = []Source{Activities, Cases, Mailings, Consent, Conversations, Memberships, Petitions, Events}

var sourceNames = map[Source]oapi.TimelineSource{
	Activities: oapi.TimelineSourceActivities, Cases: oapi.TimelineSourceCases, Mailings: oapi.TimelineSourceMailings,
	Consent: oapi.TimelineSourceConsent, Conversations: oapi.TimelineSourceConversations, Memberships: oapi.TimelineSourceMemberships,
	Petitions: oapi.TimelineSourcePetitions, Events: oapi.TimelineSourceEvents,
}

// permission is what a role needs to see a source, besides PersonRead.
var permission = map[Source]tenants.Permission{
	Activities: tenants.PersonRead, Cases: tenants.CaseRead, Mailings: tenants.MailingWrite,
	Consent: tenants.PersonRead, Conversations: tenants.InboxRead, Memberships: tenants.MembershipRead,
	Petitions: tenants.PetitionRead, Events: tenants.EventRead,
}

// pack is the pack a workspace needs for a source, for those in one.
var pack = map[Source]tenants.Pack{Memberships: tenants.PackNonprofit, Petitions: tenants.PackPetitions}

// SourceOf returns the source an API name stands for.
func SourceOf(name oapi.TimelineSource) (Source, bool) {
	for s, n := range sourceNames {
		if n == name {
			return s, true
		}
	}
	return 0, false
}

// Item is one entry, as the API returns it, with what orders it.
type Item struct {
	Source Source
	ID     uuid.UUID
	At     time.Time
	API    oapi.TimelineItem
}

// Service builds timelines.
type Service struct {
	db database.Beginner
}

// NewService returns a Service.
func NewService(db database.Beginner) *Service {
	return &Service{db: db}
}

// Visible returns the sources the role may see in the workspace, of those
// asked for (all when show is empty), in order.
func Visible(m tenants.Membership, show []Source) []Source {
	var out []Source
	for _, s := range Sources {
		if len(show) > 0 && !slices.Contains(show, s) {
			continue
		}
		if p, ok := pack[s]; ok && !m.Tenant.Kind.Has(p) {
			continue
		}
		if m.Role.Can(permission[s]) {
			out = append(out, s)
		}
	}
	return out
}

// Page returns one page of a person's timeline, newest first, from the
// sources asked for that the role may see, and the cursor for the next
// page, "" on the last.
func (s *Service) Page(ctx context.Context, user auth.User, m tenants.Membership, personID uuid.UUID, show []Source, cursor string, limit int) ([]Item, string, error) {
	if !m.Role.Can(tenants.PersonRead) {
		return nil, "", ErrForbidden
	}
	if limit == 0 {
		limit = DefaultPageSize
	}
	sources := Visible(m, show)
	after, err := decodeCursor(cursor)
	if err != nil {
		return nil, "", err
	}
	if after != nil && !slices.Contains(sources, after.source) {
		return nil, "", ErrInvalidCursor
	}
	var items []Item
	err = database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		people, err := contacts.Names(ctx, tx, []uuid.UUID{personID})
		if err != nil {
			return err
		}
		if _, ok := people[personID]; !ok {
			return ErrNotFound
		}
		var afterAt *time.Time
		if after != nil {
			at, ok, err := timeOf(ctx, tx, after.source, personID, after.id)
			if err != nil {
				return err
			}
			if !ok {
				return ErrInvalidCursor
			}
			afterAt = &at
		}
		for _, src := range sources {
			beforeID := uuid.Nil
			if after != nil {
				switch {
				case src > after.source:
					// Items of the same time come after the cursor's.
					beforeID = maxID
				case src == after.source:
					beforeID = after.id
				}
			}
			got, err := read(ctx, tx, user, m, src, personID, afterAt, beforeID, limit+1)
			if err != nil {
				return fmt.Errorf("timeline: reading %s: %w", sourceNames[src], err)
			}
			items = append(items, got...)
		}
		return nil
	})
	if err != nil {
		if errors.Is(err, ErrNotFound) || errors.Is(err, ErrInvalidCursor) {
			return nil, "", err
		}
		return nil, "", fmt.Errorf("timeline: %w", err)
	}
	Sort(items)
	next := ""
	if len(items) > limit {
		items = items[:limit]
		next = encodeCursor(items[limit-1].Source, items[limit-1].ID)
	}
	return items, next, nil
}

// Sort puts items in timeline order: newest first, then by source, then
// by id, newest first.
func Sort(items []Item) {
	slices.SortFunc(items, func(a, b Item) int {
		if c := b.At.Compare(a.At); c != 0 {
			return c
		}
		if a.Source != b.Source {
			return int(a.Source) - int(b.Source)
		}
		return bytes.Compare(b.ID[:], a.ID[:])
	})
}

var maxID = uuid.UUID{0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff}

func timeOf(ctx context.Context, tx pgx.Tx, src Source, personID, id uuid.UUID) (time.Time, bool, error) {
	switch src {
	case Activities:
		return activities.TimelineAt(ctx, tx, personID, id)
	case Cases:
		return cases.TimelineAt(ctx, tx, personID, id)
	case Mailings:
		return messaging.TimelineAt(ctx, tx, personID, id)
	case Consent:
		return contacts.ConsentTimelineAt(ctx, tx, personID, id)
	case Conversations:
		return social.TimelineAt(ctx, tx, personID, id)
	case Memberships:
		return memberships.TimelineAt(ctx, tx, personID, id)
	case Petitions:
		return petitions.TimelineAt(ctx, tx, personID, id)
	case Events:
		return gatherings.TimelineAt(ctx, tx, personID, id)
	}
	return time.Time{}, false, nil
}

func read(ctx context.Context, tx pgx.Tx, user auth.User, m tenants.Membership, src Source, personID uuid.UUID, beforeAt *time.Time, beforeID uuid.UUID, limit int) ([]Item, error) {
	var out []Item
	add := func(id uuid.UUID, at time.Time, api oapi.TimelineItem) {
		api.Id, api.At = openapi_types.UUID(id), at.UTC()
		out = append(out, Item{Source: src, ID: id, At: at, API: api})
	}
	switch src {
	case Activities:
		rows, err := activities.Timeline(ctx, tx, user, m, personID, beforeAt, beforeID, limit)
		if err != nil {
			return nil, err
		}
		for _, a := range rows {
			api := activities.ToAPI(a)
			add(a.ID, a.OccurredAt, oapi.TimelineItem{Kind: oapi.TimelineItemKindActivity, Activity: &api, By: api.RecordedBy})
		}
	case Cases:
		rows, err := cases.Timeline(ctx, tx, personID, beforeAt, beforeID, limit)
		if err != nil {
			return nil, err
		}
		for _, c := range rows {
			item := oapi.TimelineItem{
				Kind: oapi.TimelineItemKind("case_" + c.Kind),
				Case: &oapi.TimelineCase{Id: openapi_types.UUID(c.CaseID), Number: c.Number, Summary: c.Summary},
			}
			if c.Actor != nil {
				item.By = &oapi.Teammate{Id: openapi_types.UUID(c.Actor.ID), DisplayName: c.Actor.DisplayName}
			}
			add(c.ID, c.At, item)
		}
	case Mailings:
		rows, err := messaging.Timeline(ctx, tx, personID, beforeAt, beforeID, limit)
		if err != nil {
			return nil, err
		}
		for _, d := range rows {
			add(d.ID, d.At, oapi.TimelineItem{Kind: oapi.TimelineItemKindMailingSent, Mailing: &oapi.TimelineMailing{
				Id: openapi_types.UUID(d.MailingID), Name: d.Name, Delivered: d.Delivered, Bounced: d.Bounced,
				Complained: d.Complained, Clicked: d.Clicked, Unsubscribed: d.Unsubscribed,
			}})
		}
	case Consent:
		rows, err := contacts.ConsentTimeline(ctx, tx, personID, beforeAt, beforeID, limit)
		if err != nil {
			return nil, err
		}
		var ids []uuid.UUID
		for _, c := range rows {
			if c.RecordedBy != nil {
				ids = append(ids, *c.RecordedBy)
			}
		}
		team, err := auth.People(ctx, tx, ids)
		if err != nil {
			return nil, err
		}
		for _, c := range rows {
			item := oapi.TimelineItem{Kind: oapi.TimelineItemKindConsentChanged, Consent: &oapi.TimelineConsent{
				Channel: oapi.ConsentChannel(c.Channel), Status: oapi.ConsentStatus(c.Status), Source: oapi.ConsentSource(c.Source),
			}}
			if c.RecordedBy != nil {
				item.By = &oapi.Teammate{Id: openapi_types.UUID(*c.RecordedBy), DisplayName: team[*c.RecordedBy].DisplayName}
			}
			add(c.ID, c.At, item)
		}
	case Conversations:
		rows, err := social.Timeline(ctx, tx, personID, beforeAt, beforeID, limit)
		if err != nil {
			return nil, err
		}
		for _, t := range rows {
			add(t.ID, t.At, oapi.TimelineItem{Kind: oapi.TimelineItemKindConversation, Conversation: &oapi.TimelineConversation{
				Id: openapi_types.UUID(t.ID), Platform: oapi.SocialPlatform(t.Platform), AccountName: t.AccountName,
				Status: oapi.TimelineConversationStatus(t.Status),
			}})
		}
	case Memberships:
		rows, err := memberships.Timeline(ctx, tx, personID, beforeAt, beforeID, limit)
		if err != nil {
			return nil, err
		}
		for _, e := range rows {
			api := e.ToAPI()
			item := oapi.TimelineItem{Kind: e.ItemKind(), Membership: &api}
			if e.Actor != nil {
				item.By = &oapi.Teammate{Id: openapi_types.UUID(e.Actor.ID), DisplayName: e.Actor.DisplayName}
			}
			add(e.ID, e.At, item)
		}
	case Petitions:
		rows, err := petitions.Timeline(ctx, tx, personID, beforeAt, beforeID, limit)
		if err != nil {
			return nil, err
		}
		for _, e := range rows {
			add(e.ID, e.At, oapi.TimelineItem{Kind: oapi.TimelineItemKindPetitionSigned, Petition: &oapi.TimelinePetition{
				Id: openapi_types.UUID(e.PetitionID), TitleEn: e.TitleEN, TitleFr: e.TitleFR,
			}})
		}
	case Events:
		rows, err := gatherings.Timeline(ctx, tx, personID, beforeAt, beforeID, limit)
		if err != nil {
			return nil, err
		}
		for _, e := range rows {
			add(e.ID, e.At, oapi.TimelineItem{Kind: oapi.TimelineItemKindEventRsvp, Event: &oapi.TimelineEvent{
				Id: openapi_types.UUID(e.EventID), TitleEn: e.TitleEN, TitleFr: e.TitleFR, StartsAt: e.StartsAt.UTC(),
				Status: oapi.EventRsvpStatus(e.Status),
			}})
		}
	}
	return out, nil
}

// A cursor is the last item's source and id, encoded so that clients
// treat it as opaque.
type position struct {
	source Source
	id     uuid.UUID
}

func encodeCursor(src Source, id uuid.UUID) string {
	return base64.RawURLEncoding.EncodeToString(append([]byte{byte(src)}, id[:]...))
}

// decodeCursor returns nil, meaning the first page, for "".
func decodeCursor(cursor string) (*position, error) {
	if cursor == "" {
		return nil, nil
	}
	raw, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil || len(raw) != 17 {
		return nil, ErrInvalidCursor
	}
	src := Source(raw[0])
	id, err := uuid.FromBytes(raw[1:])
	if err != nil || id == uuid.Nil || !slices.Contains(Sources, src) {
		return nil, ErrInvalidCursor
	}
	return &position{source: src, id: id}, nil
}
