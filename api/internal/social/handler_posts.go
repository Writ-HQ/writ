package social

import (
	"context"
	"net/http"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/Writ-HQ/writ/api/internal/oapi"
)

// ListSocialPosts lists the tenant's posts.
func (h *Handler) ListSocialPosts(ctx context.Context, req oapi.ListSocialPostsRequestObject) (oapi.ListSocialPostsResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	cursor, limit, bad := pageParams(req.Params.Cursor, req.Params.Limit)
	if bad == "" && req.Params.Status != nil && !req.Params.Status.Valid() {
		bad = "status"
	}
	if bad == "" && req.Params.Order != nil && !req.Params.Order.Valid() {
		bad = "order"
	}
	if bad != "" {
		return oapi.ListSocialPosts400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(invalidParam(ctx, bad))}, nil
	}
	var f PostFilter
	if req.Params.Status != nil {
		st := PostStatus(*req.Params.Status)
		f.Status = &st
	}
	if req.Params.AccountId != nil {
		id := uuid.UUID(*req.Params.AccountId)
		f.AccountID = &id
	}
	if req.Params.Order != nil {
		f.Order = PostOrder(*req.Params.Order)
	}
	page, next, err := h.service.ListPosts(ctx, user, m, f, cursor, limit)
	if err != nil {
		switch status, body := problem(ctx, err); status {
		case http.StatusBadRequest, http.StatusUnprocessableEntity:
			return oapi.ListSocialPosts400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(body)}, nil
		case http.StatusForbidden:
			return oapi.ListSocialPosts403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(body)}, nil
		default:
			return nil, err
		}
	}
	out := oapi.SocialPostPage{Data: make([]oapi.SocialPost, len(page))}
	for i, p := range page {
		out.Data[i] = toAPIPost(p)
	}
	if next != "" {
		out.Page.NextCursor = &next
	}
	return oapi.ListSocialPosts200JSONResponse(out), nil
}

// CreateSocialPost writes a draft.
func (h *Handler) CreateSocialPost(ctx context.Context, req oapi.CreateSocialPostRequestObject) (oapi.CreateSocialPostResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	if req.Body == nil {
		return oapi.CreateSocialPost400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(invalidParam(ctx, "body"))}, nil
	}
	b := req.Body
	n := NewPost{AccountID: uuid.UUID(b.AccountId), Text: b.Text, Link: b.Link, ScheduledFor: b.ScheduledFor}
	if b.Pictures != nil {
		n.Pictures = pictureInputs(*b.Pictures)
	}
	p, err := h.service.CreatePost(ctx, user, m, n)
	if err != nil {
		switch status, body := problem(ctx, err); status {
		case http.StatusForbidden:
			return oapi.CreateSocialPost403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(body)}, nil
		case http.StatusUnprocessableEntity:
			return oapi.CreateSocialPost422JSONResponse{ValidationFailedJSONResponse: oapi.ValidationFailedJSONResponse(body)}, nil
		default:
			return nil, err
		}
	}
	return oapi.CreateSocialPost201JSONResponse(toAPIPost(p)), nil
}

// GetSocialPost returns one post.
func (h *Handler) GetSocialPost(ctx context.Context, req oapi.GetSocialPostRequestObject) (oapi.GetSocialPostResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	p, err := h.service.GetPost(ctx, user, m, req.PostId)
	if err != nil {
		switch status, body := problem(ctx, err); status {
		case http.StatusForbidden:
			return oapi.GetSocialPost403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(body)}, nil
		case http.StatusNotFound:
			return oapi.GetSocialPost404JSONResponse{NotFoundJSONResponse: oapi.NotFoundJSONResponse(body)}, nil
		default:
			return nil, err
		}
	}
	return oapi.GetSocialPost200JSONResponse(toAPIPost(p)), nil
}

// UpdateSocialPost changes a post.
func (h *Handler) UpdateSocialPost(ctx context.Context, req oapi.UpdateSocialPostRequestObject) (oapi.UpdateSocialPostResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	if req.Body == nil {
		return oapi.UpdateSocialPost400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(invalidParam(ctx, "body"))}, nil
	}
	b := req.Body
	patch := PostPatch{Text: b.Text, Link: b.Link, ScheduledFor: b.ScheduledFor}
	if b.AccountId != nil {
		id := uuid.UUID(*b.AccountId)
		patch.AccountID = &id
	}
	if b.Pictures != nil {
		pictures := pictureInputs(*b.Pictures)
		patch.Pictures = &pictures
	}
	if b.Clear != nil {
		for _, c := range *b.Clear {
			switch c {
			case oapi.UpdateSocialPostRequestClearLink:
				patch.ClearLink = true
			case oapi.UpdateSocialPostRequestClearScheduledFor:
				patch.ClearSchedule = true
			default:
				_, body := problem(ctx, invalid("clear", "clear may name only link and scheduled_for."))
				return oapi.UpdateSocialPost422JSONResponse{ValidationFailedJSONResponse: oapi.ValidationFailedJSONResponse(body)}, nil
			}
		}
	}
	p, err := h.service.UpdatePost(ctx, user, m, req.PostId, patch)
	if err != nil {
		switch status, body := problem(ctx, err); status {
		case http.StatusForbidden:
			return oapi.UpdateSocialPost403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(body)}, nil
		case http.StatusNotFound:
			return oapi.UpdateSocialPost404JSONResponse{NotFoundJSONResponse: oapi.NotFoundJSONResponse(body)}, nil
		case http.StatusConflict:
			return oapi.UpdateSocialPost409JSONResponse{ConflictJSONResponse: oapi.ConflictJSONResponse(body)}, nil
		case http.StatusUnprocessableEntity:
			return oapi.UpdateSocialPost422JSONResponse{ValidationFailedJSONResponse: oapi.ValidationFailedJSONResponse(body)}, nil
		default:
			return nil, err
		}
	}
	return oapi.UpdateSocialPost200JSONResponse(toAPIPost(p)), nil
}

// DeleteSocialPost deletes a post.
func (h *Handler) DeleteSocialPost(ctx context.Context, req oapi.DeleteSocialPostRequestObject) (oapi.DeleteSocialPostResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	if err := h.service.DeletePost(ctx, user, m, req.PostId); err != nil {
		switch status, body := problem(ctx, err); status {
		case http.StatusForbidden:
			return oapi.DeleteSocialPost403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(body)}, nil
		case http.StatusNotFound:
			return oapi.DeleteSocialPost404JSONResponse{NotFoundJSONResponse: oapi.NotFoundJSONResponse(body)}, nil
		case http.StatusConflict:
			return oapi.DeleteSocialPost409JSONResponse{ConflictJSONResponse: oapi.ConflictJSONResponse(body)}, nil
		default:
			return nil, err
		}
	}
	return oapi.DeleteSocialPost204Response{}, nil
}

// SubmitSocialPost asks for a post to be approved.
func (h *Handler) SubmitSocialPost(ctx context.Context, req oapi.SubmitSocialPostRequestObject) (oapi.SubmitSocialPostResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	p, err := h.service.SubmitPost(ctx, user, m, req.PostId)
	if err != nil {
		switch status, body := problem(ctx, err); status {
		case http.StatusForbidden:
			return oapi.SubmitSocialPost403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(body)}, nil
		case http.StatusNotFound:
			return oapi.SubmitSocialPost404JSONResponse{NotFoundJSONResponse: oapi.NotFoundJSONResponse(body)}, nil
		case http.StatusConflict:
			return oapi.SubmitSocialPost409JSONResponse{ConflictJSONResponse: oapi.ConflictJSONResponse(body)}, nil
		default:
			return nil, err
		}
	}
	return oapi.SubmitSocialPost200JSONResponse(toAPIPost(p)), nil
}

// ApproveSocialPost schedules a post to be published.
func (h *Handler) ApproveSocialPost(ctx context.Context, req oapi.ApproveSocialPostRequestObject) (oapi.ApproveSocialPostResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	p, err := h.service.ApprovePost(ctx, user, m, req.PostId)
	if err != nil {
		switch status, body := problem(ctx, err); status {
		case http.StatusForbidden:
			return oapi.ApproveSocialPost403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(body)}, nil
		case http.StatusNotFound:
			return oapi.ApproveSocialPost404JSONResponse{NotFoundJSONResponse: oapi.NotFoundJSONResponse(body)}, nil
		case http.StatusConflict:
			return oapi.ApproveSocialPost409JSONResponse{ConflictJSONResponse: oapi.ConflictJSONResponse(body)}, nil
		case http.StatusUnprocessableEntity:
			return oapi.ApproveSocialPost422JSONResponse{ValidationFailedJSONResponse: oapi.ValidationFailedJSONResponse(body)}, nil
		case http.StatusServiceUnavailable:
			return oapi.ApproveSocialPost503JSONResponse{ServiceUnavailableJSONResponse: oapi.ServiceUnavailableJSONResponse(body)}, nil
		default:
			return nil, err
		}
	}
	return oapi.ApproveSocialPost200JSONResponse(toAPIPost(p)), nil
}

// RejectSocialPost sends a post back to its author.
func (h *Handler) RejectSocialPost(ctx context.Context, req oapi.RejectSocialPostRequestObject) (oapi.RejectSocialPostResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	if req.Body == nil {
		return oapi.RejectSocialPost400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(invalidParam(ctx, "body"))}, nil
	}
	p, err := h.service.RejectPost(ctx, user, m, req.PostId, req.Body.Note)
	if err != nil {
		switch status, body := problem(ctx, err); status {
		case http.StatusForbidden:
			return oapi.RejectSocialPost403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(body)}, nil
		case http.StatusNotFound:
			return oapi.RejectSocialPost404JSONResponse{NotFoundJSONResponse: oapi.NotFoundJSONResponse(body)}, nil
		case http.StatusConflict:
			return oapi.RejectSocialPost409JSONResponse{ConflictJSONResponse: oapi.ConflictJSONResponse(body)}, nil
		case http.StatusUnprocessableEntity:
			return oapi.RejectSocialPost422JSONResponse{ValidationFailedJSONResponse: oapi.ValidationFailedJSONResponse(body)}, nil
		default:
			return nil, err
		}
	}
	return oapi.RejectSocialPost200JSONResponse(toAPIPost(p)), nil
}

func toAPIPost(p Post) oapi.SocialPost {
	mate := func(t *Teammate) *oapi.Teammate {
		if t == nil {
			return nil
		}
		return &oapi.Teammate{Id: openapi_types.UUID(t.ID), DisplayName: t.DisplayName}
	}
	out := oapi.SocialPost{
		Id: openapi_types.UUID(p.ID), AccountId: openapi_types.UUID(p.AccountID), Platform: oapi.SocialPlatform(p.Platform),
		Text: p.Text, Link: p.Link, Pictures: toAPIPictures(p.Pictures), ScheduledFor: utc(p.ScheduledFor), Status: oapi.SocialPostStatus(p.Status),
		ReviewNote: p.ReviewNote, SentBackBy: mate(p.SentBackBy), SentBackAt: utc(p.SentBackAt), CreatedBy: *mate(&p.CreatedBy), SubmittedBy: mate(p.SubmittedBy), SubmittedAt: utc(p.SubmittedAt),
		ApprovedBy: mate(p.ApprovedBy), ApprovedAt: utc(p.ApprovedAt), ExternalId: p.ExternalID, PublishedAt: utc(p.PublishedAt),
		CreatedAt: p.CreatedAt.UTC(), UpdatedAt: p.UpdatedAt.UTC(),
	}
	if p.Failure != nil {
		f := oapi.SocialPostFailure(*p.Failure)
		out.Failure = &f
	}
	return out
}
