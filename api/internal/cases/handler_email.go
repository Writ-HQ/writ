package cases

import (
	"context"
	"errors"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/Writ-HQ/writ/api/internal/apierror"
	"github.com/Writ-HQ/writ/api/internal/oapi"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

// GetCaseMailbox returns the tenant's forwarding address.
func (h *Handler) GetCaseMailbox(ctx context.Context, _ oapi.GetCaseMailboxRequestObject) (oapi.GetCaseMailboxResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	address, err := h.service.Mailbox(ctx, user, m)
	switch {
	case errors.Is(err, ErrForbidden):
		return oapi.GetCaseMailbox403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	case errors.Is(err, ErrNoInbound):
		return oapi.GetCaseMailbox503JSONResponse{ServiceUnavailableJSONResponse: noInbound(ctx)}, nil
	case err != nil:
		return nil, err
	}
	return oapi.GetCaseMailbox200JSONResponse{Address: address}, nil
}

// RotateCaseMailbox gives the tenant a new forwarding address.
func (h *Handler) RotateCaseMailbox(ctx context.Context, _ oapi.RotateCaseMailboxRequestObject) (oapi.RotateCaseMailboxResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	address, err := h.service.RotateMailbox(ctx, user, m)
	switch {
	case errors.Is(err, ErrForbidden):
		return oapi.RotateCaseMailbox403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	case errors.Is(err, ErrNoInbound):
		return oapi.RotateCaseMailbox503JSONResponse{ServiceUnavailableJSONResponse: noInbound(ctx)}, nil
	case err != nil:
		return nil, err
	}
	return oapi.RotateCaseMailbox200JSONResponse{Address: address}, nil
}

// ListCaseEmails lists forwarded email.
func (h *Handler) ListCaseEmails(ctx context.Context, req oapi.ListCaseEmailsRequestObject) (oapi.ListCaseEmailsResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	if !m.Role.Can(tenants.CaseRead) {
		return oapi.ListCaseEmails403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	}
	cursor, limit, ok := pageParams(req.Params.Cursor, req.Params.Limit)
	if !ok {
		return oapi.ListCaseEmails400JSONResponse{BadRequestJSONResponse: invalidParam(ctx, "limit")}, nil
	}
	var caseID uuid.UUID
	if req.Params.CaseId != nil {
		caseID = uuid.UUID(*req.Params.CaseId)
	}
	page, next, err := h.service.ListEmails(ctx, user, m, req.Params.Filed, caseID, cursor, limit)
	switch {
	case errors.Is(err, ErrInvalidCursor):
		return oapi.ListCaseEmails400JSONResponse{BadRequestJSONResponse: invalidCursor(ctx)}, nil
	case errors.Is(err, ErrForbidden):
		return oapi.ListCaseEmails403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	case errors.Is(err, ErrNotFound):
		return oapi.ListCaseEmails404JSONResponse{NotFoundJSONResponse: notFound(ctx)}, nil
	case err != nil:
		return nil, err
	}
	out := oapi.CaseEmailList{Data: make([]oapi.CaseEmail, len(page))}
	for i, e := range page {
		out.Data[i] = toAPIEmail(e)
	}
	if next != "" {
		out.Page.NextCursor = &next
	}
	return oapi.ListCaseEmails200JSONResponse(out), nil
}

// GetCaseEmail returns one forwarded email with its text.
func (h *Handler) GetCaseEmail(ctx context.Context, req oapi.GetCaseEmailRequestObject) (oapi.GetCaseEmailResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	e, err := h.service.GetEmail(ctx, user, m, uuid.UUID(req.EmailId))
	switch {
	case errors.Is(err, ErrForbidden):
		return oapi.GetCaseEmail403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	case errors.Is(err, ErrNotFound):
		return oapi.GetCaseEmail404JSONResponse{NotFoundJSONResponse: notFound(ctx)}, nil
	case err != nil:
		return nil, err
	}
	return oapi.GetCaseEmail200JSONResponse(toAPIEmailDetail(e)), nil
}

// FileCaseEmail files a forwarded email on a case.
func (h *Handler) FileCaseEmail(ctx context.Context, req oapi.FileCaseEmailRequestObject) (oapi.FileCaseEmailResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	if !m.Role.Can(tenants.CaseWrite) {
		return oapi.FileCaseEmail403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	}
	if req.Body == nil {
		return oapi.FileCaseEmail400JSONResponse{BadRequestJSONResponse: invalidParam(ctx, "body")}, nil
	}
	e, err := h.service.FileEmail(ctx, user, m, uuid.UUID(req.EmailId), req.Body.CaseNumber)
	var invalidErr *InvalidError
	switch {
	case errors.As(err, &invalidErr):
		return oapi.FileCaseEmail422JSONResponse{ValidationFailedJSONResponse: validationFailed(ctx, invalidErr)}, nil
	case errors.Is(err, ErrForbidden):
		return oapi.FileCaseEmail403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	case errors.Is(err, ErrNotFound):
		return oapi.FileCaseEmail404JSONResponse{NotFoundJSONResponse: notFound(ctx)}, nil
	case errors.Is(err, ErrAlreadyFiled):
		return oapi.FileCaseEmail409JSONResponse{ConflictJSONResponse: oapi.ConflictJSONResponse(apierror.New(ctx, apierror.Conflict,
			"The email is filed on a case already."))}, nil
	case errors.Is(err, ErrNoFiles):
		return oapi.FileCaseEmail503JSONResponse{ServiceUnavailableJSONResponse: noFiles(ctx)}, nil
	case err != nil:
		return nil, err
	}
	return oapi.FileCaseEmail200JSONResponse(toAPIEmailDetail(e)), nil
}

// DeleteCaseEmail deletes a forwarded email.
func (h *Handler) DeleteCaseEmail(ctx context.Context, req oapi.DeleteCaseEmailRequestObject) (oapi.DeleteCaseEmailResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	err = h.service.DeleteEmail(ctx, user, m, uuid.UUID(req.EmailId))
	switch {
	case errors.Is(err, ErrForbidden):
		return oapi.DeleteCaseEmail403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	case errors.Is(err, ErrNotFound):
		return oapi.DeleteCaseEmail404JSONResponse{NotFoundJSONResponse: notFound(ctx)}, nil
	case err != nil:
		return nil, err
	}
	return oapi.DeleteCaseEmail204Response{}, nil
}

func noInbound(ctx context.Context) oapi.ServiceUnavailableJSONResponse {
	return oapi.ServiceUnavailableJSONResponse(apierror.New(ctx, apierror.ProviderNotConfigured,
		"This server is not set up to receive email."))
}

func toAPIEmail(e Email) oapi.CaseEmail {
	out := oapi.CaseEmail{
		Id: openapi_types.UUID(e.ID), Subject: e.Subject, ForwardedBy: teammate(e.ForwardedBy), ReceivedAt: e.ReceivedAt.UTC(),
		Attachments: make([]oapi.CaseEmailAttachment, len(e.Attachments)),
	}
	for i, a := range e.Attachments {
		out.Attachments[i] = oapi.CaseEmailAttachment{Name: a.Name, ContentType: a.ContentType, ByteSize: a.ByteSize, Kept: a.Kept}
	}
	if e.CaseID != uuid.Nil {
		out.Case = &oapi.CaseEmailCase{Id: openapi_types.UUID(e.CaseID), Number: e.CaseNumber}
	}
	return out
}

func toAPIEmailDetail(e Email) oapi.CaseEmailDetail {
	b := toAPIEmail(e)
	return oapi.CaseEmailDetail{
		Id: b.Id, Subject: b.Subject, ForwardedBy: b.ForwardedBy, ReceivedAt: b.ReceivedAt, Attachments: b.Attachments, Case: b.Case, Text: e.Text,
	}
}
