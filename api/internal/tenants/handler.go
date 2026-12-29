package tenants

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/Writ-HQ/writ/api/internal/apierror"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/oapi"
)

// Handler implements the tenant operations of oapi.StrictServerInterface.
//
// Expected failures are returned as typed responses with the standard
// error body, built by apierror.New so that it carries the request ID.
type Handler struct {
	service *Service
}

// NewHandler returns a Handler.
func NewHandler(service *Service) *Handler {
	return &Handler{service: service}
}

var errNoUser = errors.New("tenants: handler reached without an authenticated user")

// errNoMembership means a tenant-scoped handler ran without the tenant
// context middleware having run first. That is a wiring mistake, and it
// fails closed with a 500 rather than serving the request.
var errNoMembership = errors.New("tenants: handler reached without a resolved tenant")

// ListTenants lists the caller's tenants.
func (h *Handler) ListTenants(ctx context.Context, req oapi.ListTenantsRequestObject) (oapi.ListTenantsResponseObject, error) {
	user, ok := auth.UserFromContext(ctx)
	if !ok {
		return nil, errNoUser
	}
	cursor, limit, ok := pageParams(req.Params.Cursor, req.Params.Limit)
	if !ok {
		return oapi.ListTenants400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(invalidParam(ctx, "limit"))}, nil
	}

	page, next, err := h.service.List(ctx, user, cursor, limit)
	if errors.Is(err, ErrInvalidCursor) {
		return oapi.ListTenants400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(invalidCursor(ctx))}, nil
	}
	if err != nil {
		return nil, err
	}

	out := oapi.TenantList{Data: make([]oapi.Tenant, len(page))}
	for i, m := range page {
		out.Data[i] = toAPI(m)
	}
	if next != "" {
		out.Page.NextCursor = &next
	}
	return oapi.ListTenants200JSONResponse(out), nil
}

// CreateTenant creates a tenant owned by the caller.
func (h *Handler) CreateTenant(ctx context.Context, req oapi.CreateTenantRequestObject) (oapi.CreateTenantResponseObject, error) {
	user, ok := auth.UserFromContext(ctx)
	if !ok {
		return nil, errNoUser
	}
	// Permission before validation: someone who may not create tenants
	// learns nothing about what a valid request looks like.
	may, err := h.service.CanCreate(ctx, user)
	if err != nil {
		return nil, err
	}
	if !may {
		return oapi.CreateTenant403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(forbidden(ctx))}, nil
	}
	if req.Body == nil {
		return oapi.CreateTenant422JSONResponse{ValidationFailedJSONResponse: oapi.ValidationFailedJSONResponse(
			validationFailed(ctx, &InvalidError{Field: "name", Required: true, Message: "name is required."}))}, nil
	}
	b := req.Body
	n := NewTenant{Name: b.Name, Kind: Kind(b.Kind)}
	if b.DefaultLocale != nil {
		n.DefaultLocale = string(*b.DefaultLocale)
	}
	if b.TimeZone != nil {
		n.TimeZone = string(*b.TimeZone)
	}
	if b.Province != nil {
		n.Province = string(*b.Province)
	}
	if b.GovernmentLevel != nil {
		n.GovernmentLevel = string(*b.GovernmentLevel)
	}
	if b.Setup != nil {
		n.Setup = &Setup{Items: b.Setup.Items}
		for _, g := range b.Setup.Goals {
			n.Setup.Goals = append(n.Setup.Goals, string(g))
		}
		for _, l := range b.Setup.Languages {
			n.Setup.Languages = append(n.Setup.Languages, string(l))
		}
	}

	m, err := h.service.Create(ctx, user, n)
	var invalid *InvalidError
	switch {
	case errors.As(err, &invalid):
		return oapi.CreateTenant422JSONResponse{ValidationFailedJSONResponse: oapi.ValidationFailedJSONResponse(validationFailed(ctx, invalid))}, nil
	case errors.Is(err, ErrForbidden):
		return oapi.CreateTenant403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(forbidden(ctx))}, nil
	case errors.Is(err, ErrEmailNotVerified):
		return oapi.CreateTenant403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(apierror.New(ctx, apierror.EmailNotVerified,
			"Creating a workspace needs a verified email address. Verify yours with the identity provider, then sign in again."))}, nil
	case errors.Is(err, ErrWorkspaceLimit):
		// Retry-After: when the oldest of the day's creations leaves the
		// window is not worth a query; a day is never wrong.
		retry := int32(CreationWindow / time.Second)
		return oapi.CreateTenant429JSONResponse{TooManyRequestsJSONResponse: oapi.TooManyRequestsJSONResponse{
			Body: oapi.Error(apierror.New(ctx, apierror.WorkspaceLimit,
				fmt.Sprintf("A person may create %d workspaces in 24 hours. Try again later.", MaxCreationsPerDay))),
			Headers: oapi.TooManyRequestsResponseHeaders{RetryAfter: &retry},
		}}, nil
	case err != nil:
		return nil, err
	}
	return oapi.CreateTenant201JSONResponse(toAPI(m)), nil
}

// GetTenant returns the request's tenant. The membership check has
// already happened; any member may read.
func (h *Handler) GetTenant(ctx context.Context, _ oapi.GetTenantRequestObject) (oapi.GetTenantResponseObject, error) {
	m, ok := MembershipFromContext(ctx)
	if !ok {
		return nil, errNoMembership
	}
	if !m.Role.Can(TenantRead) {
		// No role lacks this today. If one ever does, it must not be
		// told the tenant exists.
		return oapi.GetTenant404JSONResponse{NotFoundJSONResponse: oapi.NotFoundJSONResponse(notFound(ctx))}, nil
	}
	return oapi.GetTenant200JSONResponse(toAPI(m)), nil
}

// UpdateTenant changes the request's tenant.
func (h *Handler) UpdateTenant(ctx context.Context, req oapi.UpdateTenantRequestObject) (oapi.UpdateTenantResponseObject, error) {
	user, ok := auth.UserFromContext(ctx)
	if !ok {
		return nil, errNoUser
	}
	m, ok := MembershipFromContext(ctx)
	if !ok {
		return nil, errNoMembership
	}
	// Permission before validation, as above.
	if !m.Role.Can(TenantUpdate) {
		return oapi.UpdateTenant403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(forbidden(ctx))}, nil
	}

	var p TenantPatch
	if b := req.Body; b != nil {
		p.Name, p.ChecklistHidden = b.Name, b.ChecklistHidden
		p.DefaultLocale = stringOf(b.DefaultLocale)
		p.TimeZone = stringOf(b.TimeZone)
		p.Province = stringOf(b.Province)
		p.GovernmentLevel = stringOf(b.GovernmentLevel)
		if b.Sections != nil {
			sections := make([]Section, len(*b.Sections))
			for i, sec := range *b.Sections {
				sections[i] = Section(sec)
			}
			p.Sections = &sections
		}
	}

	updated, err := h.service.Update(ctx, user, m, p)
	var invalid *InvalidError
	switch {
	case errors.As(err, &invalid):
		return oapi.UpdateTenant422JSONResponse{ValidationFailedJSONResponse: oapi.ValidationFailedJSONResponse(validationFailed(ctx, invalid))}, nil
	case errors.Is(err, ErrForbidden):
		return oapi.UpdateTenant403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(forbidden(ctx))}, nil
	case errors.Is(err, ErrNotFound):
		return oapi.UpdateTenant404JSONResponse{NotFoundJSONResponse: oapi.NotFoundJSONResponse(notFound(ctx))}, nil
	case err != nil:
		return nil, err
	}
	return oapi.UpdateTenant200JSONResponse(toAPI(updated)), nil
}

// stringOf is a string enum's value, or nil.
func stringOf[T ~string](v *T) *string {
	if v == nil {
		return nil
	}
	s := string(*v)
	return &s
}

func toAPI(m Membership) oapi.Tenant {
	var sections *[]oapi.Section
	if m.Tenant.Sections != nil {
		out := make([]oapi.Section, len(m.Tenant.Sections))
		for i, s := range m.Tenant.Sections {
			out[i] = oapi.Section(s)
		}
		sections = &out
	}
	var province *oapi.Province
	if m.Tenant.Province != "" {
		p := oapi.Province(m.Tenant.Province)
		province = &p
	}
	var level *oapi.GovernmentLevel
	if m.Tenant.GovernmentLevel != "" {
		l := oapi.GovernmentLevel(m.Tenant.GovernmentLevel)
		level = &l
	}
	return oapi.Tenant{
		Sections:        sections,
		Province:        province,
		GovernmentLevel: level,
		Id:              openapi_types.UUID(m.Tenant.ID),
		Name:            m.Tenant.Name,
		Slug:            m.Tenant.Slug,
		Kind:            oapi.TenantKind(m.Tenant.Kind),
		Packs:           toAPIPacks(m.Tenant.Kind.Packs()),
		DefaultLocale:   oapi.Locale(m.Tenant.DefaultLocale),
		TimeZone:        oapi.TimeZone(m.Tenant.TimeZone),
		ChecklistHidden: m.Tenant.ChecklistHidden,
		Billing:         ToAPIBilling(m.Tenant.Billing, time.Now()),
		Role:            oapi.Role(m.Role),
		// The contract says timestamps are in UTC; the database driver
		// returns them in the server's zone.
		CreatedAt: m.Tenant.CreatedAt.UTC(),
		UpdatedAt: m.Tenant.UpdatedAt.UTC(),
	}
}

// ToAPIBilling is a tenant's billing as the API gives it.
func ToAPIBilling(b Billing, now time.Time) oapi.TenantBilling {
	out := oapi.TenantBilling{Status: oapi.BillingStatus(b.Status), ReadOnly: b.ReadOnly(now)}
	if b.TrialEndsAt != nil {
		end := b.TrialEndsAt.UTC()
		out.TrialEndsAt = &end
	}
	if b.GraceEndsAt != nil {
		end := b.GraceEndsAt.UTC()
		out.GraceEndsAt = &end
	}
	if b.SuspendedAt != nil {
		at := b.SuspendedAt.UTC()
		out.SuspendedAt = &at
	}
	return out
}

// SetTenantBilling comps a workspace or sets its trial, for a platform
// administrator. It is not under /v1/tenants/{tenant_id}: the caller need
// not be a member, so the membership check must not run.
func (h *Handler) SetTenantBilling(ctx context.Context, req oapi.SetTenantBillingRequestObject) (oapi.SetTenantBillingResponseObject, error) {
	user, ok := auth.UserFromContext(ctx)
	if !ok {
		return nil, errNoUser
	}
	// Permission before the body, as for accounts.
	if !user.PlatformAdmin {
		return oapi.SetTenantBilling403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(forbidden(ctx))}, nil
	}
	if req.Body == nil {
		return oapi.SetTenantBilling400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(
			apierror.New(ctx, apierror.BadRequest, "A request body is required."))}, nil
	}
	err := h.service.SetBilling(ctx, user, uuid.UUID(req.Body.TenantId), BillingStatus(req.Body.Status), req.Body.TrialEndsAt, req.Body.Reason)
	var invalid *InvalidError
	switch {
	case errors.As(err, &invalid):
		return oapi.SetTenantBilling422JSONResponse{ValidationFailedJSONResponse: oapi.ValidationFailedJSONResponse(validationFailed(ctx, invalid))}, nil
	case errors.Is(err, ErrForbidden):
		return oapi.SetTenantBilling403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(forbidden(ctx))}, nil
	case errors.Is(err, ErrNotFound):
		return oapi.SetTenantBilling404JSONResponse{NotFoundJSONResponse: oapi.NotFoundJSONResponse(notFound(ctx))}, nil
	case err != nil:
		return nil, err
	}
	return oapi.SetTenantBilling204Response{}, nil
}

func toAPIPacks(packs []Pack) []oapi.Pack {
	out := make([]oapi.Pack, len(packs))
	for i, p := range packs {
		out[i] = oapi.Pack(p)
	}
	return out
}

func notFound(ctx context.Context) oapi.Error {
	return apierror.New(ctx, apierror.NotFound, "The resource was not found.")
}

func forbidden(ctx context.Context) oapi.Error {
	return apierror.New(ctx, apierror.PermissionDenied, "The caller is not allowed to perform this action.")
}

func invalidParam(ctx context.Context, name string) oapi.Error {
	return apierror.New(ctx, apierror.BadRequest, "The request is malformed.",
		apierror.Detail(name, apierror.DetailInvalid, "The parameter is missing or invalid."))
}

func invalidCursor(ctx context.Context) oapi.Error {
	return apierror.New(ctx, apierror.InvalidCursor, "The cursor is not valid for this request.")
}

// pageParams reads a list request's cursor and limit. ok is false when the
// limit is out of range: an explicit limit must be between 1 and
// MaxPageSize, and only an absent one means the default (0).
func pageParams(cursor *oapi.Cursor, limit *oapi.Limit) (after string, size int, ok bool) {
	if cursor != nil {
		after = *cursor
	}
	if limit != nil {
		size = int(*limit)
		if size < 1 || size > MaxPageSize {
			return "", 0, false
		}
	}
	return after, size, true
}

func validationFailed(ctx context.Context, e *InvalidError) oapi.Error {
	code := apierror.DetailInvalid
	if e.Required {
		code = apierror.DetailRequired
	}
	return apierror.New(ctx, apierror.ValidationFailed, "The request body is invalid.",
		apierror.Detail(e.Field, code, e.Message))
}
