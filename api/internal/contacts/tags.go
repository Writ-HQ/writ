package contacts

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/audit"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/contacts/contactsdb"
	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

// The unique index that keeps tag names unique in a tenant.
const tagNameIndex = "tags_name_key"

// ListTags returns one page of the tenant's tags in name order and the
// cursor for the next page, "" on the last.
func (s *Service) ListTags(ctx context.Context, user auth.User, m tenants.Membership, cursor string, limit int) ([]Tag, string, error) {
	if err := allowed(m, tenants.PersonRead); err != nil {
		return nil, "", err
	}
	after, err := decodeCursor(cursor)
	if err != nil {
		return nil, "", err
	}
	size := pageSize(limit)

	var (
		rows []contactsdb.Tag
		next string
	)
	err = database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		var err error
		rows, err = contactsdb.New(tx).ListTags(ctx, contactsdb.ListTagsParams{
			After: after, PageSize: int32(size) + 1, //nolint:gosec // size is at most MaxPageSize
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
		return nil, "", wrap("listing tags", err)
	}
	out := make([]Tag, len(rows))
	for i, row := range rows {
		out[i] = toTag(row)
	}
	return out, next, nil
}

// CreateTag makes a tag. A name the tenant already uses, ignoring case,
// is ErrTagNameTaken.
func (s *Service) CreateTag(ctx context.Context, user auth.User, m tenants.Membership, name string) (Tag, error) {
	if err := allowed(m, tenants.PersonWrite); err != nil {
		return Tag{}, err
	}
	name, err := validTagName(name)
	if err != nil {
		return Tag{}, err
	}
	var out Tag
	err = database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		row, err := contactsdb.New(tx).CreateTag(ctx, name)
		if uniqueViolationOf(err, tagNameIndex) {
			return ErrTagNameTaken
		}
		if err != nil {
			return err
		}
		out = toTag(row)
		return nil
	})
	if err != nil {
		return Tag{}, wrap("making a tag", err)
	}
	return out, nil
}

// RenameTag renames a tag, which changes it on everyone who has it.
// Recorded in the audit log, without the names.
func (s *Service) RenameTag(ctx context.Context, user auth.User, m tenants.Membership, id uuid.UUID, name string) (Tag, error) {
	if err := allowed(m, tenants.TagManage); err != nil {
		return Tag{}, err
	}
	name, err := validTagName(name)
	if err != nil {
		return Tag{}, err
	}
	var out Tag
	err = database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := contactsdb.New(tx)
		current, err := q.GetTagForUpdate(ctx, id)
		if err != nil {
			return notFoundIfNoRows(err)
		}
		if current.Name == name {
			out = toTag(current)
			return nil
		}
		row, err := q.RenameTag(ctx, contactsdb.RenameTagParams{ID: id, Name: name})
		if uniqueViolationOf(err, tagNameIndex) {
			return ErrTagNameTaken
		}
		if err != nil {
			return err
		}
		out = toTag(row)
		return audit.Record(ctx, tx, audit.Event{
			TenantID: m.Tenant.ID, ActorUserID: user.ID,
			Action: "tag.renamed", EntityType: "tag", EntityID: id,
		})
	})
	if err != nil {
		return Tag{}, wrap("renaming a tag", err)
	}
	return out, nil
}

// DeleteTag deletes a tag and takes it off everyone who has it. Recorded
// in the audit log with the number of people it was taken off.
func (s *Service) DeleteTag(ctx context.Context, user auth.User, m tenants.Membership, id uuid.UUID) error {
	if err := allowed(m, tenants.TagManage); err != nil {
		return err
	}
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := contactsdb.New(tx)
		if _, err := q.GetTagForUpdate(ctx, id); err != nil {
			return notFoundIfNoRows(err)
		}
		if _, err := q.DeleteTag(ctx, id); err != nil {
			return err
		}
		people, err := q.RemoveTagFromEveryone(ctx, id)
		if err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.Event{
			TenantID: m.Tenant.ID, ActorUserID: user.ID,
			Action: "tag.deleted", EntityType: "tag", EntityID: id,
			Metadata: map[string]any{"people": people},
		})
	})
	return wrap("deleting a tag", err)
}

// setTags makes a person's tags exactly want, which must be the tenant's
// live tags. The caller holds the person's lock.
func setTags(ctx context.Context, q *contactsdb.Queries, personID uuid.UUID, want []uuid.UUID) error {
	have, err := q.ListTagIDsOf(ctx, personID)
	if err != nil {
		return err
	}
	keep := make(map[uuid.UUID]bool, len(have))
	for _, id := range have {
		keep[id] = true
	}
	var add, remove []uuid.UUID
	wanted := make(map[uuid.UUID]bool, len(want))
	for _, id := range want {
		wanted[id] = true
		if !keep[id] {
			add = append(add, id)
		}
	}
	for _, id := range have {
		if !wanted[id] {
			remove = append(remove, id)
		}
	}

	if len(add) > 0 {
		live, err := q.CountLiveTags(ctx, add)
		if err != nil {
			return err
		}
		if live != int64(len(add)) {
			return invalid("tag_ids", "tag_ids contains an id that is not one of this tenant's tags.")
		}
	}
	if len(remove) > 0 {
		if err := q.RemovePersonTags(ctx, contactsdb.RemovePersonTagsParams{PersonID: personID, TagIds: remove}); err != nil {
			return err
		}
	}
	for _, id := range add {
		if err := q.AddPersonTag(ctx, contactsdb.AddPersonTagParams{PersonID: personID, TagID: id}); err != nil {
			return fmt.Errorf("tagging a person: %w", err)
		}
	}
	return nil
}

func toTag(row contactsdb.Tag) Tag {
	return Tag{ID: row.ID, Name: row.Name, CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt}
}

// CreateTagTx makes a tag inside tx, a transaction acting as a tenant, and
// returns its id: for a new workspace's starter set (decision 0066), made
// in the transaction that creates the workspace. The caller has checked
// who may.
func CreateTagTx(ctx context.Context, tx pgx.Tx, name string) (uuid.UUID, error) {
	name, err := validTagName(name)
	if err != nil {
		return uuid.Nil, err
	}
	row, err := contactsdb.New(tx).CreateTag(ctx, name)
	if err != nil {
		return uuid.Nil, wrap("making a starter tag", err)
	}
	return row.ID, nil
}
