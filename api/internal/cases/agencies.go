package cases

import (
	"context"
	"errors"
	"net/mail"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/audit"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/cases/casesdb"
	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

// Agencies (decision 0098) are the government offices and services a
// workspace writes to for the people it helps: a name, the address the
// office writes to, and how many days the agency usually takes to
// answer. The case agent writes only to agencies on this list.

// ErrAgencyNameTaken means the tenant already has an agency with that
// name, ignoring case.
var ErrAgencyNameTaken = errors.New("cases: an agency with that name exists")

// Limits on agencies.
const (
	MaxAgencies      = 200
	maxAgencyEmail   = 254
	MaxResponseDays  = 90
	agencyNameIndex  = "agencies_name_key"
	defaultResponses = 15
)

// Agency is one of the workspace's agencies.
type Agency struct {
	ID           uuid.UUID
	Name         string
	Email        string
	ResponseDays int
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

// AgencyInput is an agency as written. ResponseDays 0 means 15.
type AgencyInput struct {
	Name         string
	Email        string
	ResponseDays int
}

func validAgencyInput(in AgencyInput) (AgencyInput, error) {
	name, err := cleanText("name", in.Name, 1, maxAgencyRunes, false)
	if err != nil {
		return in, err
	}
	email := strings.TrimSpace(in.Email)
	if email == "" {
		return in, required("email")
	}
	addr, err := mail.ParseAddress(email)
	if err != nil || addr.Address != email || addr.Name != "" || len(email) > maxAgencyEmail || !strings.Contains(email, "@") {
		return in, invalid("email", "email must be an email address.")
	}
	days := in.ResponseDays
	if days == 0 {
		days = defaultResponses
	}
	if days < 1 || days > MaxResponseDays {
		return in, invalid("response_days", "response_days must be between 1 and %d.", MaxResponseDays)
	}
	return AgencyInput{Name: name, Email: email, ResponseDays: days}, nil
}

// ListAgencies returns the workspace's agencies in name order.
func (s *Service) ListAgencies(ctx context.Context, user auth.User, m tenants.Membership) ([]Agency, error) {
	if err := allowed(m, tenants.CaseRead); err != nil {
		return nil, err
	}
	var out []Agency
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		var err error
		out, err = AgenciesTx(ctx, tx)
		return err
	})
	return out, wrap("listing agencies", err)
}

// AgenciesTx returns the agencies of the tenant tx acts as, in name
// order: for the case agent, whose caller has checked who may.
func AgenciesTx(ctx context.Context, tx pgx.Tx) ([]Agency, error) {
	rows, err := casesdb.New(tx).ListAgencies(ctx, MaxAgencies)
	if err != nil {
		return nil, err
	}
	out := make([]Agency, len(rows))
	for i, row := range rows {
		out[i] = toAgency(row)
	}
	return out, nil
}

// AgencyTx returns a live agency of the tenant tx acts as, or
// ErrNotFound: for sending an email to it (package mailboxes).
func AgencyTx(ctx context.Context, tx pgx.Tx, id uuid.UUID) (Agency, error) {
	row, err := casesdb.New(tx).GetLiveAgency(ctx, id)
	if err != nil {
		return Agency{}, notFoundIfNoRows(err)
	}
	return toAgency(row), nil
}

// CreateAgency adds an agency. Owners and admins (topic.manage). Recorded
// in the audit log.
func (s *Service) CreateAgency(ctx context.Context, user auth.User, m tenants.Membership, in AgencyInput) (Agency, error) {
	if err := allowed(m, tenants.TopicManage); err != nil {
		return Agency{}, err
	}
	in, err := validAgencyInput(in)
	if err != nil {
		return Agency{}, err
	}
	var out Agency
	err = database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := casesdb.New(tx)
		existing, err := q.ListAgencies(ctx, MaxAgencies)
		if err != nil {
			return err
		}
		if len(existing) >= MaxAgencies {
			return invalid("name", "A workspace has at most %d agencies.", MaxAgencies)
		}
		row, err := q.CreateAgency(ctx, casesdb.CreateAgencyParams{Name: in.Name, Email: in.Email, ResponseDays: int32(in.ResponseDays)}) //nolint:gosec // at most MaxResponseDays
		if uniqueViolationOf(err, agencyNameIndex) {
			return ErrAgencyNameTaken
		}
		if err != nil {
			return err
		}
		out = toAgency(row)
		return audit.Record(ctx, tx, audit.Event{
			TenantID: m.Tenant.ID, ActorUserID: user.ID, Action: "agency.created", EntityType: "agency", EntityID: row.ID,
		})
	})
	if err != nil {
		return Agency{}, wrap("adding an agency", err)
	}
	return out, nil
}

// UpdateAgency changes an agency. Owners and admins. Recorded in the
// audit log.
func (s *Service) UpdateAgency(ctx context.Context, user auth.User, m tenants.Membership, id uuid.UUID, in AgencyInput) (Agency, error) {
	if err := allowed(m, tenants.TopicManage); err != nil {
		return Agency{}, err
	}
	in, err := validAgencyInput(in)
	if err != nil {
		return Agency{}, err
	}
	var out Agency
	err = database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		row, err := casesdb.New(tx).UpdateAgency(ctx, casesdb.UpdateAgencyParams{
			ID: id, Name: in.Name, Email: in.Email, ResponseDays: int32(in.ResponseDays), //nolint:gosec // at most MaxResponseDays
		})
		if uniqueViolationOf(err, agencyNameIndex) {
			return ErrAgencyNameTaken
		}
		if err != nil {
			return notFoundIfNoRows(err)
		}
		out = toAgency(row)
		return audit.Record(ctx, tx, audit.Event{
			TenantID: m.Tenant.ID, ActorUserID: user.ID, Action: "agency.updated", EntityType: "agency", EntityID: id,
		})
	})
	if err != nil {
		return Agency{}, wrap("changing an agency", err)
	}
	return out, nil
}

// DeleteAgency takes an agency off the list. Emails waiting to go to it
// fail. Owners and admins. Recorded in the audit log.
func (s *Service) DeleteAgency(ctx context.Context, user auth.User, m tenants.Membership, id uuid.UUID) error {
	if err := allowed(m, tenants.TopicManage); err != nil {
		return err
	}
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		n, err := casesdb.New(tx).DeleteAgency(ctx, id)
		if err != nil {
			return err
		}
		if n != 1 {
			return ErrNotFound
		}
		return audit.Record(ctx, tx, audit.Event{
			TenantID: m.Tenant.ID, ActorUserID: user.ID, Action: "agency.deleted", EntityType: "agency", EntityID: id,
		})
	})
	return wrap("removing an agency", err)
}

func toAgency(row casesdb.Agency) Agency {
	return Agency{ID: row.ID, Name: row.Name, Email: row.Email, ResponseDays: int(row.ResponseDays), CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt}
}
