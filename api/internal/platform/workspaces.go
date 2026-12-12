package platform

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/adminlog"
	"github.com/Writ-HQ/writ/api/internal/apierror"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/contacts"
	"github.com/Writ-HQ/writ/api/internal/messaging"
	"github.com/Writ-HQ/writ/api/internal/oapi"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

// month is what the workspace page means by the last 30 days.
const month = 30 * 24 * time.Hour

// maxQuery is the longest search the workspace list takes, as the spec
// says.
const maxQuery = 100

// Confirmer tells whether a platform administrator has just confirmed who
// they are (decision 0076): suspending a workspace or lifting it asks for
// that first. *signin.Service implements it.
type Confirmer interface {
	Confirmed(user auth.User, confirmation string) bool
}

// ListAdminWorkspaces returns one page of live workspaces, newest first.
func (h *Handler) ListAdminWorkspaces(ctx context.Context, req oapi.ListAdminWorkspacesRequestObject) (oapi.ListAdminWorkspacesResponseObject, error) {
	p := req.Params
	badParam := func(name string) oapi.ListAdminWorkspacesResponseObject {
		return oapi.ListAdminWorkspaces400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(
			apierror.New(ctx, apierror.BadRequest, "The request is malformed.",
				apierror.Detail(name, apierror.DetailInvalid, "The parameter is missing or invalid.")))}
	}
	f := tenants.WorkspaceFilter{Limit: DefaultPageSize, Suspended: p.Suspended}
	if p.Limit != nil {
		f.Limit = int(*p.Limit)
		if f.Limit < 1 || f.Limit > MaxPageSize {
			return badParam("limit"), nil
		}
	}
	if p.Q != nil {
		q := strings.TrimSpace(*p.Q)
		if utf8.RuneCountInString(q) > maxQuery {
			return badParam("q"), nil
		}
		if q != "" {
			f.Query = &q
		}
	}
	if p.Kind != nil {
		if !p.Kind.Valid() {
			return badParam("kind"), nil
		}
		k := tenants.Kind(*p.Kind)
		f.Kind = &k
	}
	if p.BillingStatus != nil {
		if !p.BillingStatus.Valid() {
			return badParam("billing_status"), nil
		}
		b := tenants.BillingStatus(*p.BillingStatus)
		f.Billing = &b
	}
	if p.Cursor != nil && *p.Cursor != "" {
		id, err := decodeCursor(*p.Cursor)
		if err != nil {
			return oapi.ListAdminWorkspaces400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(
				apierror.New(ctx, apierror.InvalidCursor, "The cursor is not valid for this request."))}, nil
		}
		f.After = id
	}

	now := h.now()
	out := oapi.AdminWorkspacePage{Data: []oapi.AdminWorkspace{}}
	limit := f.Limit
	f.Limit++
	err := h.asAdmin(ctx, func(_ auth.User, tx pgx.Tx) error {
		rows, err := tenants.PlatformWorkspaces(ctx, tx, f)
		if err != nil {
			return err
		}
		if len(rows) > limit {
			rows = rows[:limit]
			next := encodeCursor(rows[limit-1].ID)
			out.Page.NextCursor = &next
		}
		out.Data = make([]oapi.AdminWorkspace, len(rows))
		for i, w := range rows {
			out.Data[i] = toAPIWorkspace(w, now)
		}
		return nil
	})
	switch {
	case errors.Is(err, errForbidden):
		return oapi.ListAdminWorkspaces403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	case err != nil:
		return nil, fmt.Errorf("platform: listing workspaces: %w", err)
	}
	return oapi.ListAdminWorkspaces200JSONResponse(out), nil
}

func toAPIWorkspace(w tenants.Workspace, now time.Time) oapi.AdminWorkspace {
	return oapi.AdminWorkspace{
		Id: w.ID, Name: w.Name, Slug: w.Slug, Kind: oapi.TenantKind(w.Kind),
		Billing: tenants.ToAPIBilling(w.Billing, now), Members: w.Members, CreatedAt: w.CreatedAt.UTC(),
	}
}

// GetAdminWorkspace opens one live workspace: facts, its owners, its team
// by role and counts of its people and of what it sent in the last 30
// days. Nothing inside it.
func (h *Handler) GetAdminWorkspace(ctx context.Context, req oapi.GetAdminWorkspaceRequestObject) (oapi.GetAdminWorkspaceResponseObject, error) {
	now := h.now()
	var out oapi.AdminWorkspaceDetail
	err := h.asAdmin(ctx, func(_ auth.User, tx pgx.Tx) error {
		w, err := tenants.PlatformWorkspace(ctx, tx, req.WorkspaceId)
		if err != nil {
			return err
		}
		out.Workspace = toAPIWorkspace(w.Workspace, now)
		out.TimeZone = w.TimeZone
		out.Roles.Owner = w.Roles[tenants.RoleOwner]
		out.Roles.Admin = w.Roles[tenants.RoleAdmin]
		out.Roles.Staff = w.Roles[tenants.RoleStaff]
		out.Roles.Volunteer = w.Roles[tenants.RoleVolunteer]
		people, err := auth.PlatformPeople(ctx, tx, w.OwnerIDs)
		if err != nil {
			return err
		}
		out.Owners = make([]oapi.AdminPerson, len(w.OwnerIDs))
		for i, id := range w.OwnerIDs {
			out.Owners[i] = person(id, people)
		}
		if out.People, err = contacts.PlatformPeopleCount(ctx, tx, w.ID); err != nil {
			return err
		}
		out.MailingsLast30Days, out.EmailsLast30Days, err = messaging.MailingsSent(ctx, tx, w.ID, now.Add(-month))
		return err
	})
	switch {
	case errors.Is(err, errForbidden):
		return oapi.GetAdminWorkspace403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	case errors.Is(err, tenants.ErrNotFound):
		return oapi.GetAdminWorkspace404JSONResponse{NotFoundJSONResponse: notFound(ctx)}, nil
	case err != nil:
		return nil, fmt.Errorf("platform: opening a workspace: %w", err)
	}
	return oapi.GetAdminWorkspace200JSONResponse(out), nil
}

func notFound(ctx context.Context) oapi.NotFoundJSONResponse {
	return oapi.NotFoundJSONResponse(apierror.New(ctx, apierror.NotFound, "The resource was not found."))
}

// SuspendWorkspace suspends a workspace for abuse (decision 0076).
func (h *Handler) SuspendWorkspace(ctx context.Context, req oapi.SuspendWorkspaceRequestObject) (oapi.SuspendWorkspaceResponseObject, error) {
	r := h.suspend(ctx, req.WorkspaceId, req.Body, true)
	switch {
	case r.forbidden != nil:
		return oapi.SuspendWorkspace403JSONResponse{ForbiddenJSONResponse: *r.forbidden}, nil
	case r.bad != nil:
		return oapi.SuspendWorkspace400JSONResponse{BadRequestJSONResponse: *r.bad}, nil
	case r.invalid != nil:
		return oapi.SuspendWorkspace422JSONResponse{ValidationFailedJSONResponse: *r.invalid}, nil
	case r.unavailable != nil:
		return oapi.SuspendWorkspace503JSONResponse{ServiceUnavailableJSONResponse: *r.unavailable}, nil
	case r.notFound != nil:
		return oapi.SuspendWorkspace404JSONResponse{NotFoundJSONResponse: *r.notFound}, nil
	case r.err != nil:
		return nil, r.err
	}
	return oapi.SuspendWorkspace204Response{}, nil
}

// UnsuspendWorkspace lifts a workspace's suspension.
func (h *Handler) UnsuspendWorkspace(ctx context.Context, req oapi.UnsuspendWorkspaceRequestObject) (oapi.UnsuspendWorkspaceResponseObject, error) {
	r := h.suspend(ctx, req.WorkspaceId, req.Body, false)
	switch {
	case r.forbidden != nil:
		return oapi.UnsuspendWorkspace403JSONResponse{ForbiddenJSONResponse: *r.forbidden}, nil
	case r.bad != nil:
		return oapi.UnsuspendWorkspace400JSONResponse{BadRequestJSONResponse: *r.bad}, nil
	case r.invalid != nil:
		return oapi.UnsuspendWorkspace422JSONResponse{ValidationFailedJSONResponse: *r.invalid}, nil
	case r.unavailable != nil:
		return oapi.UnsuspendWorkspace503JSONResponse{ServiceUnavailableJSONResponse: *r.unavailable}, nil
	case r.notFound != nil:
		return oapi.UnsuspendWorkspace404JSONResponse{NotFoundJSONResponse: *r.notFound}, nil
	case r.err != nil:
		return nil, r.err
	}
	return oapi.UnsuspendWorkspace204Response{}, nil
}

// suspension is the outcome of suspend: at most one field is set.
type suspension struct {
	forbidden   *oapi.ForbiddenJSONResponse
	bad         *oapi.BadRequestJSONResponse
	invalid     *oapi.ValidationFailedJSONResponse
	unavailable *oapi.ServiceUnavailableJSONResponse
	notFound    *oapi.NotFoundJSONResponse
	err         error
}

// suspend suspends the workspace or lifts its suspension, after checking
// the caller, the reason and that they have just confirmed who they are.
// A change is recorded in the admin panel's activity with the reason, in
// the workspace's audit log without it, and its owners are emailed. Doing
// what is already done changes and records nothing.
func (h *Handler) suspend(ctx context.Context, id uuid.UUID, body *oapi.WorkspaceSuspension, suspended bool) suspension {
	user, ok := auth.UserFromContext(ctx)
	if !ok {
		return suspension{err: errNoUser}
	}
	// Permission before the body, as for accounts.
	if !user.PlatformAdmin {
		f := forbidden(ctx)
		return suspension{forbidden: &f}
	}
	if body == nil {
		b := oapi.BadRequestJSONResponse(apierror.New(ctx, apierror.BadRequest, "A request body is required."))
		return suspension{bad: &b}
	}
	reason := strings.TrimSpace(body.Reason)
	switch {
	case reason == "":
		v := oapi.ValidationFailedJSONResponse(apierror.New(ctx, apierror.ValidationFailed, "The request is not valid.",
			apierror.Detail("reason", apierror.DetailRequired, "reason is required.")))
		return suspension{invalid: &v}
	case utf8.RuneCountInString(reason) > adminlog.MaxReason:
		v := oapi.ValidationFailedJSONResponse(apierror.New(ctx, apierror.ValidationFailed, "The request is not valid.",
			apierror.Detail("reason", apierror.DetailInvalid, fmt.Sprintf("reason must be at most %d characters.", adminlog.MaxReason))))
		return suspension{invalid: &v}
	}
	if h.confirmer == nil {
		u := oapi.ServiceUnavailableJSONResponse(apierror.New(ctx, apierror.ProviderNotConfigured,
			"This server does not run Writ's own sign-in, which suspending a workspace needs."))
		return suspension{unavailable: &u}
	}
	if !h.confirmer.Confirmed(user, body.Confirmation) {
		b := oapi.BadRequestJSONResponse(apierror.New(ctx, apierror.SignInExpired, "Confirm who you are again."))
		return suspension{bad: &b}
	}

	action := adminlog.WorkspaceUnsuspended
	if suspended {
		action = adminlog.WorkspaceSuspended
	}
	err := h.asAdmin(ctx, func(_ auth.User, tx pgx.Tx) error {
		changed, err := tenants.SetSuspended(ctx, tx, id, suspended)
		if err != nil || !changed {
			return err
		}
		if err := adminlog.Record(ctx, tx, adminlog.Event{
			Action: action, Target: adminlog.TargetTenant, TargetID: id, TenantID: id, Reason: reason,
		}); err != nil {
			return err
		}
		if h.inserter == nil {
			return nil
		}
		_, err = h.inserter.InsertTx(ctx, tx, messaging.SuspensionNoticeArgs{TenantID: id, Change: uuid.New(), Suspended: suspended}, nil)
		return err
	})
	switch {
	case errors.Is(err, errForbidden):
		f := forbidden(ctx)
		return suspension{forbidden: &f}
	case errors.Is(err, tenants.ErrNotFound):
		n := notFound(ctx)
		return suspension{notFound: &n}
	case err != nil:
		return suspension{err: fmt.Errorf("platform: suspending a workspace: %w", err)}
	}
	return suspension{}
}
