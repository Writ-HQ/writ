package cases

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/audit"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/cases/casesdb"
	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

// The unique index that keeps live topic names unique in a tenant.
const topicNameIndex = "case_topics_name_key"

// ListTopics returns one page of the tenant's topics in name order.
func (s *Service) ListTopics(ctx context.Context, user auth.User, m tenants.Membership, cursor string, limit int) ([]Topic, string, error) {
	if err := allowed(m, tenants.CaseRead); err != nil {
		return nil, "", err
	}
	after, err := decodeCursor(cursor)
	if err != nil {
		return nil, "", err
	}
	size := pageSize(limit)
	var (
		rows []casesdb.CaseTopic
		next string
	)
	err = database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		var err error
		rows, err = casesdb.New(tx).ListTopics(ctx, casesdb.ListTopicsParams{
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
		return nil, "", wrap("listing topics", err)
	}
	out := make([]Topic, len(rows))
	for i, row := range rows {
		out[i] = toTopic(row)
	}
	return out, next, nil
}

// CreateTopic makes a topic. A name in use, ignoring case, is
// ErrTopicNameTaken.
func (s *Service) CreateTopic(ctx context.Context, user auth.User, m tenants.Membership, name string) (Topic, error) {
	if err := allowed(m, tenants.CaseWrite); err != nil {
		return Topic{}, err
	}
	name, err := cleanText("name", name, 1, maxTopicRunes, false)
	if err != nil {
		return Topic{}, err
	}
	var out Topic
	err = database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		row, err := casesdb.New(tx).CreateTopic(ctx, name)
		if uniqueViolationOf(err, topicNameIndex) {
			return ErrTopicNameTaken
		}
		if err != nil {
			return err
		}
		out = toTopic(row)
		return nil
	})
	if err != nil {
		return Topic{}, wrap("making a topic", err)
	}
	return out, nil
}

// RenameTopic renames a topic, for every case filed under it. Recorded in
// the audit log.
func (s *Service) RenameTopic(ctx context.Context, user auth.User, m tenants.Membership, id uuid.UUID, name string) (Topic, error) {
	if err := allowed(m, tenants.TopicManage); err != nil {
		return Topic{}, err
	}
	name, err := cleanText("name", name, 1, maxTopicRunes, false)
	if err != nil {
		return Topic{}, err
	}
	var out Topic
	err = database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := casesdb.New(tx)
		current, err := q.GetTopicForUpdate(ctx, id)
		if err != nil {
			return notFoundIfNoRows(err)
		}
		if current.Name == name {
			out = toTopic(current)
			return nil
		}
		row, err := q.RenameTopic(ctx, casesdb.RenameTopicParams{ID: id, Name: name})
		if uniqueViolationOf(err, topicNameIndex) {
			return ErrTopicNameTaken
		}
		if err != nil {
			return err
		}
		out = toTopic(row)
		return audit.Record(ctx, tx, audit.Event{
			TenantID: m.Tenant.ID, ActorUserID: user.ID, Action: "topic.renamed", EntityType: "case_topic", EntityID: id,
		})
	})
	if err != nil {
		return Topic{}, wrap("renaming a topic", err)
	}
	return out, nil
}

// DeleteTopic takes a topic off the list to choose from. Cases filed under
// it keep it. Recorded in the audit log.
func (s *Service) DeleteTopic(ctx context.Context, user auth.User, m tenants.Membership, id uuid.UUID) error {
	if err := allowed(m, tenants.TopicManage); err != nil {
		return err
	}
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		n, err := casesdb.New(tx).DeleteTopic(ctx, id)
		if err != nil {
			return err
		}
		if n != 1 {
			return ErrNotFound
		}
		return audit.Record(ctx, tx, audit.Event{
			TenantID: m.Tenant.ID, ActorUserID: user.ID, Action: "topic.deleted", EntityType: "case_topic", EntityID: id,
		})
	})
	return wrap("deleting a topic", err)
}

func toTopic(row casesdb.CaseTopic) Topic {
	return Topic{ID: row.ID, Name: row.Name, CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt}
}

// CreateTopicTx makes a topic inside tx, a transaction acting as a tenant,
// and returns its id: for a new workspace's starter set (decision 0066),
// made in the transaction that creates the workspace. The caller has
// checked who may.
func CreateTopicTx(ctx context.Context, tx pgx.Tx, name string) (uuid.UUID, error) {
	name, err := cleanText("name", name, 1, maxTopicRunes, false)
	if err != nil {
		return uuid.Nil, err
	}
	row, err := casesdb.New(tx).CreateTopic(ctx, name)
	if err != nil {
		return uuid.Nil, wrap("making a starter topic", err)
	}
	return row.ID, nil
}
