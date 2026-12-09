package messaging

import (
	"context"
	"net/http"

	"github.com/google/uuid"

	"github.com/Writ-HQ/writ/api/internal/oapi"
)

// ListAutomaticMessages returns every switch (decision 0051).
func (h *Handler) ListAutomaticMessages(ctx context.Context, _ oapi.ListAutomaticMessagesRequestObject) (oapi.ListAutomaticMessagesResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	list, err := h.service.ListAutomaticMessages(ctx, user, m)
	if err != nil {
		switch status, body := problem(ctx, err); status {
		case http.StatusForbidden:
			return oapi.ListAutomaticMessages403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(body)}, nil
		default:
			return nil, err
		}
	}
	out := oapi.AutomaticMessageList{Data: make([]oapi.AutomaticMessage, len(list))}
	for i, a := range list {
		out.Data[i] = toAPIAutomatic(a)
	}
	return oapi.ListAutomaticMessages200JSONResponse(out), nil
}

// PutAutomaticMessage saves a switch.
func (h *Handler) PutAutomaticMessage(ctx context.Context, req oapi.PutAutomaticMessageRequestObject) (oapi.PutAutomaticMessageResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	if req.Body == nil {
		return oapi.PutAutomaticMessage400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(invalidParam(ctx, "body"))}, nil
	}
	in := AutomaticInput{Enabled: req.Body.Enabled}
	if req.Body.En != nil {
		in.EN = &Content{Subject: req.Body.En.Subject, Body: req.Body.En.Body}
	}
	if req.Body.Fr != nil {
		in.FR = &Content{Subject: req.Body.Fr.Subject, Body: req.Body.Fr.Body}
	}
	if req.Body.BirthdayFieldId != nil {
		id := uuid.UUID(*req.Body.BirthdayFieldId)
		in.BirthdayFieldID = &id
	}
	a, err := h.service.PutAutomaticMessage(ctx, user, m, AutomaticKind(req.Kind), in)
	if err != nil {
		switch status, body := problem(ctx, err); status {
		case http.StatusForbidden:
			return oapi.PutAutomaticMessage403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(body)}, nil
		case http.StatusNotFound:
			return oapi.PutAutomaticMessage404JSONResponse{NotFoundJSONResponse: oapi.NotFoundJSONResponse(body)}, nil
		case http.StatusConflict:
			return oapi.PutAutomaticMessage409JSONResponse{ConflictJSONResponse: oapi.ConflictJSONResponse(body)}, nil
		case http.StatusUnprocessableEntity:
			return oapi.PutAutomaticMessage422JSONResponse{ValidationFailedJSONResponse: oapi.ValidationFailedJSONResponse(body)}, nil
		case http.StatusServiceUnavailable:
			return oapi.PutAutomaticMessage503JSONResponse{ServiceUnavailableJSONResponse: oapi.ServiceUnavailableJSONResponse(body)}, nil
		default:
			return nil, err
		}
	}
	return oapi.PutAutomaticMessage200JSONResponse(toAPIAutomatic(a)), nil
}

func toAPIAutomatic(a AutomaticMessage) oapi.AutomaticMessage {
	out := oapi.AutomaticMessage{
		Kind: oapi.AutomaticKind(a.Kind), Enabled: a.Enabled, SentLast30Days: a.SentLast30Days, UpdatedAt: a.UpdatedAt,
	}
	if a.EN != nil {
		out.En = &oapi.AutomaticContent{Subject: a.EN.Subject, Body: a.EN.Body}
	}
	if a.FR != nil {
		out.Fr = &oapi.AutomaticContent{Subject: a.FR.Subject, Body: a.FR.Body}
	}
	if a.BirthdayFieldID != nil {
		id := *a.BirthdayFieldID
		out.BirthdayFieldId = &id
	}
	return out
}
