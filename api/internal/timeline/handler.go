package timeline

import (
	"context"
	"errors"

	"github.com/google/uuid"

	"github.com/Writ-HQ/writ/api/internal/apierror"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/oapi"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

// Handler implements the timeline operation of oapi.StrictServerInterface.
type Handler struct {
	service *Service
}

// NewHandler returns a Handler.
func NewHandler(s *Service) *Handler {
	return &Handler{service: s}
}

var (
	errNoUser       = errors.New("timeline: handler reached without an authenticated user")
	errNoMembership = errors.New("timeline: handler reached without a resolved tenant")
)

// GetPersonTimeline returns one page of a person's timeline.
func (h *Handler) GetPersonTimeline(ctx context.Context, req oapi.GetPersonTimelineRequestObject) (oapi.GetPersonTimelineResponseObject, error) {
	user, ok := auth.UserFromContext(ctx)
	if !ok {
		return nil, errNoUser
	}
	m, ok := tenants.MembershipFromContext(ctx)
	if !ok {
		return nil, errNoMembership
	}
	if !m.Role.Can(tenants.PersonRead) {
		return oapi.GetPersonTimeline403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(apierror.New(ctx,
			apierror.PermissionDenied, "The caller is not allowed to perform this action."))}, nil
	}
	limit := 0
	if req.Params.Limit != nil {
		limit = int(*req.Params.Limit)
		if limit < 1 || limit > MaxPageSize {
			return oapi.GetPersonTimeline400JSONResponse{BadRequestJSONResponse: invalidParam(ctx, "limit")}, nil
		}
	}
	var show []Source
	if req.Params.Show != nil {
		for _, name := range *req.Params.Show {
			src, ok := SourceOf(name)
			if !ok {
				return oapi.GetPersonTimeline400JSONResponse{BadRequestJSONResponse: invalidParam(ctx, "show")}, nil
			}
			show = append(show, src)
		}
	}
	cursor := ""
	if req.Params.Cursor != nil {
		cursor = *req.Params.Cursor
	}
	items, next, err := h.service.Page(ctx, user, m, uuid.UUID(req.PersonId), show, cursor, limit)
	switch {
	case errors.Is(err, ErrInvalidCursor):
		return oapi.GetPersonTimeline400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(apierror.New(ctx,
			apierror.InvalidCursor, "The cursor is not valid for this request."))}, nil
	case errors.Is(err, ErrNotFound):
		return oapi.GetPersonTimeline404JSONResponse{NotFoundJSONResponse: oapi.NotFoundJSONResponse(apierror.New(ctx,
			apierror.NotFound, "The resource was not found."))}, nil
	case err != nil:
		return nil, err
	}
	out := oapi.TimelinePage{Data: make([]oapi.TimelineItem, len(items))}
	for i, it := range items {
		out.Data[i] = it.API
	}
	if next != "" {
		out.Page.NextCursor = &next
	}
	return oapi.GetPersonTimeline200JSONResponse(out), nil
}

func invalidParam(ctx context.Context, name string) oapi.BadRequestJSONResponse {
	return oapi.BadRequestJSONResponse(apierror.New(ctx, apierror.BadRequest, "The request is malformed.",
		apierror.Detail(name, apierror.DetailInvalid, "The parameter is missing or invalid.")))
}
