package messaging

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/messaging/messagingdb"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

// MaxTemplates is how many live templates a tenant may have.
const MaxTemplates = 100

// ErrTooManyTemplates means the tenant has MaxTemplates templates already.
var ErrTooManyTemplates = errors.New("messaging: too many templates")

// Template is text a new mailing can start from (decision 0050). Starting
// from one copies its text; nothing links the two afterwards.
type Template struct {
	ID   uuid.UUID
	Name string
	// EN and FR are nil for a language not written; at least one is set.
	EN, FR    *Content
	CreatedBy uuid.UUID
	UpdatedBy uuid.UUID
	CreatedAt time.Time
	UpdatedAt time.Time
}

// NewTemplate is a template to save: from text, or from a mailing's text
// (MailingID), not both.
type NewTemplate struct {
	Name      string
	EN, FR    *Content
	MailingID uuid.UUID
}

// TemplatePatch changes a template. Nil fields are left alone; the Clear
// fields remove a language.
type TemplatePatch struct {
	Name             *string
	EN, FR           *Content
	ClearEN, ClearFR bool
}

// CreateTemplate saves a template. Owners, admins and staff, as for drafts.
func (s *Service) CreateTemplate(ctx context.Context, user auth.User, m tenants.Membership, n NewTemplate) (Template, error) {
	if err := allowed(m, tenants.MailingWrite); err != nil {
		return Template{}, err
	}
	if n.MailingID != uuid.Nil && (n.EN != nil || n.FR != nil) {
		return Template{}, invalid("mailing_id", "Send mailing_id, or en and fr, not both.")
	}
	n.Name = strings.TrimSpace(n.Name)
	var out Template
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := messagingdb.New(tx)
		count, err := q.CountLiveTemplates(ctx)
		if err != nil {
			return err
		}
		if count >= MaxTemplates {
			return ErrTooManyTemplates
		}
		if n.MailingID != uuid.Nil {
			row, err := q.GetMailing(ctx, n.MailingID)
			if errors.Is(err, pgx.ErrNoRows) {
				return invalid("mailing_id", "mailing_id is not one of this tenant's mailings.")
			}
			if err != nil {
				return err
			}
			ml := toMailing(row, nil)
			n.EN, n.FR = ml.EN, ml.FR
		}
		if err := validTemplate(n.Name, n.EN, n.FR); err != nil {
			return err
		}
		enS, enB := contentArgs(n.EN)
		frS, frB := contentArgs(n.FR)
		row, err := q.CreateTemplate(ctx, messagingdb.CreateTemplateParams{
			Name: n.Name, SubjectEn: enS, BodyEn: enB, SubjectFr: frS, BodyFr: frB, CreatedBy: user.ID,
		})
		if err != nil {
			return err
		}
		out = toTemplate(row)
		return nil
	})
	return out, wrap("saving a template", err)
}

// GetTemplate returns one template.
func (s *Service) GetTemplate(ctx context.Context, user auth.User, m tenants.Membership, id uuid.UUID) (Template, error) {
	if err := allowed(m, tenants.MailingWrite); err != nil {
		return Template{}, err
	}
	var out Template
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		row, err := messagingdb.New(tx).GetTemplate(ctx, id)
		if err != nil {
			return notFoundIfNoRows(err)
		}
		out = toTemplate(row)
		return nil
	})
	return out, wrap("reading a template", err)
}

// ListTemplates returns one page of templates, newest first, and the
// cursor for the next page, "" on the last.
func (s *Service) ListTemplates(ctx context.Context, user auth.User, m tenants.Membership, cursor string, limit int) ([]Template, string, error) {
	if err := allowed(m, tenants.MailingWrite); err != nil {
		return nil, "", err
	}
	if limit == 0 {
		limit = DefaultPageSize
	}
	after, err := decodeCursor(cursor)
	if err != nil {
		return nil, "", err
	}
	var out []Template
	err = database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		rows, err := messagingdb.New(tx).ListTemplates(ctx, messagingdb.ListTemplatesParams{
			After: after, PageSize: int32(limit + 1), //nolint:gosec // at most MaxPageSize+1
		})
		if err != nil {
			return err
		}
		for _, r := range rows {
			out = append(out, toTemplate(r))
		}
		return nil
	})
	if err != nil {
		return nil, "", wrap("listing templates", err)
	}
	next := ""
	if len(out) > limit {
		out = out[:limit]
		next = encodeCursor(out[limit-1].ID)
	}
	return out, next, nil
}

// UpdateTemplate changes a template. Mailings started from it stay as they
// are.
func (s *Service) UpdateTemplate(ctx context.Context, user auth.User, m tenants.Membership, id uuid.UUID, p TemplatePatch) (Template, error) {
	if err := allowed(m, tenants.MailingWrite); err != nil {
		return Template{}, err
	}
	if (p.EN != nil && p.ClearEN) || (p.FR != nil && p.ClearFR) {
		return Template{}, invalid("clear", "clear names a language that is also being set.")
	}
	var out Template
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := messagingdb.New(tx)
		row, err := q.GetTemplateForUpdate(ctx, id)
		if err != nil {
			return notFoundIfNoRows(err)
		}
		cur := toTemplate(row)
		name, en, fr := cur.Name, cur.EN, cur.FR
		if p.Name != nil {
			name = strings.TrimSpace(*p.Name)
		}
		switch {
		case p.EN != nil:
			en = p.EN
		case p.ClearEN:
			en = nil
		}
		switch {
		case p.FR != nil:
			fr = p.FR
		case p.ClearFR:
			fr = nil
		}
		if err := validTemplate(name, en, fr); err != nil {
			return err
		}
		enS, enB := contentArgs(en)
		frS, frB := contentArgs(fr)
		row, err = q.UpdateTemplate(ctx, messagingdb.UpdateTemplateParams{
			ID: id, Name: name, SubjectEn: enS, BodyEn: enB, SubjectFr: frS, BodyFr: frB, UpdatedBy: user.ID,
		})
		if err != nil {
			return err
		}
		out = toTemplate(row)
		return nil
	})
	return out, wrap("changing a template", err)
}

// DeleteTemplate deletes a template. Mailings started from it stay as
// they are.
func (s *Service) DeleteTemplate(ctx context.Context, user auth.User, m tenants.Membership, id uuid.UUID) error {
	if err := allowed(m, tenants.MailingWrite); err != nil {
		return err
	}
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		n, err := messagingdb.New(tx).DeleteTemplate(ctx, id)
		if err != nil {
			return err
		}
		if n == 0 {
			return ErrNotFound
		}
		return nil
	})
	return wrap("deleting a template", err)
}

// templateText returns a live template's English and French versions, for
// a draft started from it; an unknown template is invalid input, not a
// missing resource, since it is named in the body.
func templateText(ctx context.Context, tx pgx.Tx, id uuid.UUID) (en, fr *Content, err error) {
	row, err := messagingdb.New(tx).GetTemplate(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil, invalid("template_id", "template_id is not one of this tenant's templates.")
	}
	if err != nil {
		return nil, nil, err
	}
	t := toTemplate(row)
	return t.EN, t.FR, nil
}

// validTemplate checks a template as a draft is checked, and that it has
// at least one language.
func validTemplate(name string, en, fr *Content) error {
	if err := validDraft(name, en, fr); err != nil {
		return err
	}
	if en == nil && fr == nil {
		return invalid("en", "Write the template in English, French or both.")
	}
	return nil
}

func toTemplate(row messagingdb.MailTemplate) Template {
	out := Template{
		ID: row.ID, Name: row.Name, CreatedBy: row.CreatedBy, UpdatedBy: row.UpdatedBy,
		CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt,
	}
	if row.SubjectEn != nil && row.BodyEn != nil {
		out.EN = &Content{Subject: *row.SubjectEn, Body: *row.BodyEn}
	}
	if row.SubjectFr != nil && row.BodyFr != nil {
		out.FR = &Content{Subject: *row.SubjectFr, Body: *row.BodyFr}
	}
	return out
}

// CreateTemplateTx saves a template inside tx, a transaction acting as a
// tenant, as userID, and returns its id: for a new workspace's starter set
// (decision 0066), made in the transaction that creates the workspace. The
// caller has checked who may.
func CreateTemplateTx(ctx context.Context, tx pgx.Tx, userID uuid.UUID, name string, en, fr *Content) (uuid.UUID, error) {
	name = strings.TrimSpace(name)
	if err := validTemplate(name, en, fr); err != nil {
		return uuid.Nil, err
	}
	enS, enB := contentArgs(en)
	frS, frB := contentArgs(fr)
	row, err := messagingdb.New(tx).CreateTemplate(ctx, messagingdb.CreateTemplateParams{
		Name: name, SubjectEn: enS, BodyEn: enB, SubjectFr: frS, BodyFr: frB, CreatedBy: userID,
	})
	if err != nil {
		return uuid.Nil, wrap("saving a starter template", err)
	}
	return row.ID, nil
}
