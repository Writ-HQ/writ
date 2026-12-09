package contacts

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/audit"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/contacts/contactsdb"
	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

// Organisations, the people linked to them, and relationships between
// people (decision 0049). Reading them is PersonRead, changing them
// PersonWrite, and deleting an organisation PersonDelete: they are part of
// the tenant's contacts, held to the same rules as people.

const (
	maxOrganisationNameRunes = 200
	maxWebsiteRunes          = 300
	maxOrganisationNoteRunes = 2000
	maxRoleRunes             = 100
)

// The unique indexes behind ErrAlreadyLinked and ErrAlreadyRelated.
const (
	linkIndex         = "person_organisations_key"
	relationshipIndex = "person_relationships_key"
)

// Organisation is one of the tenant's organisations. Empty strings are
// details not given.
type Organisation struct {
	ID        uuid.UUID
	Name      string
	Email     string
	Phone     string
	Website   string
	Notes     string
	CreatedAt time.Time
	UpdatedAt time.Time
}

// OrganisationInput is an organisation's details as sent.
type OrganisationInput struct {
	Name, Email, Phone, Website, Notes string
}

// OrganisationPerson is a person linked to an organisation.
type OrganisationPerson struct {
	LinkID    uuid.UUID
	PersonID  uuid.UUID
	FirstName string
	LastName  string
	Role      string
}

// PersonOrganisation is a person's link to an organisation.
type PersonOrganisation struct {
	ID               uuid.UUID
	OrganisationID   uuid.UUID
	OrganisationName string
	Role             string
}

// RelationshipRole is what the other person in a relationship is to the
// person it is seen from. The values match the RelationshipRole enum in
// the API contract.
type RelationshipRole string

// The roles.
const (
	RolePartner   RelationshipRole = "partner"
	RoleParent    RelationshipRole = "parent"
	RoleChild     RelationshipRole = "child"
	RoleSibling   RelationshipRole = "sibling"
	RoleRelative  RelationshipRole = "relative"
	RoleCaregiver RelationshipRole = "caregiver"
	RoleCaredFor  RelationshipRole = "cared_for"
	RoleFriend    RelationshipRole = "friend"
	RoleColleague RelationshipRole = "colleague"
)

// RelationshipRoles lists every role.
var RelationshipRoles = []RelationshipRole{RolePartner, RoleParent, RoleChild, RoleSibling, RoleRelative,
	RoleCaregiver, RoleCaredFor, RoleFriend, RoleColleague}

// Relationship is a relationship as one of its two people sees it: Role is
// what Other is to them.
type Relationship struct {
	ID    uuid.UUID
	Role  RelationshipRole
	Other PersonName
}

// stored is how a relationship is kept: person is the kind of other. For
// the kinds that read the same both ways, the smaller id comes first.
type stored struct {
	person, other uuid.UUID
	kind          string
}

// store turns "other is self's role" into the stored row.
func store(self, other uuid.UUID, role RelationshipRole) (stored, bool) {
	switch role {
	case RoleParent: // other is the parent of self
		return stored{other, self, "parent"}, true
	case RoleChild:
		return stored{self, other, "parent"}, true
	case RoleCaregiver:
		return stored{other, self, "caregiver"}, true
	case RoleCaredFor:
		return stored{self, other, "caregiver"}, true
	case RolePartner, RoleSibling, RoleRelative, RoleFriend, RoleColleague:
		a, b := self, other
		if strings.Compare(b.String(), a.String()) < 0 {
			a, b = b, a
		}
		return stored{a, b, string(role)}, true
	}
	return stored{}, false
}

// roleFor turns a stored row into what the other person is to self.
func roleFor(self uuid.UUID, row stored) RelationshipRole {
	switch row.kind {
	case "parent":
		if row.other == self {
			return RoleParent
		}
		return RoleChild
	case "caregiver":
		if row.other == self {
			return RoleCaregiver
		}
		return RoleCaredFor
	}
	return RelationshipRole(row.kind)
}

func validOrganisation(in OrganisationInput) (OrganisationInput, error) {
	var err error
	if in.Name, err = cleanText("name", in.Name, 1, maxOrganisationNameRunes); err != nil {
		return in, err
	}
	if in.Email = strings.TrimSpace(in.Email); in.Email != "" {
		emails, err := validEmails([]string{in.Email})
		if err != nil {
			return in, invalid("email", "email must be one address, with one @, of at most %d characters.", maxEmailBytes)
		}
		in.Email = emails[0]
	}
	if in.Phone = strings.TrimSpace(in.Phone); in.Phone != "" {
		if in.Phone, err = validPhone("phone", in.Phone); err != nil {
			return in, err
		}
	}
	if in.Website, err = cleanText("website", in.Website, 0, maxWebsiteRunes); err != nil {
		return in, err
	}
	if in.Website != "" {
		u, err := url.Parse(in.Website)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return in, invalid("website", "website must be an http or https address.")
		}
	}
	// Notes may run over several lines.
	in.Notes = strings.TrimSpace(in.Notes)
	if notes, err := cleanText("notes", strings.NewReplacer("\n", " ", "\r", " ", "\t", " ").Replace(in.Notes), 0, maxOrganisationNoteRunes); err != nil {
		return in, err
	} else if len(notes) != len(in.Notes) {
		return in, invalid("notes", "notes contains characters that are not allowed.")
	}
	return in, nil
}

func validRole(role string) (string, error) {
	return cleanText("role", role, 0, maxRoleRunes)
}

func nullable(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func toOrganisation(row contactsdb.Organisation) Organisation {
	deref := func(p *string) string {
		if p == nil {
			return ""
		}
		return *p
	}
	return Organisation{
		ID: row.ID, Name: row.Name, Email: deref(row.Email), Phone: deref(row.Phone), Website: deref(row.Website),
		Notes: row.Notes, CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt,
	}
}

// ListOrganisations returns one page of the tenant's organisations in name
// order, only those whose name contains the search text when query is not
// nil, and the cursor for the next page, "" on the last.
func (s *Service) ListOrganisations(ctx context.Context, user auth.User, m tenants.Membership, query *string, cursor string, limit int) ([]Organisation, string, error) {
	if err := allowed(m, tenants.PersonRead); err != nil {
		return nil, "", err
	}
	var pattern *string
	if query != nil {
		p, _, err := searchPatterns(*query)
		if err != nil {
			return nil, "", err
		}
		pattern = &p
	}
	after, err := decodeCursor(cursor)
	if err != nil {
		return nil, "", err
	}
	size := pageSize(limit)
	var (
		rows []contactsdb.Organisation
		next string
	)
	err = database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		var err error
		rows, err = contactsdb.New(tx).ListOrganisations(ctx, contactsdb.ListOrganisationsParams{
			Pattern: pattern, After: after, PageSize: int32(size) + 1, //nolint:gosec // size is at most MaxPageSize
		})
		if err != nil {
			return err
		}
		if len(rows) > size {
			rows = rows[:size]
			next = encodeCursor(rows[size-1].ID)
		}
		return nil
	})
	if err != nil {
		return nil, "", wrap("listing organisations", err)
	}
	out := make([]Organisation, len(rows))
	for i, row := range rows {
		out[i] = toOrganisation(row)
	}
	return out, next, nil
}

// CreateOrganisation adds an organisation.
func (s *Service) CreateOrganisation(ctx context.Context, user auth.User, m tenants.Membership, in OrganisationInput) (Organisation, error) {
	if err := allowed(m, tenants.PersonWrite); err != nil {
		return Organisation{}, err
	}
	in, err := validOrganisation(in)
	if err != nil {
		return Organisation{}, err
	}
	var out Organisation
	err = database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		row, err := contactsdb.New(tx).CreateOrganisation(ctx, contactsdb.CreateOrganisationParams{
			Name: in.Name, Email: nullable(in.Email), Phone: nullable(in.Phone), Website: nullable(in.Website), Notes: in.Notes,
		})
		if err != nil {
			return err
		}
		out = toOrganisation(row)
		return nil
	})
	if err != nil {
		return Organisation{}, wrap("adding an organisation", err)
	}
	return out, nil
}

// GetOrganisation returns a live organisation.
func (s *Service) GetOrganisation(ctx context.Context, user auth.User, m tenants.Membership, id uuid.UUID) (Organisation, error) {
	if err := allowed(m, tenants.PersonRead); err != nil {
		return Organisation{}, err
	}
	var out Organisation
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		row, err := contactsdb.New(tx).GetOrganisation(ctx, id)
		if err != nil {
			return notFoundIfNoRows(err)
		}
		out = toOrganisation(row)
		return nil
	})
	if err != nil {
		return Organisation{}, wrap("reading an organisation", err)
	}
	return out, nil
}

// UpdateOrganisation replaces an organisation's details.
func (s *Service) UpdateOrganisation(ctx context.Context, user auth.User, m tenants.Membership, id uuid.UUID, in OrganisationInput) (Organisation, error) {
	if err := allowed(m, tenants.PersonWrite); err != nil {
		return Organisation{}, err
	}
	in, err := validOrganisation(in)
	if err != nil {
		return Organisation{}, err
	}
	var out Organisation
	err = database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		row, err := contactsdb.New(tx).UpdateOrganisation(ctx, contactsdb.UpdateOrganisationParams{
			ID: id, Name: in.Name, Email: nullable(in.Email), Phone: nullable(in.Phone), Website: nullable(in.Website), Notes: in.Notes,
		})
		if err != nil {
			return notFoundIfNoRows(err)
		}
		out = toOrganisation(row)
		return nil
	})
	if err != nil {
		return Organisation{}, wrap("changing an organisation", err)
	}
	return out, nil
}

// DeleteOrganisation deletes an organisation and unlinks everyone from it.
// Recorded in the audit log with the number of people unlinked.
func (s *Service) DeleteOrganisation(ctx context.Context, user auth.User, m tenants.Membership, id uuid.UUID) error {
	if err := allowed(m, tenants.PersonDelete); err != nil {
		return err
	}
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := contactsdb.New(tx)
		if _, err := q.GetOrganisationForUpdate(ctx, id); err != nil {
			return notFoundIfNoRows(err)
		}
		if _, err := q.DeleteOrganisation(ctx, id); err != nil {
			return err
		}
		people, err := q.UnlinkEveryoneFrom(ctx, id)
		if err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.Event{
			TenantID: m.Tenant.ID, ActorUserID: user.ID,
			Action: "organisation.deleted", EntityType: "organisation", EntityID: id,
			Metadata: map[string]any{"people": people},
		})
	})
	return wrap("deleting an organisation", err)
}

// ListOrganisationPeople returns one page of the live people linked to a
// live organisation, and the cursor for the next page.
func (s *Service) ListOrganisationPeople(ctx context.Context, user auth.User, m tenants.Membership, id uuid.UUID, cursor string, limit int) ([]OrganisationPerson, string, error) {
	if err := allowed(m, tenants.PersonRead); err != nil {
		return nil, "", err
	}
	after, err := decodeCursor(cursor)
	if err != nil {
		return nil, "", err
	}
	size := pageSize(limit)
	var (
		out  []OrganisationPerson
		next string
	)
	err = database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := contactsdb.New(tx)
		if _, err := q.GetOrganisation(ctx, id); err != nil {
			return notFoundIfNoRows(err)
		}
		rows, err := q.ListOrganisationMembers(ctx, contactsdb.ListOrganisationMembersParams{
			OrganisationID: id, After: after, PageSize: int32(size) + 1, //nolint:gosec // size is at most MaxPageSize
		})
		if err != nil {
			return err
		}
		if len(rows) > size {
			rows = rows[:size]
			next = encodeCursor(rows[size-1].ID)
		}
		out = make([]OrganisationPerson, len(rows))
		for i, r := range rows {
			out[i] = OrganisationPerson{LinkID: r.ID, PersonID: r.PersonID, FirstName: r.FirstName, LastName: r.LastName, Role: r.Role}
		}
		return nil
	})
	if err != nil {
		return nil, "", wrap("listing an organisation's people", err)
	}
	return out, next, nil
}

// PersonOrganisations returns the organisations a live person is linked to.
func (s *Service) PersonOrganisations(ctx context.Context, user auth.User, m tenants.Membership, personID uuid.UUID) ([]PersonOrganisation, error) {
	if err := allowed(m, tenants.PersonRead); err != nil {
		return nil, err
	}
	var out []PersonOrganisation
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := contactsdb.New(tx)
		if _, err := q.GetPerson(ctx, personID); err != nil {
			return notFoundIfNoRows(err)
		}
		rows, err := q.ListOrganisationsOf(ctx, []uuid.UUID{personID})
		if err != nil {
			return err
		}
		out = make([]PersonOrganisation, len(rows))
		for i, r := range rows {
			out[i] = PersonOrganisation{ID: r.ID, OrganisationID: r.OrganisationID, OrganisationName: r.Name, Role: r.Role}
		}
		return nil
	})
	if err != nil {
		return nil, wrap("listing a person's organisations", err)
	}
	return out, nil
}

// LinkOrganisation links a person to an organisation, with their role
// there. A person is linked to an organisation once: again is
// ErrAlreadyLinked.
func (s *Service) LinkOrganisation(ctx context.Context, user auth.User, m tenants.Membership, personID, organisationID uuid.UUID, role string) (PersonOrganisation, error) {
	if err := allowed(m, tenants.PersonWrite); err != nil {
		return PersonOrganisation{}, err
	}
	if organisationID == uuid.Nil {
		return PersonOrganisation{}, required("organisation_id")
	}
	role, err := validRole(role)
	if err != nil {
		return PersonOrganisation{}, err
	}
	var out PersonOrganisation
	err = database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := contactsdb.New(tx)
		if _, err := q.GetPersonForUpdate(ctx, personID); err != nil {
			return notFoundIfNoRows(err)
		}
		org, err := q.GetOrganisation(ctx, organisationID)
		if errors.Is(err, pgx.ErrNoRows) {
			return invalid("organisation_id", "organisation_id is not one of this tenant's organisations.")
		}
		if err != nil {
			return err
		}
		row, err := q.LinkPersonToOrganisation(ctx, contactsdb.LinkPersonToOrganisationParams{
			PersonID: personID, OrganisationID: organisationID, Role: role,
		})
		if uniqueViolationOf(err, linkIndex) {
			return ErrAlreadyLinked
		}
		if err != nil {
			return err
		}
		out = PersonOrganisation{ID: row.ID, OrganisationID: org.ID, OrganisationName: org.Name, Role: row.Role}
		return nil
	})
	if err != nil {
		return PersonOrganisation{}, wrap("linking a person to an organisation", err)
	}
	return out, nil
}

// SetOrganisationRole changes a person's role at an organisation they are
// linked to.
func (s *Service) SetOrganisationRole(ctx context.Context, user auth.User, m tenants.Membership, personID, linkID uuid.UUID, role string) (PersonOrganisation, error) {
	if err := allowed(m, tenants.PersonWrite); err != nil {
		return PersonOrganisation{}, err
	}
	role, err := validRole(role)
	if err != nil {
		return PersonOrganisation{}, err
	}
	var out PersonOrganisation
	err = database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := contactsdb.New(tx)
		if _, err := q.GetPersonForUpdate(ctx, personID); err != nil {
			return notFoundIfNoRows(err)
		}
		row, err := q.SetLinkRole(ctx, contactsdb.SetLinkRoleParams{ID: linkID, PersonID: personID, Role: role})
		if err != nil {
			return notFoundIfNoRows(err)
		}
		org, err := q.GetOrganisation(ctx, row.OrganisationID)
		if err != nil {
			// A link to a deleted organisation was ended with it.
			return notFoundIfNoRows(err)
		}
		out = PersonOrganisation{ID: row.ID, OrganisationID: org.ID, OrganisationName: org.Name, Role: row.Role}
		return nil
	})
	if err != nil {
		return PersonOrganisation{}, wrap("changing a person's role at an organisation", err)
	}
	return out, nil
}

// UnlinkOrganisation ends one of a person's links to an organisation.
func (s *Service) UnlinkOrganisation(ctx context.Context, user auth.User, m tenants.Membership, personID, linkID uuid.UUID) error {
	if err := allowed(m, tenants.PersonWrite); err != nil {
		return err
	}
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := contactsdb.New(tx)
		if _, err := q.GetPersonForUpdate(ctx, personID); err != nil {
			return notFoundIfNoRows(err)
		}
		n, err := q.UnlinkPerson(ctx, contactsdb.UnlinkPersonParams{ID: linkID, PersonID: personID})
		if err != nil {
			return err
		}
		if n == 0 {
			return ErrNotFound
		}
		return nil
	})
	return wrap("unlinking a person from an organisation", err)
}

// Relationships returns the relationships a live person is in, with live
// people, as that person sees them.
func (s *Service) Relationships(ctx context.Context, user auth.User, m tenants.Membership, personID uuid.UUID) ([]Relationship, error) {
	if err := allowed(m, tenants.PersonRead); err != nil {
		return nil, err
	}
	var out []Relationship
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := contactsdb.New(tx)
		if _, err := q.GetPerson(ctx, personID); err != nil {
			return notFoundIfNoRows(err)
		}
		rows, err := q.ListRelationshipsOf(ctx, personID)
		if err != nil {
			return err
		}
		out = make([]Relationship, len(rows))
		for i, r := range rows {
			out[i] = Relationship{
				ID:    r.ID,
				Role:  roleFor(personID, stored{r.PersonID, r.OtherID, r.Kind}),
				Other: PersonName{ID: r.WithID, FirstName: r.FirstName, LastName: r.LastName},
			}
		}
		return nil
	})
	if err != nil {
		return nil, wrap("listing a person's relationships", err)
	}
	return out, nil
}

// Relate records that other is personID's role. The same relationship
// already recorded, either way round, is ErrAlreadyRelated.
func (s *Service) Relate(ctx context.Context, user auth.User, m tenants.Membership, personID, otherID uuid.UUID, role RelationshipRole) (Relationship, error) {
	if err := allowed(m, tenants.PersonWrite); err != nil {
		return Relationship{}, err
	}
	switch otherID {
	case uuid.Nil:
		return Relationship{}, required("person_id")
	case personID:
		return Relationship{}, invalid("person_id", "person_id is this person; a relationship is between two people.")
	}
	row, ok := store(personID, otherID, role)
	if !ok {
		return Relationship{}, invalid("role", "role must be partner, parent, child, sibling, relative, caregiver, cared_for, friend or colleague.")
	}
	var out Relationship
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := contactsdb.New(tx)
		// Lock both, in id order, so that two people relating each other
		// at once cannot deadlock.
		first, second := personID, otherID
		if strings.Compare(second.String(), first.String()) < 0 {
			first, second = second, first
		}
		people := map[uuid.UUID]contactsdb.Person{}
		for _, id := range []uuid.UUID{first, second} {
			p, err := q.GetPersonForUpdate(ctx, id)
			switch {
			case errors.Is(err, pgx.ErrNoRows) && id == personID:
				return ErrNotFound
			case errors.Is(err, pgx.ErrNoRows):
				return invalid("person_id", "person_id is not one of this tenant's people.")
			case err != nil:
				return err
			}
			people[id] = p
		}
		added, err := q.AddRelationship(ctx, contactsdb.AddRelationshipParams{PersonID: row.person, OtherID: row.other, Kind: row.kind})
		if uniqueViolationOf(err, relationshipIndex) {
			return ErrAlreadyRelated
		}
		if err != nil {
			return err
		}
		other := people[otherID]
		out = Relationship{ID: added.ID, Role: role, Other: PersonName{ID: other.ID, FirstName: other.FirstName, LastName: other.LastName}}
		return nil
	})
	if err != nil {
		return Relationship{}, wrap("relating two people", err)
	}
	return out, nil
}

// EndRelationship removes a relationship a person is in, for both people.
func (s *Service) EndRelationship(ctx context.Context, user auth.User, m tenants.Membership, personID, relationshipID uuid.UUID) error {
	if err := allowed(m, tenants.PersonWrite); err != nil {
		return err
	}
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := contactsdb.New(tx)
		if _, err := q.GetPerson(ctx, personID); err != nil {
			return notFoundIfNoRows(err)
		}
		n, err := q.EndRelationship(ctx, contactsdb.EndRelationshipParams{ID: relationshipID, Person: personID})
		if err != nil {
			return err
		}
		if n == 0 {
			return ErrNotFound
		}
		return nil
	})
	return wrap("removing a relationship", err)
}

// mergeConnections moves the duplicate's organisation links and
// relationships to the kept person, inside a merge. Links to an
// organisation the kept person is already linked to are ended; a
// relationship between the two of them, or one the kept person already
// has, is ended too.
func mergeConnections(ctx context.Context, q *contactsdb.Queries, keepID, duplicateID uuid.UUID) error {
	if err := q.MoveOrganisationLinks(ctx, contactsdb.MoveOrganisationLinksParams{IntoPerson: keepID, FromPerson: duplicateID}); err != nil {
		return err
	}
	if err := q.EndOrganisationLinksOf(ctx, duplicateID); err != nil {
		return err
	}
	rows, err := q.ListLiveRelationshipsInvolving(ctx, duplicateID)
	if err != nil {
		return err
	}
	for _, r := range rows {
		if err := q.EndRelationshipByID(ctx, r.ID); err != nil {
			return err
		}
		self, other := r.PersonID, r.OtherID
		if self == duplicateID {
			self = keepID
		}
		if other == duplicateID {
			other = keepID
		}
		if self == other {
			continue // between the two people being merged
		}
		// Store it again the right way round, which may change for the
		// kinds that read the same both ways.
		row, _ := store(other, self, roleFor(other, stored{self, other, r.Kind}))
		if err := q.AddRelationshipIfMissing(ctx, contactsdb.AddRelationshipIfMissingParams{
			PersonID: row.person, OtherID: row.other, Kind: row.kind,
		}); err != nil {
			return err
		}
	}
	return nil
}
