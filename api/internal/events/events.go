// Package events is how a module says that something happened, for the
// webhooks module to tell other tools about (decision 0059). It holds no
// tables and imports no module, so any module can use it: a module that
// publishes keeps a Publisher, which may be nil, and calls Publish inside
// the transaction of the change, so the event exists if and only if the
// change commits.
package events

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Type names what happened, as "entity.verb".
type Type string

// The events a workspace can be told about. The spec's WebhookEventType
// lists the same; a test keeps them in step.
const (
	PersonCreated   Type = "person.created"
	PersonUpdated   Type = "person.updated"
	PersonDeleted   Type = "person.deleted"
	PersonRestored  Type = "person.restored"
	PersonMerged    Type = "person.merged"
	ConsentChanged  Type = "consent.changed"
	SignupConfirmed Type = "signup.confirmed"
	CaseOpened      Type = "case.opened"
	CaseUpdated     Type = "case.updated"
	CaseClosed      Type = "case.closed"
	// Memberships (decision 0062) name membership_id and type_id in Data.
	MembershipStarted   Type = "membership.started"
	MembershipRenewed   Type = "membership.renewed"
	MembershipCancelled Type = "membership.cancelled"
	// PetitionSigned (decision 0068) names petition_id in Data.
	PetitionSigned Type = "petition.signed"
)

// Types are every Type, in the spec's order.
var Types = []Type{
	PersonCreated, PersonUpdated, PersonDeleted, PersonRestored, PersonMerged,
	ConsentChanged, SignupConfirmed, CaseOpened, CaseUpdated, CaseClosed,
	MembershipStarted, MembershipRenewed, MembershipCancelled, PetitionSigned,
}

// Valid says whether t is one of Types.
func (t Type) Valid() bool {
	for _, known := range Types {
		if t == known {
			return true
		}
	}
	return false
}

// Event is what happened, in the tenant the transaction is for. Data holds
// ids and words such as a consent channel, never personal data: it is
// stored and sent as it is.
type Event struct {
	Type Type
	// PersonID is the person the event is about, if any. It is also in
	// Data, as person_id; an endpoint that asks for personal data is sent
	// this person's details.
	PersonID   uuid.UUID
	Data       map[string]string
	OccurredAt time.Time
}

// Publisher records an event inside the transaction of the change.
type Publisher interface {
	Publish(ctx context.Context, tx pgx.Tx, e Event) error
}

// Publish calls p, if there is one. Modules call it so that a nil
// Publisher (tests, tools) publishes nothing.
func Publish(ctx context.Context, p Publisher, tx pgx.Tx, e Event) error {
	if p == nil {
		return nil
	}
	if e.OccurredAt.IsZero() {
		e.OccurredAt = time.Now()
	}
	if e.Data == nil {
		e.Data = map[string]string{}
	}
	if e.PersonID != uuid.Nil {
		e.Data["person_id"] = e.PersonID.String()
	}
	return p.Publish(ctx, tx, e)
}

// About is an event about one person.
func About(t Type, personID uuid.UUID) Event {
	return Event{Type: t, PersonID: personID}
}
