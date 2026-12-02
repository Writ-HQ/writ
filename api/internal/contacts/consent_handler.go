package contacts

import (
	"context"
	"errors"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/Writ-HQ/writ/api/internal/oapi"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

// ListConsentHistory lists a person's changes of consent.
func (h *Handler) ListConsentHistory(ctx context.Context, req oapi.ListConsentHistoryRequestObject) (oapi.ListConsentHistoryResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	if !m.Role.Can(tenants.PersonRead) {
		return oapi.ListConsentHistory403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	}
	cursor, limit, ok := pageParams(req.Params.Cursor, req.Params.Limit)
	if !ok {
		return oapi.ListConsentHistory400JSONResponse{BadRequestJSONResponse: invalidParam(ctx, "limit")}, nil
	}

	page, next, err := h.service.ConsentHistory(ctx, user, m, uuid.UUID(req.PersonId), cursor, limit)
	switch {
	case errors.Is(err, ErrInvalidCursor):
		return oapi.ListConsentHistory400JSONResponse{BadRequestJSONResponse: invalidCursor(ctx)}, nil
	case errors.Is(err, ErrForbidden):
		return oapi.ListConsentHistory403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	case errors.Is(err, ErrNotFound):
		return oapi.ListConsentHistory404JSONResponse{NotFoundJSONResponse: notFound(ctx)}, nil
	case err != nil:
		return nil, err
	}
	out := oapi.ConsentChangeList{Data: make([]oapi.ConsentChange, len(page))}
	for i, c := range page {
		out.Data[i] = toAPIConsentChange(c)
	}
	if next != "" {
		out.Page.NextCursor = &next
	}
	return oapi.ListConsentHistory200JSONResponse(out), nil
}

// RecordConsent records a change of a person's consent.
func (h *Handler) RecordConsent(ctx context.Context, req oapi.RecordConsentRequestObject) (oapi.RecordConsentResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	if !m.Role.Can(tenants.PersonWrite) {
		return oapi.RecordConsent403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	}
	var in ConsentInput
	if req.Body != nil {
		in = ConsentInput{
			Channel: Channel(req.Body.Channel), Status: ConsentStatus(req.Body.Status), Source: ConsentSource(req.Body.Source),
			Note: value(req.Body.Note), OccurredAt: req.Body.OccurredAt,
		}
	}

	change, err := h.service.RecordConsent(ctx, user, m, uuid.UUID(req.PersonId), in)
	var invalidErr *InvalidError
	switch {
	case errors.As(err, &invalidErr):
		return oapi.RecordConsent422JSONResponse{ValidationFailedJSONResponse: validationFailed(ctx, invalidErr)}, nil
	case errors.Is(err, ErrForbidden):
		return oapi.RecordConsent403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	case errors.Is(err, ErrNotFound):
		return oapi.RecordConsent404JSONResponse{NotFoundJSONResponse: notFound(ctx)}, nil
	case err != nil:
		return nil, err
	}
	return oapi.RecordConsent201JSONResponse(toAPIConsentChange(change)), nil
}

func toAPIConsent(c Consent) oapi.Consent {
	status := func(ch Channel) oapi.ConsentStatus {
		if s, ok := c[ch]; ok {
			return oapi.ConsentStatus(s)
		}
		return oapi.NotAsked
	}
	return oapi.Consent{
		Email: status(ChannelEmail), Sms: status(ChannelSMS), Phone: status(ChannelPhone), Mail: status(ChannelMail),
	}
}

func toAPIConsentChange(c ConsentChange) oapi.ConsentChange {
	out := oapi.ConsentChange{
		Id: openapi_types.UUID(c.ID), Channel: oapi.ConsentChannel(c.Channel), Status: oapi.ConsentStatus(c.Status),
		Source: oapi.ConsentSource(c.Source), Note: optional(c.Note),
		OccurredAt: c.OccurredAt.UTC(), CreatedAt: c.CreatedAt.UTC(),
	}
	if c.RecordedBy != uuid.Nil {
		out.RecordedBy = &oapi.Recorder{Id: openapi_types.UUID(c.RecordedBy), DisplayName: c.RecordedByName}
	}
	return out
}
