package social

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/Writ-HQ/writ/api/internal/apierror"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/oapi"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

// Handler implements the social operations of oapi.StrictServerInterface:
// the team's, under a tenant, and Meta's webhook, which no one signs in
// for.
type Handler struct {
	service *Service
}

// NewHandler returns a Handler.
func NewHandler(service *Service) *Handler {
	return &Handler{service: service}
}

var (
	errNoUser       = errors.New("social: handler reached without an authenticated user")
	errNoMembership = errors.New("social: handler reached without a resolved tenant")
	errNoRawBody    = errors.New("social: webhook reached without its raw body")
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

// problem turns an error from the service into a status and body. A
// status of 0 means the error was unexpected and is returned as it is.
func problem(ctx context.Context, err error) (int, oapi.Error) {
	var invalidErr *InvalidError
	switch {
	case errors.Is(err, ErrNotFound):
		return http.StatusNotFound, apierror.New(ctx, apierror.NotFound, "The resource was not found.")
	case errors.Is(err, ErrForbidden):
		return http.StatusForbidden, apierror.New(ctx, apierror.PermissionDenied, "The caller is not allowed to perform this action.")
	case errors.Is(err, ErrInvalidCursor):
		return http.StatusBadRequest, apierror.New(ctx, apierror.InvalidCursor, "The cursor is not valid for this request.")
	case errors.As(err, &invalidErr):
		code := apierror.DetailInvalid
		if invalidErr.Required {
			code = apierror.DetailRequired
		}
		return http.StatusUnprocessableEntity, apierror.New(ctx, apierror.ValidationFailed, "The request body is invalid.",
			apierror.Detail(invalidErr.Field, code, invalidErr.Message))
	case errors.Is(err, ErrOff):
		return http.StatusServiceUnavailable, apierror.New(ctx, apierror.ProviderNotConfigured,
			"Facebook and Instagram are not set up on this server.")
	case errors.Is(err, ErrMetaUnavailable):
		return http.StatusServiceUnavailable, apierror.New(ctx, apierror.ServiceUnavailable,
			"Meta did not answer. Try again in a few minutes.")
	case errors.Is(err, ErrDisconnected):
		return http.StatusConflict, apierror.New(ctx, apierror.Conflict,
			"The Page or account has been disconnected. Connect it again first.")
	case errors.Is(err, ErrPostState):
		return http.StatusConflict, apierror.New(ctx, apierror.Conflict,
			"The post cannot do that now: see its status.")
	case errors.Is(err, ErrCommentUnavailable):
		return http.StatusConflict, apierror.New(ctx, apierror.CommentUnavailable,
			"The comment was removed, or is hidden on Instagram, which refuses replies to it.")
	case errors.Is(err, ErrWindowClosed):
		return http.StatusConflict, apierror.New(ctx, apierror.ReplyWindowClosed,
			"Meta allows replies only within 24 hours of the person's last message.")
	case errors.Is(err, ErrWebhookOff):
		return http.StatusServiceUnavailable, apierror.New(ctx, apierror.ProviderNotConfigured,
			"Meta's webhook is not set up on this server.")
	case errors.Is(err, ErrBadSignature):
		return http.StatusForbidden, apierror.New(ctx, apierror.PermissionDenied, "The request is not from Meta.")
	}
	return 0, oapi.Error{}
}

func invalidParam(ctx context.Context, name string) oapi.Error {
	return apierror.New(ctx, apierror.BadRequest, "The request is malformed.",
		apierror.Detail(name, apierror.DetailInvalid, "The parameter is missing or invalid."))
}

// pageParams reads the cursor and limit; bad is the name of a parameter
// out of range.
func pageParams(cursor *oapi.Cursor, limit *oapi.Limit) (string, int, string) {
	c := ""
	if cursor != nil {
		c = *cursor
	}
	n := 0
	if limit != nil {
		n = int(*limit)
		if n < 1 || n > MaxPageSize {
			return "", 0, "limit"
		}
	}
	return c, n, ""
}

// ListSocialAccounts lists the tenant's accounts.
func (h *Handler) ListSocialAccounts(ctx context.Context, req oapi.ListSocialAccountsRequestObject) (oapi.ListSocialAccountsResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	cursor, limit, bad := pageParams(req.Params.Cursor, req.Params.Limit)
	if bad != "" {
		return oapi.ListSocialAccounts400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(invalidParam(ctx, bad))}, nil
	}
	page, next, err := h.service.ListAccounts(ctx, user, m, cursor, limit)
	if err != nil {
		switch status, body := problem(ctx, err); status {
		case http.StatusBadRequest:
			return oapi.ListSocialAccounts400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(body)}, nil
		case http.StatusForbidden:
			return oapi.ListSocialAccounts403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(body)}, nil
		default:
			return nil, err
		}
	}
	out := oapi.SocialAccountPage{Data: make([]oapi.SocialAccount, len(page))}
	for i, a := range page {
		out.Data[i] = toAPIAccount(a)
	}
	if next != "" {
		out.Page.NextCursor = &next
	}
	return oapi.ListSocialAccounts200JSONResponse(out), nil
}

// ConnectSocialAccounts connects the Pages and accounts someone allowed.
func (h *Handler) ConnectSocialAccounts(ctx context.Context, req oapi.ConnectSocialAccountsRequestObject) (oapi.ConnectSocialAccountsResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	if req.Body == nil {
		return oapi.ConnectSocialAccounts400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(invalidParam(ctx, "body"))}, nil
	}
	got, err := h.service.Connect(ctx, user, m, req.Body.Code, req.Body.RedirectUri,
		req.Body.FacebookOnly != nil && *req.Body.FacebookOnly)
	if err != nil {
		switch status, body := problem(ctx, err); status {
		case http.StatusForbidden:
			return oapi.ConnectSocialAccounts403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(body)}, nil
		case http.StatusUnprocessableEntity:
			return oapi.ConnectSocialAccounts422JSONResponse{ValidationFailedJSONResponse: oapi.ValidationFailedJSONResponse(body)}, nil
		case http.StatusServiceUnavailable:
			return oapi.ConnectSocialAccounts503JSONResponse{ServiceUnavailableJSONResponse: oapi.ServiceUnavailableJSONResponse(body)}, nil
		default:
			return nil, err
		}
	}
	out := oapi.ConnectSocialAccountsResult{
		Connected: make([]oapi.SocialAccount, len(got.Connected)), Taken: make([]oapi.TakenSocialAccount, len(got.Taken)),
	}
	for i, a := range got.Connected {
		out.Connected[i] = toAPIAccount(a)
	}
	for i, t := range got.Taken {
		out.Taken[i] = oapi.TakenSocialAccount{Platform: oapi.SocialPlatform(t.Platform), ExternalId: t.ExternalID, Name: t.Name}
	}
	return oapi.ConnectSocialAccounts200JSONResponse(out), nil
}

// DisconnectSocialAccount disconnects an account.
func (h *Handler) DisconnectSocialAccount(ctx context.Context, req oapi.DisconnectSocialAccountRequestObject) (oapi.DisconnectSocialAccountResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	if err := h.service.Disconnect(ctx, user, m, req.AccountId); err != nil {
		switch status, body := problem(ctx, err); status {
		case http.StatusForbidden:
			return oapi.DisconnectSocialAccount403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(body)}, nil
		case http.StatusNotFound:
			return oapi.DisconnectSocialAccount404JSONResponse{NotFoundJSONResponse: oapi.NotFoundJSONResponse(body)}, nil
		default:
			return nil, err
		}
	}
	return oapi.DisconnectSocialAccount204Response{}, nil
}

// ListSocialThreads lists the inbox.
func (h *Handler) ListSocialThreads(ctx context.Context, req oapi.ListSocialThreadsRequestObject) (oapi.ListSocialThreadsResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	cursor, limit, bad := pageParams(req.Params.Cursor, req.Params.Limit)
	if bad == "" && req.Params.Status != nil && !req.Params.Status.Valid() {
		bad = "status"
	}
	if bad == "" && req.Params.Kind != nil && !req.Params.Kind.Valid() {
		bad = "kind"
	}
	if bad != "" {
		return oapi.ListSocialThreads400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(invalidParam(ctx, bad))}, nil
	}
	var f ThreadFilter
	if req.Params.Status != nil {
		st := ThreadStatus(*req.Params.Status)
		f.Status = &st
	}
	if req.Params.AccountId != nil {
		id := uuid.UUID(*req.Params.AccountId)
		f.AccountID = &id
	}
	if req.Params.PersonId != nil {
		id := uuid.UUID(*req.Params.PersonId)
		f.PersonID = &id
	}
	f.Unread = req.Params.Unread
	if req.Params.Kind != nil {
		kind := ThreadKind(*req.Params.Kind)
		f.Kind = &kind
	}
	page, next, err := h.service.ListThreads(ctx, user, m, f, cursor, limit)
	if err != nil {
		switch status, body := problem(ctx, err); status {
		case http.StatusBadRequest:
			return oapi.ListSocialThreads400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(body)}, nil
		case http.StatusForbidden:
			return oapi.ListSocialThreads403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(body)}, nil
		default:
			return nil, err
		}
	}
	out := oapi.SocialThreadPage{Data: make([]oapi.SocialThread, len(page))}
	for i, t := range page {
		out.Data[i] = toAPIThread(t)
	}
	if next != "" {
		out.Page.NextCursor = &next
	}
	return oapi.ListSocialThreads200JSONResponse(out), nil
}

// GetSocialThread returns one conversation.
func (h *Handler) GetSocialThread(ctx context.Context, req oapi.GetSocialThreadRequestObject) (oapi.GetSocialThreadResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	t, err := h.service.GetThread(ctx, user, m, req.ThreadId)
	if err != nil {
		switch status, body := problem(ctx, err); status {
		case http.StatusForbidden:
			return oapi.GetSocialThread403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(body)}, nil
		case http.StatusNotFound:
			return oapi.GetSocialThread404JSONResponse{NotFoundJSONResponse: oapi.NotFoundJSONResponse(body)}, nil
		default:
			return nil, err
		}
	}
	return oapi.GetSocialThread200JSONResponse(toAPIThread(t)), nil
}

// GetInboxSummary counts the open conversations and comment threads that
// are unread.
func (h *Handler) GetInboxSummary(ctx context.Context, _ oapi.GetInboxSummaryRequestObject) (oapi.GetInboxSummaryResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	sum, err := h.service.UnreadCount(ctx, user, m)
	if err != nil {
		if status, body := problem(ctx, err); status == http.StatusForbidden {
			return oapi.GetInboxSummary403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(body)}, nil
		}
		return nil, err
	}
	return oapi.GetInboxSummary200JSONResponse{Unread: sum.Unread(), Messages: sum.Messages, Comments: sum.Comments}, nil
}

// UpdateSocialThread changes a conversation.
func (h *Handler) UpdateSocialThread(ctx context.Context, req oapi.UpdateSocialThreadRequestObject) (oapi.UpdateSocialThreadResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	if req.Body == nil {
		return oapi.UpdateSocialThread400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(invalidParam(ctx, "body"))}, nil
	}
	b := req.Body
	p := ThreadPatch{Unread: b.Unread}
	if b.Status != nil {
		st := ThreadStatus(*b.Status)
		p.Status = &st
	}
	if b.PersonId != nil {
		id := uuid.UUID(*b.PersonId)
		p.PersonID = &id
	}
	if b.Clear != nil {
		for _, c := range *b.Clear {
			if c != oapi.UpdateSocialThreadRequestClearPersonId {
				_, body := problem(ctx, invalid("clear", "clear may name only person_id."))
				return oapi.UpdateSocialThread422JSONResponse{ValidationFailedJSONResponse: oapi.ValidationFailedJSONResponse(body)}, nil
			}
			p.ClearPerson = true
		}
	}
	t, err := h.service.UpdateThread(ctx, user, m, req.ThreadId, p)
	if err != nil {
		switch status, body := problem(ctx, err); status {
		case http.StatusForbidden:
			return oapi.UpdateSocialThread403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(body)}, nil
		case http.StatusNotFound:
			return oapi.UpdateSocialThread404JSONResponse{NotFoundJSONResponse: oapi.NotFoundJSONResponse(body)}, nil
		case http.StatusUnprocessableEntity:
			return oapi.UpdateSocialThread422JSONResponse{ValidationFailedJSONResponse: oapi.ValidationFailedJSONResponse(body)}, nil
		default:
			return nil, err
		}
	}
	return oapi.UpdateSocialThread200JSONResponse(toAPIThread(t)), nil
}

// DeleteSocialThread deletes a conversation.
func (h *Handler) DeleteSocialThread(ctx context.Context, req oapi.DeleteSocialThreadRequestObject) (oapi.DeleteSocialThreadResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	if err := h.service.DeleteThread(ctx, user, m, req.ThreadId); err != nil {
		switch status, body := problem(ctx, err); status {
		case http.StatusForbidden:
			return oapi.DeleteSocialThread403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(body)}, nil
		case http.StatusNotFound:
			return oapi.DeleteSocialThread404JSONResponse{NotFoundJSONResponse: oapi.NotFoundJSONResponse(body)}, nil
		default:
			return nil, err
		}
	}
	return oapi.DeleteSocialThread204Response{}, nil
}

// ListSocialMessages lists a conversation's messages.
func (h *Handler) ListSocialMessages(ctx context.Context, req oapi.ListSocialMessagesRequestObject) (oapi.ListSocialMessagesResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	cursor, limit, bad := pageParams(req.Params.Cursor, req.Params.Limit)
	if bad != "" {
		return oapi.ListSocialMessages400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(invalidParam(ctx, bad))}, nil
	}
	page, next, err := h.service.ListMessages(ctx, user, m, req.ThreadId, cursor, limit)
	if err != nil {
		switch status, body := problem(ctx, err); status {
		case http.StatusBadRequest:
			return oapi.ListSocialMessages400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(body)}, nil
		case http.StatusForbidden:
			return oapi.ListSocialMessages403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(body)}, nil
		case http.StatusNotFound:
			return oapi.ListSocialMessages404JSONResponse{NotFoundJSONResponse: oapi.NotFoundJSONResponse(body)}, nil
		default:
			return nil, err
		}
	}
	out := oapi.SocialMessagePage{Data: make([]oapi.SocialMessage, len(page))}
	for i, msg := range page {
		out.Data[i] = toAPIMessage(msg)
	}
	if next != "" {
		out.Page.NextCursor = &next
	}
	return oapi.ListSocialMessages200JSONResponse(out), nil
}

// ReplySocialThread queues a reply.
func (h *Handler) ReplySocialThread(ctx context.Context, req oapi.ReplySocialThreadRequestObject) (oapi.ReplySocialThreadResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	if req.Body == nil {
		return oapi.ReplySocialThread400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(invalidParam(ctx, "body"))}, nil
	}
	msg, err := h.service.Reply(ctx, user, m, req.ThreadId, req.Body.Text)
	if err != nil {
		switch status, body := problem(ctx, err); status {
		case http.StatusForbidden:
			return oapi.ReplySocialThread403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(body)}, nil
		case http.StatusNotFound:
			return oapi.ReplySocialThread404JSONResponse{NotFoundJSONResponse: oapi.NotFoundJSONResponse(body)}, nil
		case http.StatusConflict:
			return oapi.ReplySocialThread409JSONResponse{ConflictJSONResponse: oapi.ConflictJSONResponse(body)}, nil
		case http.StatusUnprocessableEntity:
			return oapi.ReplySocialThread422JSONResponse{ValidationFailedJSONResponse: oapi.ValidationFailedJSONResponse(body)}, nil
		case http.StatusServiceUnavailable:
			return oapi.ReplySocialThread503JSONResponse{ServiceUnavailableJSONResponse: oapi.ServiceUnavailableJSONResponse(body)}, nil
		default:
			return nil, err
		}
	}
	return oapi.ReplySocialThread202JSONResponse(toAPIMessage(msg)), nil
}

// ListSocialComments lists a comment thread's comments.
func (h *Handler) ListSocialComments(ctx context.Context, req oapi.ListSocialCommentsRequestObject) (oapi.ListSocialCommentsResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	cursor, limit, bad := pageParams(req.Params.Cursor, req.Params.Limit)
	if bad != "" {
		return oapi.ListSocialComments400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(invalidParam(ctx, bad))}, nil
	}
	page, next, err := h.service.ListComments(ctx, user, m, req.ThreadId, cursor, limit)
	if err != nil {
		switch status, body := problem(ctx, err); status {
		case http.StatusBadRequest:
			return oapi.ListSocialComments400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(body)}, nil
		case http.StatusForbidden:
			return oapi.ListSocialComments403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(body)}, nil
		case http.StatusNotFound:
			return oapi.ListSocialComments404JSONResponse{NotFoundJSONResponse: oapi.NotFoundJSONResponse(body)}, nil
		default:
			return nil, err
		}
	}
	out := oapi.SocialCommentPage{Data: make([]oapi.SocialComment, len(page))}
	for i, c := range page {
		out.Data[i] = toAPIComment(c)
	}
	if next != "" {
		out.Page.NextCursor = &next
	}
	return oapi.ListSocialComments200JSONResponse(out), nil
}

// ReplySocialComment queues a public reply to a comment.
func (h *Handler) ReplySocialComment(ctx context.Context, req oapi.ReplySocialCommentRequestObject) (oapi.ReplySocialCommentResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	if req.Body == nil {
		return oapi.ReplySocialComment400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(invalidParam(ctx, "body"))}, nil
	}
	c, err := h.service.ReplyComment(ctx, user, m, req.ThreadId, uuid.UUID(req.Body.ReplyTo), req.Body.Text)
	if err != nil {
		switch status, body := problem(ctx, err); status {
		case http.StatusForbidden:
			return oapi.ReplySocialComment403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(body)}, nil
		case http.StatusNotFound:
			return oapi.ReplySocialComment404JSONResponse{NotFoundJSONResponse: oapi.NotFoundJSONResponse(body)}, nil
		case http.StatusConflict:
			return oapi.ReplySocialComment409JSONResponse{ConflictJSONResponse: oapi.ConflictJSONResponse(body)}, nil
		case http.StatusUnprocessableEntity:
			return oapi.ReplySocialComment422JSONResponse{ValidationFailedJSONResponse: oapi.ValidationFailedJSONResponse(body)}, nil
		case http.StatusServiceUnavailable:
			return oapi.ReplySocialComment503JSONResponse{ServiceUnavailableJSONResponse: oapi.ServiceUnavailableJSONResponse(body)}, nil
		default:
			return nil, err
		}
	}
	return oapi.ReplySocialComment202JSONResponse(toAPIComment(c)), nil
}

// ModerateSocialComment asks for a comment to be hidden, shown or deleted.
func (h *Handler) ModerateSocialComment(ctx context.Context, req oapi.ModerateSocialCommentRequestObject) (oapi.ModerateSocialCommentResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	if req.Body == nil {
		return oapi.ModerateSocialComment400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(invalidParam(ctx, "body"))}, nil
	}
	c, err := h.service.ModerateComment(ctx, user, m, req.ThreadId, req.CommentId, Moderation(req.Body.Action))
	if err != nil {
		switch status, body := problem(ctx, err); status {
		case http.StatusForbidden:
			return oapi.ModerateSocialComment403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(body)}, nil
		case http.StatusNotFound:
			return oapi.ModerateSocialComment404JSONResponse{NotFoundJSONResponse: oapi.NotFoundJSONResponse(body)}, nil
		case http.StatusConflict:
			return oapi.ModerateSocialComment409JSONResponse{ConflictJSONResponse: oapi.ConflictJSONResponse(body)}, nil
		case http.StatusUnprocessableEntity:
			return oapi.ModerateSocialComment422JSONResponse{ValidationFailedJSONResponse: oapi.ValidationFailedJSONResponse(body)}, nil
		case http.StatusServiceUnavailable:
			return oapi.ModerateSocialComment503JSONResponse{ServiceUnavailableJSONResponse: oapi.ServiceUnavailableJSONResponse(body)}, nil
		default:
			return nil, err
		}
	}
	return oapi.ModerateSocialComment202JSONResponse(toAPIComment(c)), nil
}

// VerifyMetaWebhook answers Meta's check of the webhook.
func (h *Handler) VerifyMetaWebhook(ctx context.Context, req oapi.VerifyMetaWebhookRequestObject) (oapi.VerifyMetaWebhookResponseObject, error) {
	challenge, err := h.service.Verify(req.Params.HubMode, req.Params.HubVerifyToken, req.Params.HubChallenge)
	if err != nil {
		switch status, body := problem(ctx, err); status {
		case http.StatusForbidden:
			return oapi.VerifyMetaWebhook403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(body)}, nil
		case http.StatusServiceUnavailable:
			return oapi.VerifyMetaWebhook503JSONResponse{ServiceUnavailableJSONResponse: oapi.ServiceUnavailableJSONResponse(body)}, nil
		default:
			return nil, err
		}
	}
	return oapi.VerifyMetaWebhook200TextResponse(challenge), nil
}

// ReceiveMetaWebhook records what Meta sent.
func (h *Handler) ReceiveMetaWebhook(ctx context.Context, req oapi.ReceiveMetaWebhookRequestObject) (oapi.ReceiveMetaWebhookResponseObject, error) {
	body, ok := RawBody(ctx)
	if !ok {
		return nil, errNoRawBody
	}
	signature := ""
	if req.Params.XHubSignature256 != nil {
		signature = *req.Params.XHubSignature256
	}
	if err := h.service.Receive(ctx, body, signature); err != nil {
		switch status, b := problem(ctx, err); status {
		case http.StatusUnprocessableEntity:
			return oapi.ReceiveMetaWebhook400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(
				apierror.New(ctx, apierror.BadRequest, "The body is not a webhook from Meta."))}, nil
		case http.StatusForbidden:
			return oapi.ReceiveMetaWebhook403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(b)}, nil
		case http.StatusServiceUnavailable:
			return oapi.ReceiveMetaWebhook503JSONResponse{ServiceUnavailableJSONResponse: oapi.ServiceUnavailableJSONResponse(b)}, nil
		default:
			return nil, err
		}
	}
	return oapi.ReceiveMetaWebhook200Response{}, nil
}

func toAPIAccount(a Account) oapi.SocialAccount {
	out := oapi.SocialAccount{
		Id: openapi_types.UUID(a.ID), Platform: oapi.SocialPlatform(a.Platform), ExternalId: a.ExternalID, Name: a.Name,
		Status: oapi.SocialAccountStatus(a.Status), ConnectedBy: openapi_types.UUID(a.ConnectedBy),
		ConnectedAt: a.ConnectedAt.UTC(), DisconnectedAt: utc(a.DisconnectedAt),
		NeedsReconnectSince: utc(a.NeedsReconnectSince), HistoryImportedAt: utc(a.HistoryImportedAt),
		HistoryConversations: a.HistoryConversations, HistoryMessages: a.HistoryMessages,
		CreatedAt: a.CreatedAt.UTC(), UpdatedAt: a.UpdatedAt.UTC(),
	}
	if a.History != nil {
		h := oapi.SocialHistoryImport(*a.History)
		out.HistoryImport = &h
	}
	return out
}

func toAPIThread(t Thread) oapi.SocialThread {
	out := oapi.SocialThread{
		Id: openapi_types.UUID(t.ID), AccountId: openapi_types.UUID(t.AccountID), AccountName: t.AccountName, Platform: oapi.SocialPlatform(t.Platform),
		Kind: oapi.SocialThreadKind(t.Kind), PostId: t.PostID, PostUrl: t.PostURL, ParticipantName: t.ParticipantName, Status: oapi.SocialThreadStatus(t.Status), Unread: t.Unread,
		Preview: t.Preview, LastMessageAt: t.LastMessageAt.UTC(), ReplyUntil: utc(t.ReplyUntil),
		CreatedAt: t.CreatedAt.UTC(), UpdatedAt: t.UpdatedAt.UTC(),
	}
	if t.Person != nil {
		out.Person = &oapi.LinkedPerson{
			Id: openapi_types.UUID(t.Person.ID), FirstName: t.Person.FirstName, LastName: t.Person.LastName, Deleted: t.Person.Deleted,
		}
	}
	return out
}

func toAPIMessage(msg Message) oapi.SocialMessage {
	out := oapi.SocialMessage{
		Id: openapi_types.UUID(msg.ID), ThreadId: openapi_types.UUID(msg.ThreadID),
		Direction: oapi.SocialMessageDirection(msg.Direction), Text: msg.Text, Attachments: msg.Attachments,
		Status: oapi.SocialMessageStatus(msg.Status), OccurredAt: msg.OccurredAt.UTC(), CreatedAt: msg.CreatedAt.UTC(),
	}
	if msg.Failure != nil {
		f := oapi.SocialMessageFailure(*msg.Failure)
		out.Failure = &f
	}
	if msg.SentBy != nil {
		out.SentBy = &oapi.Teammate{Id: openapi_types.UUID(msg.SentBy.ID), DisplayName: msg.SentBy.DisplayName}
	}
	if msg.AutoReply != nil {
		k := oapi.AutoReplyKind(*msg.AutoReply)
		out.AutoReply = &k
	}
	return out
}

func toAPIComment(c Comment) oapi.SocialComment {
	out := oapi.SocialComment{
		Id: openapi_types.UUID(c.ID), ThreadId: openapi_types.UUID(c.ThreadID),
		Direction: oapi.SocialMessageDirection(c.Direction), Text: c.Text, Status: oapi.SocialMessageStatus(c.Status),
		Hidden: c.Hidden, EditedAt: utc(c.EditedAt), RemovedAt: utc(c.RemovedAt),
		OccurredAt: c.OccurredAt.UTC(), CreatedAt: c.CreatedAt.UTC(),
	}
	if c.ReplyTo != nil {
		id := openapi_types.UUID(*c.ReplyTo)
		out.ReplyTo = &id
	}
	if c.Failure != nil {
		f := oapi.SocialCommentFailure(*c.Failure)
		out.Failure = &f
	}
	if c.Moderation != nil {
		mo := oapi.SocialCommentModeration(*c.Moderation)
		out.Moderation = &mo
	}
	if c.ModerationFailure != nil {
		f := oapi.SocialCommentFailure(*c.ModerationFailure)
		out.ModerationFailure = &f
	}
	if c.SentBy != nil {
		out.SentBy = &oapi.Teammate{Id: openapi_types.UUID(c.SentBy.ID), DisplayName: c.SentBy.DisplayName}
	}
	return out
}

func utc(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	u := t.UTC()
	return &u
}
