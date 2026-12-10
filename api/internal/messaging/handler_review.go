package messaging

import (
	"context"
	"errors"
	"net/http"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/Writ-HQ/writ/api/internal/apierror"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/oapi"
)

// The platform's review of a trial workspace's first large mailing
// (decision 0067). These operations need no membership of the workspace;
// the service checks the caller is a platform administrator, and the
// database checks again.

// ListMailingReviews lists the mailings waiting for review.
func (h *Handler) ListMailingReviews(ctx context.Context, _ oapi.ListMailingReviewsRequestObject) (oapi.ListMailingReviewsResponseObject, error) {
	user, ok := auth.UserFromContext(ctx)
	if !ok {
		return nil, errors.New("messaging: reached without an authenticated user")
	}
	reviews, err := h.service.Reviews(ctx, user)
	if errors.Is(err, ErrForbidden) {
		_, body := problem(ctx, err)
		return oapi.ListMailingReviews403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(body)}, nil
	}
	if err != nil {
		return nil, err
	}
	out := oapi.MailingReviewList{Data: make([]oapi.MailingReview, len(reviews))}
	for i, r := range reviews {
		out.Data[i] = oapi.MailingReview{
			TenantId: openapi_types.UUID(r.TenantID), TenantName: r.TenantName, TenantKind: oapi.TenantKind(r.TenantKind),
			MailingId: openapi_types.UUID(r.MailingID), FromName: r.FromName, ReplyTo: r.ReplyTo,
			RecipientCount: int32(r.RecipientCount), //nolint:gosec // bounded by the tenant's people
			RequestedAt:    r.RequestedAt.UTC(),
		}
		if r.EN != nil {
			out.Data[i].En = &oapi.MailingContent{Subject: r.EN.Subject, Body: r.EN.Body}
		}
		if r.FR != nil {
			out.Data[i].Fr = &oapi.MailingContent{Subject: r.FR.Subject, Body: r.FR.Body}
		}
	}
	return oapi.ListMailingReviews200JSONResponse(out), nil
}

// ApproveMailingReview approves a mailing waiting for review.
func (h *Handler) ApproveMailingReview(ctx context.Context, req oapi.ApproveMailingReviewRequestObject) (oapi.ApproveMailingReviewResponseObject, error) {
	if req.Body == nil {
		return oapi.ApproveMailingReview400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(
			apierror.New(ctx, apierror.BadRequest, "The request body is missing."))}, nil
	}
	status, body, err := h.decide(ctx, *req.Body, true)
	switch status {
	case 0:
		return oapi.ApproveMailingReview204Response{}, err
	case http.StatusForbidden:
		return oapi.ApproveMailingReview403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(body)}, nil
	case http.StatusNotFound:
		return oapi.ApproveMailingReview404JSONResponse{NotFoundJSONResponse: oapi.NotFoundJSONResponse(body)}, nil
	default:
		return oapi.ApproveMailingReview422JSONResponse{ValidationFailedJSONResponse: oapi.ValidationFailedJSONResponse(body)}, nil
	}
}

// RefuseMailingReview refuses a mailing waiting for review.
func (h *Handler) RefuseMailingReview(ctx context.Context, req oapi.RefuseMailingReviewRequestObject) (oapi.RefuseMailingReviewResponseObject, error) {
	if req.Body == nil {
		return oapi.RefuseMailingReview400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(
			apierror.New(ctx, apierror.BadRequest, "The request body is missing."))}, nil
	}
	status, body, err := h.decide(ctx, *req.Body, false)
	switch status {
	case 0:
		return oapi.RefuseMailingReview204Response{}, err
	case http.StatusForbidden:
		return oapi.RefuseMailingReview403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(body)}, nil
	case http.StatusNotFound:
		return oapi.RefuseMailingReview404JSONResponse{NotFoundJSONResponse: oapi.NotFoundJSONResponse(body)}, nil
	default:
		return oapi.RefuseMailingReview422JSONResponse{ValidationFailedJSONResponse: oapi.ValidationFailedJSONResponse(body)}, nil
	}
}

// decide runs a review decision: status 0 with err nil on success, 0 with
// err on an unexpected failure, else the problem to answer with.
func (h *Handler) decide(ctx context.Context, d oapi.MailingReviewDecision, approve bool) (int, oapi.Error, error) {
	user, ok := auth.UserFromContext(ctx)
	if !ok {
		return 0, oapi.Error{}, errors.New("messaging: reached without an authenticated user")
	}
	note := ""
	if d.Note != nil {
		note = *d.Note
	}
	err := h.service.Decide(ctx, user, uuid.UUID(d.TenantId), uuid.UUID(d.MailingId), approve, note)
	if err == nil {
		return 0, oapi.Error{}, nil
	}
	if status, body := problem(ctx, err); status == http.StatusForbidden || status == http.StatusNotFound || status == http.StatusUnprocessableEntity {
		return status, body, nil
	}
	return 0, oapi.Error{}, err
}
