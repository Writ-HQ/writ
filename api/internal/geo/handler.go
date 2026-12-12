package geo

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/Writ-HQ/writ/api/internal/apierror"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/contacts"
	"github.com/Writ-HQ/writ/api/internal/oapi"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

// Handler implements the places operations of oapi.StrictServerInterface.
type Handler struct {
	service *Service
}

// NewHandler returns a Handler.
func NewHandler(s *Service) *Handler { return &Handler{service: s} }

var (
	errNoUser       = errors.New("geo: handler reached without an authenticated user")
	errNoMembership = errors.New("geo: handler reached without a resolved tenant")
)

func userAndMembership(ctx context.Context) (auth.User, tenants.Membership, error) {
	user, ok := auth.UserFromContext(ctx)
	if !ok {
		return auth.User{}, tenants.Membership{}, errNoUser
	}
	m, ok := tenants.MembershipFromContext(ctx)
	if !ok {
		return auth.User{}, tenants.Membership{}, errNoMembership
	}
	return user, m, nil
}

// problem turns an error from the service into a status and body; 0 for
// an unexpected error, returned as it is.
func problem(ctx context.Context, err error) (int, oapi.Error) {
	var inv *InvalidError
	var filterInv *contacts.InvalidError
	switch {
	case errors.Is(err, ErrNotFound):
		return http.StatusNotFound, apierror.New(ctx, apierror.NotFound, "The resource was not found.")
	case errors.Is(err, ErrForbidden):
		return http.StatusForbidden, apierror.New(ctx, apierror.PermissionDenied, "The caller is not allowed to perform this action.")
	case errors.As(err, &inv):
		return http.StatusUnprocessableEntity, apierror.New(ctx, apierror.ValidationFailed, "The request is invalid.",
			apierror.Detail(inv.Field, apierror.DetailInvalid, inv.Message))
	case errors.As(err, &filterInv):
		// The map's people filter is checked as a list's: its fields are
		// named filter.*, which is people.* here.
		field := "people" + strings.TrimPrefix(filterInv.Field, "filter")
		return http.StatusUnprocessableEntity, apierror.New(ctx, apierror.ValidationFailed, "The request is invalid.",
			apierror.Detail(field, apierror.DetailInvalid, filterInv.Message))
	}
	return 0, oapi.Error{}
}

// GetHouseholdPlace says where a household was placed.
func (h *Handler) GetHouseholdPlace(ctx context.Context, req oapi.GetHouseholdPlaceRequestObject) (oapi.GetHouseholdPlaceResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	p, err := h.service.HouseholdPlace(ctx, user, m, uuid.UUID(req.HouseholdId))
	if err != nil {
		switch status, body := problem(ctx, err); status {
		case http.StatusForbidden:
			return oapi.GetHouseholdPlace403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(body)}, nil
		case http.StatusNotFound:
			return oapi.GetHouseholdPlace404JSONResponse{NotFoundJSONResponse: oapi.NotFoundJSONResponse(body)}, nil
		default:
			return nil, err
		}
	}
	out := oapi.GetHouseholdPlace200JSONResponse{Accuracy: oapi.HouseholdPlaceAccuracy(p.Accuracy), PlacedAt: p.PlacedAt, Districts: make([]oapi.PlacedDistrict, len(p.Districts))}
	for i, d := range p.Districts {
		out.Districts[i] = placedToAPI(d)
	}
	return out, nil
}

// ListDistrictSets lists the sets of boundaries.
func (h *Handler) ListDistrictSets(ctx context.Context, _ oapi.ListDistrictSetsRequestObject) (oapi.ListDistrictSetsResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	sets, err := h.service.Sets(ctx, user, m)
	if err != nil {
		switch status, body := problem(ctx, err); status {
		case http.StatusForbidden:
			return oapi.ListDistrictSets403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(body)}, nil
		default:
			return nil, err
		}
	}
	out := oapi.ListDistrictSets200JSONResponse{Data: make([]oapi.DistrictSet, len(sets))}
	for i, s := range sets {
		out.Data[i] = setToAPI(s)
	}
	return out, nil
}

// ListDistricts lists one set's ridings.
func (h *Handler) ListDistricts(ctx context.Context, req oapi.ListDistrictsRequestObject) (oapi.ListDistrictsResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	query := ""
	if req.Params.Q != nil {
		query = *req.Params.Q
	}
	ds, err := h.service.Districts(ctx, user, m, uuid.UUID(req.SetId), query)
	if err != nil {
		switch status, body := problem(ctx, err); status {
		case http.StatusForbidden:
			return oapi.ListDistricts403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(body)}, nil
		case http.StatusNotFound:
			return oapi.ListDistricts404JSONResponse{NotFoundJSONResponse: oapi.NotFoundJSONResponse(body)}, nil
		case http.StatusUnprocessableEntity:
			body.Code = apierror.BadRequest
			return oapi.ListDistricts400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(body)}, nil
		default:
			return nil, err
		}
	}
	out := oapi.ListDistricts200JSONResponse{Data: make([]oapi.District, len(ds))}
	for i, d := range ds {
		out.Data[i] = oapi.District{Id: openapi_types.UUID(d.ID), SetId: openapi_types.UUID(d.SetID), Code: d.Code, NameEn: d.NameEN, NameFr: d.NameFR}
	}
	return out, nil
}

// GetRiding returns the workspace's riding.
func (h *Handler) GetRiding(ctx context.Context, _ oapi.GetRidingRequestObject) (oapi.GetRidingResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	d, err := h.service.Riding(ctx, user, m)
	if err != nil {
		switch status, body := problem(ctx, err); status {
		case http.StatusForbidden:
			return oapi.GetRiding403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(body)}, nil
		default:
			return nil, err
		}
	}
	return oapi.GetRiding200JSONResponse(ridingToAPI(d)), nil
}

// PutRiding chooses the workspace's riding.
func (h *Handler) PutRiding(ctx context.Context, req oapi.PutRidingRequestObject) (oapi.PutRidingResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	if req.Body == nil {
		return oapi.PutRiding400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(apierror.New(ctx, apierror.BadRequest, "The request is malformed.",
			apierror.Detail("body", apierror.DetailInvalid, "The body is missing.")))}, nil
	}
	d, err := h.service.SetRiding(ctx, user, m, uuid.UUID(req.Body.DistrictId))
	if err != nil {
		switch status, body := problem(ctx, err); status {
		case http.StatusForbidden:
			return oapi.PutRiding403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(body)}, nil
		case http.StatusNotFound:
			return oapi.PutRiding404JSONResponse{NotFoundJSONResponse: oapi.NotFoundJSONResponse(body)}, nil
		case http.StatusUnprocessableEntity:
			return oapi.PutRiding422JSONResponse{ValidationFailedJSONResponse: oapi.ValidationFailedJSONResponse(body)}, nil
		default:
			return nil, err
		}
	}
	return oapi.PutRiding200JSONResponse(ridingToAPI(d)), nil
}

// DeleteRiding clears the workspace's riding.
func (h *Handler) DeleteRiding(ctx context.Context, _ oapi.DeleteRidingRequestObject) (oapi.DeleteRidingResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	if err := h.service.ClearRiding(ctx, user, m); err != nil {
		switch status, body := problem(ctx, err); status {
		case http.StatusForbidden:
			return oapi.DeleteRiding403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(body)}, nil
		default:
			return nil, err
		}
	}
	return oapi.DeleteRiding204Response{}, nil
}

func setToAPI(s Set) oapi.DistrictSet {
	out := oapi.DistrictSet{
		Id: openapi_types.UUID(s.ID), Level: oapi.DistrictSetLevel(s.Level), NameEn: s.NameEN, NameFr: s.NameFR,
		EffectiveOn: openapi_types.Date{Time: s.EffectiveOn}, Source: s.Source, Licence: s.Licence, Districts: s.Districts,
	}
	if s.Province != "" {
		province := s.Province
		out.Province = &province
	}
	return out
}

func placedToAPI(d District) oapi.PlacedDistrict {
	return oapi.PlacedDistrict{Id: openapi_types.UUID(d.ID), Code: d.Code, NameEn: d.NameEN, NameFr: d.NameFR, Set: setToAPI(d.Set)}
}

func ridingToAPI(d *District) oapi.RidingSetting {
	if d == nil {
		return oapi.RidingSetting{}
	}
	p := placedToAPI(*d)
	return oapi.RidingSetting{Riding: &p}
}
