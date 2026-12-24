package contacts

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/Writ-HQ/writ/api/internal/audit"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/contacts/contactsdb"
	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

// ListFilter is a list's saved filter. Every part is optional and the
// parts combine; the empty filter matches everyone. It names tags and
// fields by id and never names a person. Its JSON form is what the
// database stores.
type ListFilter struct {
	// TagIDs keeps people with at least one of the tags.
	TagIDs []uuid.UUID `json:"tag_ids,omitempty"`
	// Language is "en", "fr" or "unknown"; empty for any.
	Language string `json:"language,omitempty"`
	// Consent keeps people whose consent now on a channel is a status.
	Consent *ConsentCondition `json:"consent,omitempty"`
	// City keeps people whose household is in the city, ignoring case.
	City string `json:"city,omitempty"`
	// PostalPrefix keeps people whose household's postal code starts
	// with it, such as the three characters of a Canadian area ("K1A").
	PostalPrefix string `json:"postal_prefix,omitempty"`
	// DistrictID keeps people whose household is in this riding, as Writ
	// placed it on the map (decision 0075). People not placed are not in
	// any riding.
	DistrictID *uuid.UUID `json:"district_id,omitempty"`
	// Fields keeps people with every one of these values.
	Fields []FieldCondition `json:"fields,omitempty"`
	// HasEmail and HasPhone keep people with (true) or without (false)
	// an email address or phone number.
	HasEmail *bool `json:"has_email,omitempty"`
	HasPhone *bool `json:"has_phone,omitempty"`
}

// ConsentCondition is a channel and a status.
type ConsentCondition struct {
	Channel Channel       `json:"channel"`
	Status  ConsentStatus `json:"status"`
}

// FieldCondition is a field and the value people must have in it.
type FieldCondition struct {
	FieldID uuid.UUID       `json:"field_id"`
	Value   json.RawMessage `json:"value"`
}

// List is a list that updates itself.
type List struct {
	ID     uuid.UUID
	Name   string
	Filter ListFilter
	// Assignees are the members it is assigned to.
	Assignees []Assignee
	// AssigneesVersion goes up by one each time the assignees change.
	AssigneesVersion int32
	CreatedAt        time.Time
	UpdatedAt        time.Time
}

// Assignee is a member a list is assigned to.
type Assignee struct {
	ID uuid.UUID
	// DisplayName is empty for someone no longer on the team.
	DisplayName string
}

const (
	// MaxListName is the longest list name, in characters.
	MaxListName         = 80
	maxFilterTags       = 50
	maxFilterFields     = 10
	maxPostalPrefixLen  = 6
	maxAssignees        = 100
	listNameIndex       = "lists_name_key"
	listFilterLanguages = "en, fr or unknown"
)

// ListLists returns one page of lists in name order: all of them for a
// member who may manage lists, otherwise only those assigned to them.
func (s *Service) ListLists(ctx context.Context, user auth.User, m tenants.Membership, cursor string, limit int) ([]List, string, error) {
	if err := allowed(m, tenants.ListRead); err != nil {
		return nil, "", err
	}
	after, err := decodeCursor(cursor)
	if err != nil {
		return nil, "", err
	}
	size := pageSize(limit)
	params := contactsdb.ListListsParams{After: after, PageSize: int32(size) + 1} //nolint:gosec // size is at most MaxPageSize
	if !m.Role.Can(tenants.ListManage) {
		params.OnlyAssignedTo = uuid.NullUUID{UUID: user.ID, Valid: true}
	}
	var (
		out  []List
		next string
	)
	err = database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := contactsdb.New(tx)
		rows, err := q.ListLists(ctx, params)
		if err != nil {
			return err
		}
		if len(rows) > size {
			rows = rows[:size]
			next = encodeCursor(rows[size-1].ID)
		}
		out, err = toLists(ctx, tx, q, rows)
		return err
	})
	if err != nil {
		return nil, "", wrap("listing lists", err)
	}
	return out, next, nil
}

// GetList returns a list. A member who may not manage lists gets
// ErrNotFound for a list not assigned to them.
func (s *Service) GetList(ctx context.Context, user auth.User, m tenants.Membership, id uuid.UUID) (List, error) {
	if err := allowed(m, tenants.ListRead); err != nil {
		return List{}, err
	}
	var out List
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := contactsdb.New(tx)
		row, err := readableList(ctx, q, user, m, id)
		if err != nil {
			return err
		}
		lists, err := toLists(ctx, tx, q, []contactsdb.List{row})
		if err != nil {
			return err
		}
		out = lists[0]
		return nil
	})
	if err != nil {
		return List{}, wrap("reading a list", err)
	}
	return out, nil
}

// CreateList makes a list. A name in use, ignoring case, is
// ErrListNameTaken.
func (s *Service) CreateList(ctx context.Context, user auth.User, m tenants.Membership, name string, f ListFilter) (List, error) {
	var out List
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		var err error
		out, err = s.CreateListTx(ctx, tx, user, m, name, f)
		return err
	})
	if err != nil {
		return List{}, wrap("making a list", err)
	}
	return out, nil
}

// CreateListTx is CreateList inside the caller's tenant transaction,
// which cannot go on after ErrListNameTaken.
func (s *Service) CreateListTx(ctx context.Context, tx pgx.Tx, user auth.User, m tenants.Membership, name string, f ListFilter) (List, error) {
	if err := allowed(m, tenants.ListManage); err != nil {
		return List{}, err
	}
	name, err := cleanText("name", name, 1, MaxListName)
	if err != nil {
		return List{}, err
	}
	q := contactsdb.New(tx)
	encoded, err := validListFilter(ctx, q, f)
	if err != nil {
		return List{}, err
	}
	row, err := q.CreateList(ctx, contactsdb.CreateListParams{
		Name: name, Filter: encoded, CreatedBy: uuid.NullUUID{UUID: user.ID, Valid: true},
	})
	if uniqueViolationOf(err, listNameIndex) {
		return List{}, ErrListNameTaken
	}
	if err != nil {
		return List{}, err
	}
	lists, err := toLists(ctx, tx, q, []contactsdb.List{row})
	if err != nil {
		return List{}, err
	}
	return lists[0], nil
}

// UpdateList renames a list or replaces its filter; nil parts stay.
func (s *Service) UpdateList(ctx context.Context, user auth.User, m tenants.Membership, id uuid.UUID, name *string, f *ListFilter) (List, error) {
	if err := allowed(m, tenants.ListManage); err != nil {
		return List{}, err
	}
	if name == nil && f == nil {
		return List{}, &InvalidError{Field: "name", Required: true, Message: "Send name, filter, or both."}
	}
	if name != nil {
		clean, err := cleanText("name", *name, 1, MaxListName)
		if err != nil {
			return List{}, err
		}
		name = &clean
	}
	var out List
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := contactsdb.New(tx)
		current, err := q.GetListForUpdate(ctx, id)
		if err != nil {
			return notFoundIfNoRows(err)
		}
		params := contactsdb.UpdateListParams{ID: id, Name: current.Name, Filter: current.Filter}
		if name != nil {
			params.Name = *name
		}
		if f != nil {
			if params.Filter, err = validListFilter(ctx, q, *f); err != nil {
				return err
			}
		}
		row, err := q.UpdateList(ctx, params)
		if uniqueViolationOf(err, listNameIndex) {
			return ErrListNameTaken
		}
		if err != nil {
			return err
		}
		lists, err := toLists(ctx, tx, q, []contactsdb.List{row})
		if err != nil {
			return err
		}
		out = lists[0]
		return nil
	})
	if err != nil {
		return List{}, wrap("changing a list", err)
	}
	return out, nil
}

// DeleteList deletes a list, and with it everyone's access through it.
// Nobody's details change. Recorded in the audit log.
func (s *Service) DeleteList(ctx context.Context, user auth.User, m tenants.Membership, id uuid.UUID) error {
	if err := allowed(m, tenants.ListManage); err != nil {
		return err
	}
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		n, err := contactsdb.New(tx).DeleteList(ctx, id)
		if err != nil {
			return err
		}
		if n != 1 {
			return ErrNotFound
		}
		return audit.Record(ctx, tx, audit.Event{
			TenantID: m.Tenant.ID, ActorUserID: user.ID, Action: "list.deleted", EntityType: "list", EntityID: id,
		})
	})
	return wrap("deleting a list", err)
}

// SetAssignees makes the list assigned to exactly these members, each an
// active member of the tenant. Assigning a list to a volunteer lets them
// read the people in it, so every change is recorded in the audit log,
// with ids only.
//
// version is the AssigneesVersion the caller chose from (at least 1);
// when the list has moved on since, nothing changes and the error is
// ErrConflict.
//
// The team is held (tenants.HoldTeam) for the whole transaction, before
// the list is locked: a member being removed meanwhile is either gone
// before the check, or removed after this commits, when the removal
// takes them off this list too.
func (s *Service) SetAssignees(ctx context.Context, user auth.User, m tenants.Membership, id uuid.UUID, userIDs []uuid.UUID, version int32) (List, error) {
	if err := allowed(m, tenants.ListManage); err != nil {
		return List{}, err
	}
	if version < 1 {
		return List{}, invalid("version", "version must be the list's assignees_version, which is at least 1.")
	}
	if len(userIDs) > maxAssignees {
		return List{}, invalid("user_ids", "A list can be assigned to at most %d members.", maxAssignees)
	}
	want := make(map[uuid.UUID]bool, len(userIDs))
	for i, uid := range userIDs {
		if want[uid] {
			return List{}, invalid(fmt.Sprintf("user_ids[%d]", i), "user_ids[%d] repeats a member already in the list.", i)
		}
		want[uid] = true
	}
	var out List
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		if err := tenants.HoldTeam(ctx, tx); err != nil {
			if errors.Is(err, tenants.ErrNotFound) {
				return ErrNotFound
			}
			return err
		}
		q := contactsdb.New(tx)
		row, err := q.GetListForUpdate(ctx, id)
		if err != nil {
			return notFoundIfNoRows(err)
		}
		if row.AssigneesVersion != version {
			return ErrConflict
		}
		roles, err := tenants.ActiveRoles(ctx, tx, userIDs)
		if err != nil {
			return err
		}
		for i, uid := range userIDs {
			if _, ok := roles[uid]; !ok {
				return invalid(fmt.Sprintf("user_ids[%d]", i), "user_ids[%d] is not an active member of the team.", i)
			}
		}
		current, err := q.ListAssignees(ctx, []uuid.UUID{id})
		if err != nil {
			return err
		}
		have := make(map[uuid.UUID]bool, len(current))
		var removed, added []uuid.UUID
		for _, a := range current {
			have[a.UserID] = true
			if !want[a.UserID] {
				removed = append(removed, a.UserID)
			}
		}
		for _, uid := range userIDs {
			if !have[uid] {
				added = append(added, uid)
			}
		}
		if len(removed) > 0 {
			if err := q.Unassign(ctx, contactsdb.UnassignParams{ListID: id, UserIds: removed}); err != nil {
				return err
			}
		}
		for _, uid := range added {
			if err := q.Assign(ctx, contactsdb.AssignParams{ListID: id, UserID: uid}); err != nil {
				return err
			}
		}
		if len(added)+len(removed) > 0 {
			if row, err = q.BumpAssigneesVersion(ctx, id); err != nil {
				return err
			}
			if err := audit.Record(ctx, tx, audit.Event{
				TenantID: m.Tenant.ID, ActorUserID: user.ID, Action: "list.assignees_changed", EntityType: "list", EntityID: id,
				Metadata: map[string]any{"added": orEmpty(added), "removed": orEmpty(removed)},
			}); err != nil {
				return err
			}
		}
		lists, err := toLists(ctx, tx, q, []contactsdb.List{row})
		if err != nil {
			return err
		}
		out = lists[0]
		return nil
	})
	if err != nil {
		return List{}, wrap("assigning a list", err)
	}
	return out, nil
}

// PeopleInList returns one page of the people a list matches now, in the
// people list's order. A member who may not manage lists may read only
// the lists assigned to them.
func (s *Service) PeopleInList(ctx context.Context, user auth.User, m tenants.Membership, id uuid.UUID, cursor string, limit int) ([]Person, string, error) {
	if err := allowed(m, tenants.ListRead); err != nil {
		return nil, "", err
	}
	after, err := decodeCursor(cursor)
	if err != nil {
		return nil, "", err
	}
	var f ListFilter
	err = database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		row, err := readableList(ctx, contactsdb.New(tx), user, m, id)
		if err != nil {
			return err
		}
		return json.Unmarshal(row.Filter, &f)
	})
	if err != nil {
		return nil, "", wrap("reading a list", err)
	}
	size := pageSize(limit)
	params, err := filterParams(f)
	if err != nil {
		return nil, "", err
	}
	params.After, params.PageSize = after, int32(size)+1 //nolint:gosec // size is at most MaxPageSize
	return s.listPeople(ctx, user, m, params, size)
}

// readableList returns a live list the member may read: any, for one who
// may manage lists; one assigned to them, for anyone else. Anything else
// is ErrNotFound, so a volunteer cannot learn which other lists exist.
func readableList(ctx context.Context, q *contactsdb.Queries, user auth.User, m tenants.Membership, id uuid.UUID) (contactsdb.List, error) {
	row, err := q.GetList(ctx, id)
	if err != nil {
		return contactsdb.List{}, notFoundIfNoRows(err)
	}
	if m.Role.Can(tenants.ListManage) {
		return row, nil
	}
	assigned, err := q.IsAssigned(ctx, contactsdb.IsAssignedParams{ListID: id, UserID: user.ID})
	if err != nil {
		return contactsdb.List{}, err
	}
	if !assigned {
		return contactsdb.List{}, ErrNotFound
	}
	return row, nil
}

// validListFilter checks a filter against the tenant's tags and fields
// and returns it as it is stored, normalised.
func validListFilter(ctx context.Context, q *contactsdb.Queries, f ListFilter) ([]byte, error) {
	if len(f.TagIDs) > maxFilterTags {
		return nil, invalid("filter.tag_ids", "A filter can name at most %d tags.", maxFilterTags)
	}
	seen := map[uuid.UUID]bool{}
	for i, id := range f.TagIDs {
		if seen[id] {
			return nil, invalid(fmt.Sprintf("filter.tag_ids[%d]", i), "filter.tag_ids[%d] repeats a tag.", i)
		}
		seen[id] = true
	}
	if len(f.TagIDs) > 0 {
		live, err := q.CountLiveTags(ctx, f.TagIDs)
		if err != nil {
			return nil, err
		}
		if live != int64(len(f.TagIDs)) {
			return nil, invalid("filter.tag_ids", "filter.tag_ids contains an id that is not one of this tenant's tags.")
		}
	} else {
		f.TagIDs = nil
	}
	switch f.Language {
	case "", "en", "fr", "unknown":
	default:
		return nil, invalid("filter.language", "filter.language must be %s.", listFilterLanguages)
	}
	if f.Consent != nil {
		switch f.Consent.Channel {
		case ChannelEmail, ChannelSMS, ChannelPhone, ChannelMail:
		default:
			return nil, invalid("filter.consent.channel", "filter.consent.channel must be email, sms, phone or mail.")
		}
		switch f.Consent.Status {
		case OptedIn, OptedOut, NotAsked:
		default:
			return nil, invalid("filter.consent.status", "filter.consent.status must be opted_in, opted_out or not_asked.")
		}
	}
	city, err := cleanText("filter.city", f.City, 0, maxCityRunes)
	if err != nil {
		return nil, err
	}
	f.City = city
	prefix := strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(f.PostalPrefix), " ", ""))
	if len(prefix) > maxPostalPrefixLen || strings.ContainsFunc(prefix, func(r rune) bool {
		return (r < 'A' || r > 'Z') && !unicode.IsDigit(r)
	}) {
		return nil, invalid("filter.postal_prefix", "filter.postal_prefix must be up to %d letters and digits.", maxPostalPrefixLen)
	}
	f.PostalPrefix = prefix
	if f.DistrictID != nil {
		known, err := q.DistrictKnown(ctx, *f.DistrictID)
		if err != nil {
			return nil, err
		}
		if !known {
			return nil, invalid("filter.district_id", "filter.district_id is not a riding Writ knows.")
		}
	}

	if len(f.Fields) > maxFilterFields {
		return nil, invalid("filter.fields", "A filter can name at most %d fields.", maxFilterFields)
	}
	if len(f.Fields) > 0 {
		ids := make([]uuid.UUID, len(f.Fields))
		for i, c := range f.Fields {
			if seen[c.FieldID] {
				return nil, invalid(fmt.Sprintf("filter.fields[%d].field_id", i), "filter.fields[%d] repeats a field.", i)
			}
			seen[c.FieldID] = true
			ids[i] = c.FieldID
		}
		rows, err := q.ListFieldsByID(ctx, ids)
		if err != nil {
			return nil, err
		}
		fields := make(map[uuid.UUID]contactsdb.CustomField, len(rows))
		for _, row := range rows {
			fields[row.ID] = row
		}
		for i, c := range f.Fields {
			name := fmt.Sprintf("filter.fields[%d]", i)
			field, ok := fields[c.FieldID]
			if !ok {
				return nil, invalid(name+".field_id", "%s.field_id is not one of this tenant's fields.", name)
			}
			value, err := validFieldValue(name+".value", FieldKind(field.Kind), field.Options, c.Value)
			if err != nil {
				return nil, err
			}
			if value == nil {
				return nil, required(name + ".value")
			}
			f.Fields[i].Value = value
		}
	} else {
		f.Fields = nil
	}
	return json.Marshal(f)
}

// filterParams turns a stored filter into ListPeople's parameters.
func filterParams(f ListFilter) (contactsdb.ListPeopleParams, error) {
	var p contactsdb.ListPeopleParams
	if len(f.TagIDs) > 0 {
		p.TagIds = f.TagIDs
	}
	switch f.Language {
	case "":
	case "unknown":
		p.FilterLanguage = true
	default:
		p.FilterLanguage = true
		p.Language = &f.Language
	}
	if f.Consent != nil {
		channel, status := string(f.Consent.Channel), string(f.Consent.Status)
		p.ConsentChannel, p.ConsentStatus = &channel, &status
	}
	if f.City != "" {
		p.City = &f.City
	}
	if f.PostalPrefix != "" {
		p.PostalPrefix = &f.PostalPrefix
	}
	if f.DistrictID != nil {
		p.DistrictID = uuid.NullUUID{UUID: *f.DistrictID, Valid: true}
	}
	if len(f.Fields) > 0 {
		encoded, err := json.Marshal(f.Fields)
		if err != nil {
			return p, err
		}
		p.FieldConditions = encoded
	}
	if f.HasEmail != nil {
		p.HasEmail = pgtype.Bool{Bool: *f.HasEmail, Valid: true}
	}
	if f.HasPhone != nil {
		p.HasPhone = pgtype.Bool{Bool: *f.HasPhone, Valid: true}
	}
	return p, nil
}

func toLists(ctx context.Context, tx pgx.Tx, q *contactsdb.Queries, rows []contactsdb.List) ([]List, error) {
	ids := make([]uuid.UUID, len(rows))
	for i, row := range rows {
		ids[i] = row.ID
	}
	assignments, err := q.ListAssignees(ctx, ids)
	if err != nil {
		return nil, err
	}
	var userIDs []uuid.UUID
	byList := map[uuid.UUID][]uuid.UUID{}
	for _, a := range assignments {
		byList[a.ListID] = append(byList[a.ListID], a.UserID)
		userIDs = append(userIDs, a.UserID)
	}
	team, err := auth.People(ctx, tx, userIDs)
	if err != nil {
		return nil, err
	}
	out := make([]List, len(rows))
	for i, row := range rows {
		l := List{ID: row.ID, Name: row.Name, AssigneesVersion: row.AssigneesVersion, CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt, Assignees: []Assignee{}}
		if err := json.Unmarshal(row.Filter, &l.Filter); err != nil {
			return nil, errors.New("contacts: a stored list filter does not decode")
		}
		for _, uid := range byList[row.ID] {
			l.Assignees = append(l.Assignees, Assignee{ID: uid, DisplayName: team[uid].DisplayName})
		}
		out[i] = l
	}
	return out, nil
}

// UnassignMember takes a member who left or was removed off every list in
// the tenant, inside tx (a tenants.MemberRemovedHook), so that being
// invited again does not bring their lists back. Each list they were on
// moves its assignees_version on, so a change chosen from the old set is
// refused (ErrConflict) and read again. The removal's own audit event
// records it.
func UnassignMember(ctx context.Context, tx pgx.Tx, userID uuid.UUID) error {
	q := contactsdb.New(tx)
	lists, err := q.UnassignUser(ctx, userID)
	if err != nil || len(lists) == 0 {
		return err
	}
	return q.BumpAssigneesVersions(ctx, lists)
}
