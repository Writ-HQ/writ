package messaging

import (
	"context"
	"errors"
	"net/http"

	"github.com/google/uuid"

	"github.com/Writ-HQ/writ/api/internal/apierror"
	"github.com/Writ-HQ/writ/api/internal/oapi"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

// The mail template operations (decision 0050).

// ListMailTemplates returns one page of templates.
func (h *Handler) ListMailTemplates(ctx context.Context, req oapi.ListMailTemplatesRequestObject) (oapi.ListMailTemplatesResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	if !m.Role.Can(tenants.MailingWrite) {
		_, body := problem(ctx, ErrForbidden)
		return oapi.ListMailTemplates403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(body)}, nil
	}
	cursor := ""
	if req.Params.Cursor != nil {
		cursor = *req.Params.Cursor
	}
	limit := 0
	if req.Params.Limit != nil {
		limit = int(*req.Params.Limit)
		if limit < 1 || limit > MaxPageSize {
			return oapi.ListMailTemplates400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(invalidParam(ctx, "limit"))}, nil
		}
	}
	page, next, err := h.service.ListTemplates(ctx, user, m, cursor, limit)
	if err != nil {
		switch status, body := problem(ctx, err); status {
		case http.StatusBadRequest:
			return oapi.ListMailTemplates400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(body)}, nil
		case http.StatusForbidden:
			return oapi.ListMailTemplates403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(body)}, nil
		default:
			return nil, err
		}
	}
	out := oapi.MailTemplatePage{Data: make([]oapi.MailTemplate, len(page))}
	for i, t := range page {
		out.Data[i] = toAPITemplate(t)
	}
	if next != "" {
		out.Page.NextCursor = &next
	}
	return oapi.ListMailTemplates200JSONResponse(out), nil
}

// CreateMailTemplate saves a template, from text or from a mailing.
func (h *Handler) CreateMailTemplate(ctx context.Context, req oapi.CreateMailTemplateRequestObject) (oapi.CreateMailTemplateResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	if !m.Role.Can(tenants.MailingWrite) {
		_, body := problem(ctx, ErrForbidden)
		return oapi.CreateMailTemplate403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(body)}, nil
	}
	if req.Body == nil {
		return oapi.CreateMailTemplate400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(invalidParam(ctx, "body"))}, nil
	}
	n := NewTemplate{Name: req.Body.Name, EN: fromAPIContent(req.Body.En), FR: fromAPIContent(req.Body.Fr)}
	if req.Body.MailingId != nil {
		n.MailingID = *req.Body.MailingId
	}
	t, err := h.service.CreateTemplate(ctx, user, m, n)
	if err != nil {
		if errors.Is(err, ErrTooManyTemplates) {
			body := apierror.New(ctx, apierror.Conflict, "The tenant has as many templates as it may.")
			return oapi.CreateMailTemplate409JSONResponse{ConflictJSONResponse: oapi.ConflictJSONResponse(body)}, nil
		}
		switch status, body := problem(ctx, err); status {
		case http.StatusForbidden:
			return oapi.CreateMailTemplate403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(body)}, nil
		case http.StatusUnprocessableEntity:
			return oapi.CreateMailTemplate422JSONResponse{ValidationFailedJSONResponse: oapi.ValidationFailedJSONResponse(body)}, nil
		default:
			return nil, err
		}
	}
	return oapi.CreateMailTemplate201JSONResponse(toAPITemplate(t)), nil
}

// GetMailTemplate returns one template.
func (h *Handler) GetMailTemplate(ctx context.Context, req oapi.GetMailTemplateRequestObject) (oapi.GetMailTemplateResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	t, err := h.service.GetTemplate(ctx, user, m, req.TemplateId)
	if err != nil {
		switch status, body := problem(ctx, err); status {
		case http.StatusForbidden:
			return oapi.GetMailTemplate403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(body)}, nil
		case http.StatusNotFound:
			return oapi.GetMailTemplate404JSONResponse{NotFoundJSONResponse: oapi.NotFoundJSONResponse(body)}, nil
		default:
			return nil, err
		}
	}
	return oapi.GetMailTemplate200JSONResponse(toAPITemplate(t)), nil
}

// UpdateMailTemplate changes a template.
func (h *Handler) UpdateMailTemplate(ctx context.Context, req oapi.UpdateMailTemplateRequestObject) (oapi.UpdateMailTemplateResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	if !m.Role.Can(tenants.MailingWrite) {
		_, body := problem(ctx, ErrForbidden)
		return oapi.UpdateMailTemplate403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(body)}, nil
	}
	if req.Body == nil {
		return oapi.UpdateMailTemplate400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(invalidParam(ctx, "body"))}, nil
	}
	b := req.Body
	p := TemplatePatch{Name: b.Name, EN: fromAPIContent(b.En), FR: fromAPIContent(b.Fr)}
	if b.Clear != nil {
		for _, f := range *b.Clear {
			switch f {
			case oapi.MailTemplateClearableFieldEn:
				p.ClearEN = true
			case oapi.MailTemplateClearableFieldFr:
				p.ClearFR = true
			default:
				_, body := problem(ctx, invalid("clear", "clear names a field that cannot be cleared."))
				return oapi.UpdateMailTemplate422JSONResponse{ValidationFailedJSONResponse: oapi.ValidationFailedJSONResponse(body)}, nil
			}
		}
	}
	t, err := h.service.UpdateTemplate(ctx, user, m, req.TemplateId, p)
	if err != nil {
		switch status, body := problem(ctx, err); status {
		case http.StatusForbidden:
			return oapi.UpdateMailTemplate403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(body)}, nil
		case http.StatusNotFound:
			return oapi.UpdateMailTemplate404JSONResponse{NotFoundJSONResponse: oapi.NotFoundJSONResponse(body)}, nil
		case http.StatusUnprocessableEntity:
			return oapi.UpdateMailTemplate422JSONResponse{ValidationFailedJSONResponse: oapi.ValidationFailedJSONResponse(body)}, nil
		default:
			return nil, err
		}
	}
	return oapi.UpdateMailTemplate200JSONResponse(toAPITemplate(t)), nil
}

// DeleteMailTemplate deletes a template.
func (h *Handler) DeleteMailTemplate(ctx context.Context, req oapi.DeleteMailTemplateRequestObject) (oapi.DeleteMailTemplateResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	if err := h.service.DeleteTemplate(ctx, user, m, req.TemplateId); err != nil {
		switch status, body := problem(ctx, err); status {
		case http.StatusForbidden:
			return oapi.DeleteMailTemplate403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(body)}, nil
		case http.StatusNotFound:
			return oapi.DeleteMailTemplate404JSONResponse{NotFoundJSONResponse: oapi.NotFoundJSONResponse(body)}, nil
		default:
			return nil, err
		}
	}
	return oapi.DeleteMailTemplate204Response{}, nil
}

func toAPITemplate(t Template) oapi.MailTemplate {
	return oapi.MailTemplate{
		Id: t.ID, Name: t.Name, En: toAPIContent(t.EN), Fr: toAPIContent(t.FR),
		CreatedBy: t.CreatedBy, UpdatedBy: t.UpdatedBy, CreatedAt: t.CreatedAt.UTC(), UpdatedAt: t.UpdatedAt.UTC(),
	}
}

// fromAPITemplateID is the template a new draft starts from, or uuid.Nil.
func fromAPITemplateID(id *uuid.UUID) uuid.UUID {
	if id == nil {
		return uuid.Nil
	}
	return *id
}
