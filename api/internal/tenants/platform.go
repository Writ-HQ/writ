package tenants

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/Writ-HQ/writ/api/internal/tenants/tenantsdb"
)

// WorkspaceCount is how many live workspaces have one kind and billing
// status, for the admin panel (decision 0075).
type WorkspaceCount struct {
	Kind          Kind
	BillingStatus string
	Workspaces    int64
	// CreatedSince counts those created since the time asked about;
	// TrialsEnding those whose trial ends before the time asked about.
	CreatedSince int64
	TrialsEnding int64
}

// PlatformCounts counts workspaces by kind and billing status. tx must
// come from database.WithUser for a platform administrator; the database
// refuses anyone else (SQLSTATE 42501).
func PlatformCounts(ctx context.Context, tx pgx.Tx, since, until time.Time) ([]WorkspaceCount, error) {
	rows, err := tenantsdb.New(tx).PlatformWorkspaceCounts(ctx, tenantsdb.PlatformWorkspaceCountsParams{Since: since, Until: until})
	if err != nil {
		return nil, fmt.Errorf("tenants: counting workspaces: %w", err)
	}
	out := make([]WorkspaceCount, len(rows))
	for i, r := range rows {
		out[i] = WorkspaceCount{
			Kind: Kind(r.Kind), BillingStatus: r.BillingStatus, Workspaces: r.Workspaces,
			CreatedSince: r.CreatedSince, TrialsEnding: r.TrialsEnding,
		}
	}
	return out, nil
}

// WorkspaceName is a workspace as the admin panel names it.
type WorkspaceName struct {
	ID   uuid.UUID
	Name string
	Kind Kind
}

// PlatformNames names the given workspaces, deleted ones included. tx
// must come from database.WithUser for a platform administrator.
func PlatformNames(ctx context.Context, tx pgx.Tx, ids []uuid.UUID) (map[uuid.UUID]WorkspaceName, error) {
	out := make(map[uuid.UUID]WorkspaceName, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := tenantsdb.New(tx).PlatformTenantNames(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("tenants: naming workspaces: %w", err)
	}
	for _, r := range rows {
		out[r.ID] = WorkspaceName{ID: r.ID, Name: r.Name, Kind: Kind(r.Kind)}
	}
	return out, nil
}

// Workspace is a workspace as the admin panel lists it (decision 0076):
// facts about it, never what is inside.
type Workspace struct {
	ID        uuid.UUID
	Name      string
	Slug      string
	Kind      Kind
	Billing   Billing
	CreatedAt time.Time
	// Members counts its active members.
	Members int64
}

// WorkspaceFilter narrows PlatformWorkspaces. Nil fields do not filter.
type WorkspaceFilter struct {
	// Query matches part of the name or slug, ignoring case.
	Query     *string
	Kind      *Kind
	Billing   *BillingStatus
	Suspended *bool
	// After is the id of the last workspace on the previous page.
	After uuid.UUID
	Limit int
}

// when is a time the database may not have: set says whether it does.
func when(set bool, t time.Time) *time.Time {
	if !set {
		return nil
	}
	return &t
}

// PlatformWorkspaces lists live workspaces, newest first. tx must come
// from database.WithUser for a platform administrator; the database
// refuses anyone else (SQLSTATE 42501).
func PlatformWorkspaces(ctx context.Context, tx pgx.Tx, f WorkspaceFilter) ([]Workspace, error) {
	p := tenantsdb.PlatformWorkspacesParams{Query: f.Query, RowLimit: int32(f.Limit)} //nolint:gosec // the handler caps the limit
	if f.Kind != nil {
		k := string(*f.Kind)
		p.Kind = &k
	}
	if f.Billing != nil {
		b := string(*f.Billing)
		p.Billing = &b
	}
	if f.Suspended != nil {
		p.Suspended = pgtype.Bool{Bool: *f.Suspended, Valid: true}
	}
	if f.After != uuid.Nil {
		p.After = uuid.NullUUID{UUID: f.After, Valid: true}
	}
	rows, err := tenantsdb.New(tx).PlatformWorkspaces(ctx, p)
	if err != nil {
		return nil, fmt.Errorf("tenants: listing workspaces: %w", err)
	}
	out := make([]Workspace, len(rows))
	for i, r := range rows {
		out[i] = Workspace{
			ID: r.ID, Name: r.Name, Slug: r.Slug, Kind: Kind(r.Kind), CreatedAt: r.CreatedAt, Members: r.Members,
			Billing: billingFromRow(r.BillingStatus, when(r.HasTrialEnds, r.TrialEndsAt),
				when(r.HasGraceEnds, r.GraceEndsAt), when(r.HasSuspended, r.SuspendedAt)),
		}
	}
	return out, nil
}

// WorkspaceDetail is one workspace as the admin panel opens it.
type WorkspaceDetail struct {
	Workspace
	TimeZone string
	// Roles counts its active members by role.
	Roles map[Role]int64
	// OwnerIDs are its active owners, longest on the team first.
	OwnerIDs []uuid.UUID
}

// PlatformWorkspace opens one live workspace, or returns ErrNotFound. tx
// must come from database.WithUser for a platform administrator.
func PlatformWorkspace(ctx context.Context, tx pgx.Tx, id uuid.UUID) (WorkspaceDetail, error) {
	r, err := tenantsdb.New(tx).PlatformWorkspace(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return WorkspaceDetail{}, ErrNotFound
	}
	if err != nil {
		return WorkspaceDetail{}, fmt.Errorf("tenants: opening a workspace: %w", err)
	}
	return WorkspaceDetail{
		Workspace: Workspace{
			ID: r.ID, Name: r.Name, Slug: r.Slug, Kind: Kind(r.Kind), CreatedAt: r.CreatedAt,
			Members: r.Owners + r.Admins + r.Staff + r.Volunteers,
			Billing: billingFromRow(r.BillingStatus, when(r.HasTrialEnds, r.TrialEndsAt),
				when(r.HasGraceEnds, r.GraceEndsAt), when(r.HasSuspended, r.SuspendedAt)),
		},
		TimeZone: r.TimeZone,
		Roles:    map[Role]int64{RoleOwner: r.Owners, RoleAdmin: r.Admins, RoleStaff: r.Staff, RoleVolunteer: r.Volunteers},
		OwnerIDs: r.OwnerIds,
	}, nil
}

// SetSuspended suspends a live workspace or lifts its suspension, and
// records it in the workspace's audit log (decision 0076). tx must come
// from database.WithUser for a platform administrator. It returns
// ErrNotFound when there is no such live workspace, and whether anything
// changed.
func SetSuspended(ctx context.Context, tx pgx.Tx, id uuid.UUID, suspended bool) (bool, error) {
	r, err := tenantsdb.New(tx).SetTenantSuspended(ctx, tenantsdb.SetTenantSuspendedParams{TenantID: id, Suspended: suspended})
	if err != nil {
		return false, fmt.Errorf("tenants: suspending a workspace: %w", err)
	}
	if !r.Found {
		return false, ErrNotFound
	}
	return r.Changed, nil
}
