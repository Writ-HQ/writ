package assist

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/Writ-HQ/writ/api/internal/apierror"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/contacts"
	"github.com/Writ-HQ/writ/api/internal/oapi"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

// Handler implements the assistant operations of oapi.StrictServerInterface.
type Handler struct {
	service *Service
}

// NewHandler returns a Handler.
func NewHandler(s *Service) *Handler {
	return &Handler{service: s}
}

var (
	errNoUser       = errors.New("assist: handler reached without an authenticated user")
	errNoMembership = errors.New("assist: handler reached without a resolved tenant")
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

// ListAssistants lists every assistant's switch.
func (h *Handler) ListAssistants(ctx context.Context, _ oapi.ListAssistantsRequestObject) (oapi.ListAssistantsResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	settings, err := h.service.Settings(ctx, user, m)
	if errors.Is(err, ErrForbidden) {
		return oapi.ListAssistants403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	}
	if err != nil {
		return nil, err
	}
	out := oapi.AssistantList{Data: make([]oapi.Assistant, len(settings))}
	for i, s := range settings {
		out.Data[i] = settingToAPI(s)
	}
	return oapi.ListAssistants200JSONResponse(out), nil
}

// PutAssistant turns an assistant on or off.
func (h *Handler) PutAssistant(ctx context.Context, req oapi.PutAssistantRequestObject) (oapi.PutAssistantResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	if req.Body == nil {
		return oapi.PutAssistant400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(
			apierror.New(ctx, apierror.BadRequest, "The request body is missing."))}, nil
	}
	s, err := h.service.Set(ctx, user, m, Kind(req.Assistant), req.Body.Enabled)
	switch {
	case errors.Is(err, ErrForbidden):
		return oapi.PutAssistant403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	case errors.Is(err, ErrNotFound):
		return oapi.PutAssistant404JSONResponse{NotFoundJSONResponse: notFound(ctx)}, nil
	case errors.Is(err, ErrUnavailable):
		return oapi.PutAssistant409JSONResponse{ConflictJSONResponse: oapi.ConflictJSONResponse(apierror.New(ctx,
			apierror.AssistantUnavailable, "This assistant is not available yet."))}, nil
	case errors.Is(err, ErrNotConfigured):
		return oapi.PutAssistant503JSONResponse{ServiceUnavailableJSONResponse: oapi.ServiceUnavailableJSONResponse(apierror.New(ctx,
			apierror.ProviderNotConfigured, "This server has no AI model."))}, nil
	case err != nil:
		return nil, err
	}
	return oapi.PutAssistant200JSONResponse(settingToAPI(s)), nil
}

// ListSuggestions lists the suggestions the caller may see.
func (h *Handler) ListSuggestions(ctx context.Context, req oapi.ListSuggestionsRequestObject) (oapi.ListSuggestionsResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	p := req.Params
	cursor, limit := "", 0
	if p.Cursor != nil {
		cursor = *p.Cursor
	}
	if p.Limit != nil {
		limit = int(*p.Limit)
		if limit < 1 || limit > MaxPageSize {
			return oapi.ListSuggestions400JSONResponse{BadRequestJSONResponse: invalidParam(ctx, "limit")}, nil
		}
	}
	f := Filter{Pending: p.Pending}
	if p.Assistant != nil {
		if _, ok := Lookup(Kind(*p.Assistant)); !ok {
			return oapi.ListSuggestions400JSONResponse{BadRequestJSONResponse: invalidParam(ctx, "assistant")}, nil
		}
		f.Kind = Kind(*p.Assistant)
	}
	switch {
	case p.SubjectType != nil && p.SubjectId != nil:
		f.SubjectType, f.SubjectID = *p.SubjectType, uuid.UUID(*p.SubjectId)
	case p.SubjectType != nil:
		return oapi.ListSuggestions400JSONResponse{BadRequestJSONResponse: invalidParam(ctx, "subject_id")}, nil
	case p.SubjectId != nil:
		return oapi.ListSuggestions400JSONResponse{BadRequestJSONResponse: invalidParam(ctx, "subject_type")}, nil
	}
	page, next, err := h.service.List(ctx, user, m, f, cursor, limit)
	switch {
	case errors.Is(err, ErrInvalidCursor):
		return oapi.ListSuggestions400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(
			apierror.New(ctx, apierror.InvalidCursor, "The cursor is not valid for this request."))}, nil
	case errors.Is(err, ErrForbidden):
		return oapi.ListSuggestions403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	case err != nil:
		return nil, err
	}
	out := oapi.SuggestionPage{Data: make([]oapi.Suggestion, len(page))}
	for i, s := range page {
		if out.Data[i], err = suggestionToAPI(s); err != nil {
			return nil, err
		}
	}
	if next != "" {
		out.Page.NextCursor = &next
	}
	return oapi.ListSuggestions200JSONResponse(out), nil
}

// DismissSuggestion throws a suggestion away.
func (h *Handler) DismissSuggestion(ctx context.Context, req oapi.DismissSuggestionRequestObject) (oapi.DismissSuggestionResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	s, err := h.service.Dismiss(ctx, user, m, uuid.UUID(req.SuggestionId))
	switch {
	case errors.Is(err, ErrNotFound):
		return oapi.DismissSuggestion404JSONResponse{NotFoundJSONResponse: notFound(ctx)}, nil
	case errors.Is(err, ErrForbidden):
		return oapi.DismissSuggestion403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	case errors.Is(err, ErrNotPending):
		return oapi.DismissSuggestion409JSONResponse{ConflictJSONResponse: oapi.ConflictJSONResponse(apierror.New(ctx,
			apierror.Conflict, "The suggestion is no longer waiting."))}, nil
	case err != nil:
		return nil, err
	}
	out, err := suggestionToAPI(s)
	if err != nil {
		return nil, err
	}
	return oapi.DismissSuggestion200JSONResponse(out), nil
}

func settingToAPI(s Setting) oapi.Assistant {
	return oapi.Assistant{Assistant: oapi.AssistantKind(s.Kind), Available: s.Available, Enabled: s.Enabled, UpdatedAt: s.UpdatedAt}
}

func suggestionToAPI(s Suggestion) (oapi.Suggestion, error) {
	body := map[string]any{}
	if err := json.Unmarshal(s.Body, &body); err != nil {
		return oapi.Suggestion{}, errors.New("assist: a stored suggestion is not a JSON object")
	}
	return oapi.Suggestion{
		Id: s.ID, Assistant: oapi.AssistantKind(s.Kind), SubjectType: s.SubjectType, SubjectId: s.SubjectID,
		PersonId: uuidPtr(s.PersonID), Status: oapi.SuggestionStatus(s.Status), Body: body,
		DecidedBy: uuidPtr(s.DecidedBy), DecidedAt: s.DecidedAt, ExpiresAt: s.ExpiresAt, CreatedAt: s.CreatedAt,
	}, nil
}

func uuidPtr(id *uuid.UUID) *openapi_types.UUID {
	if id == nil {
		return nil
	}
	return id
}

func notFound(ctx context.Context) oapi.NotFoundJSONResponse {
	return oapi.NotFoundJSONResponse(apierror.New(ctx, apierror.NotFound, "The resource was not found."))
}

func forbidden(ctx context.Context) oapi.ForbiddenJSONResponse {
	return oapi.ForbiddenJSONResponse(apierror.New(ctx, apierror.PermissionDenied,
		"The caller is not allowed to perform this action."))
}

func invalidParam(ctx context.Context, name string) oapi.BadRequestJSONResponse {
	return oapi.BadRequestJSONResponse(apierror.New(ctx, apierror.BadRequest, "The request is malformed.",
		apierror.Detail(name, apierror.DetailInvalid, "The parameter is missing or invalid.")))
}

// CheckMailingCompliance queues the compliance check of a mailing.
func (h *Handler) CheckMailingCompliance(ctx context.Context, req oapi.CheckMailingComplianceRequestObject) (oapi.CheckMailingComplianceResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	at, err := h.service.CheckMailing(ctx, user, m, uuid.UUID(req.MailingId))
	switch {
	case errors.Is(err, ErrForbidden):
		return oapi.CheckMailingCompliance403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	case errors.Is(err, ErrNotFound):
		return oapi.CheckMailingCompliance404JSONResponse{NotFoundJSONResponse: notFound(ctx)}, nil
	case errors.Is(err, ErrAssistantOff):
		return oapi.CheckMailingCompliance409JSONResponse{ConflictJSONResponse: oapi.ConflictJSONResponse(apierror.New(ctx,
			apierror.AssistantOff, "The compliance check is off in this workspace."))}, nil
	case errors.Is(err, ErrNotDraft):
		return oapi.CheckMailingCompliance409JSONResponse{ConflictJSONResponse: oapi.ConflictJSONResponse(apierror.New(ctx,
			apierror.Conflict, "Only a mailing that can still change is checked."))}, nil
	case errors.Is(err, ErrNotConfigured):
		return oapi.CheckMailingCompliance503JSONResponse{ServiceUnavailableJSONResponse: oapi.ServiceUnavailableJSONResponse(apierror.New(ctx,
			apierror.ProviderNotConfigured, "This server has no AI model."))}, nil
	case err != nil:
		return nil, err
	}
	return oapi.CheckMailingCompliance202JSONResponse{MailingId: req.MailingId, RequestedAt: at}, nil
}

// AskIntake queues the intake assistant on an email waiting to be filed.
func (h *Handler) AskIntake(ctx context.Context, req oapi.AskIntakeRequestObject) (oapi.AskIntakeResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	at, err := h.service.AskIntake(ctx, user, m, uuid.UUID(req.EmailId))
	switch {
	case errors.Is(err, ErrForbidden):
		return oapi.AskIntake403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	case errors.Is(err, ErrNotFound):
		return oapi.AskIntake404JSONResponse{NotFoundJSONResponse: notFound(ctx)}, nil
	case errors.Is(err, ErrAssistantOff):
		return oapi.AskIntake409JSONResponse{ConflictJSONResponse: oapi.ConflictJSONResponse(apierror.New(ctx,
			apierror.AssistantOff, "The intake assistant is off in this workspace."))}, nil
	case errors.Is(err, ErrNotPending):
		return oapi.AskIntake409JSONResponse{ConflictJSONResponse: oapi.ConflictJSONResponse(apierror.New(ctx,
			apierror.Conflict, "The email is filed already."))}, nil
	case errors.Is(err, ErrNotConfigured):
		return oapi.AskIntake503JSONResponse{ServiceUnavailableJSONResponse: oapi.ServiceUnavailableJSONResponse(apierror.New(ctx,
			apierror.ProviderNotConfigured, "This server has no AI model."))}, nil
	case err != nil:
		return nil, err
	}
	return oapi.AskIntake202JSONResponse{SubjectId: req.EmailId, RequestedAt: at}, nil
}

// ApproveSuggestion does what a suggestion proposes.
func (h *Handler) ApproveSuggestion(ctx context.Context, req oapi.ApproveSuggestionRequestObject) (oapi.ApproveSuggestionResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	var in ApproveInput
	if b := req.Body; b != nil {
		if b.Summary != nil {
			in.Summary = *b.Summary
		}
		in.Briefing.Headline = b.Headline
		if b.Themes != nil {
			in.Briefing.HasThemes = true
			for _, t := range *b.Themes {
				in.Briefing.Themes = append(in.Briefing.Themes, BriefingTheme{Theme: t.Theme, Cases: int64(t.Cases)})
			}
		}
		if b.Solved != nil {
			in.Briefing.HasSolved, in.Briefing.Solved = true, *b.Solved
		}
		for _, f := range []struct {
			from *string
			to   *string
		}{{b.Subject, &in.Step.Subject}, {b.Text, &in.Step.Text}, {b.Note, &in.Step.Note}} {
			if f.from != nil {
				*f.to = *f.from
			}
		}
	}
	out, err := h.service.Approve(ctx, user, m, uuid.UUID(req.SuggestionId), in)
	var applyErr *ApplyError
	switch {
	case errors.As(err, &applyErr):
		return oapi.ApproveSuggestion422JSONResponse{ValidationFailedJSONResponse: oapi.ValidationFailedJSONResponse(apierror.New(ctx,
			apierror.ValidationFailed, applyErr.Message))}, nil
	case errors.Is(err, ErrForbidden):
		return oapi.ApproveSuggestion403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	case errors.Is(err, ErrNotFound):
		return oapi.ApproveSuggestion404JSONResponse{NotFoundJSONResponse: notFound(ctx)}, nil
	case errors.Is(err, ErrNotPending):
		return oapi.ApproveSuggestion409JSONResponse{ConflictJSONResponse: oapi.ConflictJSONResponse(apierror.New(ctx,
			apierror.Conflict, "The suggestion is no longer waiting."))}, nil
	case errors.Is(err, ErrNoMail):
		return oapi.ApproveSuggestion503JSONResponse{ServiceUnavailableJSONResponse: oapi.ServiceUnavailableJSONResponse(apierror.New(ctx,
			apierror.ProviderNotConfigured, "This server cannot send email."))}, nil
	case errors.Is(err, ErrMailboxRequired):
		return oapi.ApproveSuggestion409JSONResponse{ConflictJSONResponse: oapi.ConflictJSONResponse(apierror.New(ctx,
			apierror.MailboxRequired, "Connect your mailbox to send this email."))}, nil
	case errors.Is(err, ErrMailboxNeedsReconnect):
		return oapi.ApproveSuggestion409JSONResponse{ConflictJSONResponse: oapi.ConflictJSONResponse(apierror.New(ctx,
			apierror.MailboxNeedsReconnect, "Your mailbox needs connecting again."))}, nil
	case errors.Is(err, ErrNothingToApprove):
		return oapi.ApproveSuggestion409JSONResponse{ConflictJSONResponse: oapi.ConflictJSONResponse(apierror.New(ctx,
			apierror.Conflict, "The suggestion proposes nothing to do."))}, nil
	case err != nil:
		return nil, err
	}
	s, err := suggestionToAPI(out.Suggestion)
	if err != nil {
		return nil, err
	}
	resp := oapi.ApproveSuggestion200JSONResponse{Suggestion: s}
	if out.CaseID != uuid.Nil {
		resp.PersonId, resp.CaseId, resp.CaseNumber = &out.PersonID, &out.CaseID, &out.CaseNumber
	}
	return resp, nil
}

// WriteBriefing queues this week's briefing.
func (h *Handler) WriteBriefing(ctx context.Context, _ oapi.WriteBriefingRequestObject) (oapi.WriteBriefingResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	subject, at, err := h.service.WriteBriefing(ctx, user, m)
	switch {
	case errors.Is(err, ErrForbidden):
		return oapi.WriteBriefing403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	case errors.Is(err, ErrAssistantOff):
		return oapi.WriteBriefing409JSONResponse{ConflictJSONResponse: oapi.ConflictJSONResponse(apierror.New(ctx,
			apierror.AssistantOff, "The weekly briefing is off in this workspace."))}, nil
	case errors.Is(err, ErrNotConfigured):
		return oapi.WriteBriefing503JSONResponse{ServiceUnavailableJSONResponse: oapi.ServiceUnavailableJSONResponse(apierror.New(ctx,
			apierror.ProviderNotConfigured, "This server has no AI model."))}, nil
	case err != nil:
		return nil, err
	}
	return oapi.WriteBriefing202JSONResponse{SubjectId: subject, RequestedAt: at}, nil
}

// GetCaseAgent returns the case agent on a case (decision 0098).
func (h *Handler) GetCaseAgent(ctx context.Context, req oapi.GetCaseAgentRequestObject) (oapi.GetCaseAgentResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	a, err := h.service.GetCaseAgent(ctx, user, m, uuid.UUID(req.CaseId))
	switch {
	case errors.Is(err, ErrForbidden):
		return oapi.GetCaseAgent403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	case errors.Is(err, ErrNotFound):
		return oapi.GetCaseAgent404JSONResponse{NotFoundJSONResponse: notFound(ctx)}, nil
	case err != nil:
		return nil, err
	}
	return oapi.GetCaseAgent200JSONResponse(caseAgentToAPI(a)), nil
}

// SetCaseAgent starts, pauses or stops the case agent on a case.
func (h *Handler) SetCaseAgent(ctx context.Context, req oapi.SetCaseAgentRequestObject) (oapi.SetCaseAgentResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	if req.Body == nil {
		return oapi.SetCaseAgent400JSONResponse{BadRequestJSONResponse: invalidParam(ctx, "state")}, nil
	}
	a, err := h.service.SetCaseAgent(ctx, user, m, uuid.UUID(req.CaseId), string(req.Body.State))
	var applyErr *ApplyError
	switch {
	case errors.As(err, &applyErr):
		return oapi.SetCaseAgent422JSONResponse{ValidationFailedJSONResponse: oapi.ValidationFailedJSONResponse(apierror.New(ctx,
			apierror.ValidationFailed, applyErr.Message))}, nil
	case errors.Is(err, ErrForbidden):
		return oapi.SetCaseAgent403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	case errors.Is(err, ErrNotFound):
		return oapi.SetCaseAgent404JSONResponse{NotFoundJSONResponse: notFound(ctx)}, nil
	case errors.Is(err, ErrAssistantOff):
		return oapi.SetCaseAgent409JSONResponse{ConflictJSONResponse: oapi.ConflictJSONResponse(apierror.New(ctx,
			apierror.AssistantOff, "The case agent is off in this workspace."))}, nil
	case errors.Is(err, ErrNotConfigured):
		return oapi.SetCaseAgent503JSONResponse{ServiceUnavailableJSONResponse: oapi.ServiceUnavailableJSONResponse(apierror.New(ctx,
			apierror.ProviderNotConfigured, "This server has no AI model."))}, nil
	case err != nil:
		return nil, err
	}
	return oapi.SetCaseAgent200JSONResponse(caseAgentToAPI(a)), nil
}

func caseAgentToAPI(a CaseAgent) oapi.CaseAgent {
	out := oapi.CaseAgent{
		State: oapi.CaseAgentState(a.State), StartedBy: uuidPtr(a.StartedBy), AgencyId: uuidPtr(a.AgencyID),
		NextCheckAt: a.NextCheckAt, WaitReason: a.WaitReason, LastRunAt: a.LastRunAt,
	}
	if a.LastOutcome != nil {
		o := oapi.CaseAgentLastOutcome(*a.LastOutcome)
		out.LastOutcome = &o
	}
	return out
}

// ListAskConversations lists the caller's conversations with Ask Writ.
func (h *Handler) ListAskConversations(ctx context.Context, req oapi.ListAskConversationsRequestObject) (oapi.ListAskConversationsResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	cursor, limit := "", 0
	if req.Params.Cursor != nil {
		cursor = *req.Params.Cursor
	}
	if req.Params.Limit != nil {
		limit = int(*req.Params.Limit)
		if limit < 1 || limit > MaxPageSize {
			return oapi.ListAskConversations400JSONResponse{BadRequestJSONResponse: invalidParam(ctx, "limit")}, nil
		}
	}
	list, next, enabled, err := h.service.AskConversations(ctx, user, m, cursor, limit)
	switch {
	case errors.Is(err, ErrForbidden):
		return oapi.ListAskConversations403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	case errors.Is(err, ErrInvalidCursor):
		return oapi.ListAskConversations400JSONResponse{BadRequestJSONResponse: invalidParam(ctx, "cursor")}, nil
	case err != nil:
		return nil, err
	}
	out := oapi.AskConversationPage{Enabled: enabled, Data: make([]oapi.AskConversationSummary, len(list))}
	for i, c := range list {
		out.Data[i] = oapi.AskConversationSummary{Id: c.ID, Question: c.Question, CreatedAt: c.CreatedAt}
	}
	if next != "" {
		out.Page.NextCursor = &next
	}
	return oapi.ListAskConversations200JSONResponse(out), nil
}

// GetAskConversation returns one of the caller's conversations.
func (h *Handler) GetAskConversation(ctx context.Context, req oapi.GetAskConversationRequestObject) (oapi.GetAskConversationResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	c, err := h.service.AskConversation(ctx, user, m, req.ConversationId)
	switch {
	case errors.Is(err, ErrForbidden):
		return oapi.GetAskConversation403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	case errors.Is(err, ErrNotFound):
		return oapi.GetAskConversation404JSONResponse{NotFoundJSONResponse: notFound(ctx)}, nil
	case err != nil:
		return nil, err
	}
	return oapi.GetAskConversation200JSONResponse(askToAPI(c)), nil
}

// AskWrit starts a conversation with a question.
func (h *Handler) AskWrit(ctx context.Context, req oapi.AskWritRequestObject) (oapi.AskWritResponseObject, error) {
	if req.Body == nil {
		return oapi.AskWrit400JSONResponse{BadRequestJSONResponse: invalidParam(ctx, "question")}, nil
	}
	c, no, err := h.ask(ctx, uuid.Nil, req.Body.Question)
	switch {
	case err != nil:
		return nil, err
	case no == nil:
		return oapi.AskWrit202JSONResponse(askToAPI(c)), nil
	}
	switch no.status {
	case http.StatusBadRequest:
		return oapi.AskWrit400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(no.body)}, nil
	case http.StatusForbidden:
		return oapi.AskWrit403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(no.body)}, nil
	case http.StatusConflict:
		return oapi.AskWrit409JSONResponse{ConflictJSONResponse: oapi.ConflictJSONResponse(no.body)}, nil
	case http.StatusTooManyRequests:
		return oapi.AskWrit429JSONResponse{TooManyRequestsJSONResponse: oapi.TooManyRequestsJSONResponse{Body: no.body}}, nil
	default:
		return oapi.AskWrit503JSONResponse{ServiceUnavailableJSONResponse: oapi.ServiceUnavailableJSONResponse(no.body)}, nil
	}
}

// AskWritAgain asks a further question in a conversation.
func (h *Handler) AskWritAgain(ctx context.Context, req oapi.AskWritAgainRequestObject) (oapi.AskWritAgainResponseObject, error) {
	if req.Body == nil {
		return oapi.AskWritAgain400JSONResponse{BadRequestJSONResponse: invalidParam(ctx, "question")}, nil
	}
	if req.ConversationId == uuid.Nil {
		return oapi.AskWritAgain404JSONResponse{NotFoundJSONResponse: notFound(ctx)}, nil
	}
	c, no, err := h.ask(ctx, req.ConversationId, req.Body.Question)
	switch {
	case err != nil:
		return nil, err
	case no == nil:
		return oapi.AskWritAgain202JSONResponse(askToAPI(c)), nil
	}
	switch no.status {
	case http.StatusBadRequest:
		return oapi.AskWritAgain400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(no.body)}, nil
	case http.StatusForbidden:
		return oapi.AskWritAgain403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(no.body)}, nil
	case http.StatusNotFound:
		return oapi.AskWritAgain404JSONResponse{NotFoundJSONResponse: oapi.NotFoundJSONResponse(no.body)}, nil
	case http.StatusConflict:
		return oapi.AskWritAgain409JSONResponse{ConflictJSONResponse: oapi.ConflictJSONResponse(no.body)}, nil
	case http.StatusTooManyRequests:
		return oapi.AskWritAgain429JSONResponse{TooManyRequestsJSONResponse: oapi.TooManyRequestsJSONResponse{Body: no.body}}, nil
	default:
		return oapi.AskWritAgain503JSONResponse{ServiceUnavailableJSONResponse: oapi.ServiceUnavailableJSONResponse(no.body)}, nil
	}
}

// ApproveAskPlan does items of a plan.
func (h *Handler) ApproveAskPlan(ctx context.Context, req oapi.ApproveAskPlanRequestObject) (oapi.ApproveAskPlanResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	if req.Body == nil {
		return oapi.ApproveAskPlan400JSONResponse{BadRequestJSONResponse: invalidParam(ctx, "items")}, nil
	}
	edits := make([]PlanEdit, len(req.Body.Items))
	for i, it := range req.Body.Items {
		edits[i] = PlanEdit{ID: it.Id, Text: it.Text, AssigneeID: it.AssigneeId}
		if it.Subject != nil {
			edits[i].Subject = *it.Subject
		}
		if it.DueOn != nil {
			edits[i].DueOn = &it.DueOn.Time
		}
	}
	c, err := h.service.ApprovePlan(ctx, user, m, req.ConversationId, req.MessageId, edits)
	switch {
	case errors.Is(err, ErrBadPlan):
		return oapi.ApproveAskPlan400JSONResponse{BadRequestJSONResponse: invalidParam(ctx, "items")}, nil
	case errors.Is(err, ErrForbidden):
		return oapi.ApproveAskPlan403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	case errors.Is(err, ErrNotFound):
		return oapi.ApproveAskPlan404JSONResponse{NotFoundJSONResponse: notFound(ctx)}, nil
	case errors.Is(err, ErrPlanOver):
		return oapi.ApproveAskPlan409JSONResponse{ConflictJSONResponse: oapi.ConflictJSONResponse(apierror.New(ctx, apierror.Conflict,
			"The plan is over: it could be approved for 7 days."))}, nil
	case errors.Is(err, ErrNoMail):
		return oapi.ApproveAskPlan503JSONResponse{ServiceUnavailableJSONResponse: oapi.ServiceUnavailableJSONResponse(apierror.New(ctx,
			apierror.ProviderNotConfigured, "This server cannot send email from people's own mailboxes."))}, nil
	case errors.Is(err, ErrMailboxRequired):
		return oapi.ApproveAskPlan409JSONResponse{ConflictJSONResponse: oapi.ConflictJSONResponse(apierror.New(ctx,
			apierror.MailboxRequired, "Connect your mailbox to send these emails."))}, nil
	case errors.Is(err, ErrMailboxNeedsReconnect):
		return oapi.ApproveAskPlan409JSONResponse{ConflictJSONResponse: oapi.ConflictJSONResponse(apierror.New(ctx,
			apierror.MailboxNeedsReconnect, "Your mailbox needs connecting again."))}, nil
	case err != nil:
		return nil, err
	}
	return oapi.ApproveAskPlan200JSONResponse(askToAPI(c)), nil
}

func planToAPI(p *Plan) *oapi.AskPlan {
	if p == nil {
		return nil
	}
	out := &oapi.AskPlan{ExpiresAt: p.ExpiresAt, Expired: p.Expired, Items: make([]oapi.AskPlanItem, len(p.Items))}
	for i, it := range p.Items {
		row := oapi.AskPlanItem{Id: it.ID, Kind: oapi.AskPlanItemKind(it.Kind), Status: oapi.AskPlanItemStatus(it.Status), Text: it.Text,
			PersonId: it.PersonID, CaseId: it.CaseID, About: it.About, AssigneeId: it.AssigneeID, MadeId: it.MadeID}
		if it.CaseID != nil {
			row.CaseNumber = &it.CaseNumber
		}
		if it.DueOn != nil {
			row.DueOn = &openapi_types.Date{Time: *it.DueOn}
		}
		if it.Filter != nil {
			filter := contacts.ListFilterToAPI(*it.Filter)
			row.Filter, row.Matches = &filter, &it.Matches
		}
		if it.To != "" {
			row.Subject, row.To = &it.Subject, &it.To
		}
		if it.Problem != "" {
			problem := oapi.AskPlanItemProblem(it.Problem)
			row.Problem = &problem
		}
		out.Items[i] = row
	}
	return out
}

// askRefusal is why a question was not taken.
type askRefusal struct {
	status int
	body   oapi.Error
}

func (h *Handler) ask(ctx context.Context, id uuid.UUID, question string) (AskConversation, *askRefusal, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return AskConversation{}, nil, err
	}
	c, err := h.service.AskWrit(ctx, user, m, id, question)
	no := func(status int, code apierror.Code, message string) (AskConversation, *askRefusal, error) {
		return AskConversation{}, &askRefusal{status, oapi.Error(apierror.New(ctx, code, message))}, nil
	}
	switch {
	case errors.Is(err, ErrBadQuestion):
		return AskConversation{}, &askRefusal{http.StatusBadRequest, oapi.Error(invalidParam(ctx, "question"))}, nil
	case errors.Is(err, ErrForbidden):
		return AskConversation{}, &askRefusal{http.StatusForbidden, oapi.Error(forbidden(ctx))}, nil
	case errors.Is(err, ErrNotFound):
		return AskConversation{}, &askRefusal{http.StatusNotFound, oapi.Error(notFound(ctx))}, nil
	case errors.Is(err, ErrAssistantOff):
		return no(http.StatusConflict, apierror.AssistantOff, "Ask Writ is off in this workspace.")
	case errors.Is(err, ErrAskBusy):
		return no(http.StatusConflict, apierror.Conflict, "The conversation takes no question now: the last one is being answered, or it is full.")
	case errors.Is(err, ErrAskLimit):
		return no(http.StatusTooManyRequests, apierror.RateLimited, fmt.Sprintf("A person may ask %d questions a day in a workspace.", AskPerDay))
	case errors.Is(err, ErrNotConfigured):
		return no(http.StatusServiceUnavailable, apierror.ProviderNotConfigured, "This server has no AI model.")
	}
	return c, nil, err
}

func askToAPI(c AskConversation) oapi.AskConversation {
	out := oapi.AskConversation{Id: c.ID, CreatedAt: c.CreatedAt, CanAsk: len(c.Messages) < AskPerConversation, Messages: make([]oapi.AskMessage, len(c.Messages))}
	for i, m := range c.Messages {
		msg := oapi.AskMessage{Id: m.ID, Question: m.Question, Status: oapi.AskStatus(m.Status), Answer: m.Answer, CreatedAt: m.CreatedAt, AnsweredAt: m.AnsweredAt, Plan: planToAPI(m.Plan),
			Steps: make([]oapi.AskStep, len(m.Steps)), Records: make([]oapi.AskRecord, len(m.Records))}
		for j, s := range m.Steps {
			msg.Steps[j] = oapi.AskStep{Kind: oapi.AskStepKind(s.Kind), Found: s.Found}
		}
		for j, r := range m.Records {
			msg.Records[j] = oapi.AskRecord{Ref: r.Ref, Kind: oapi.AskRecordKind(r.Kind), Id: r.ID, Label: r.Label}
		}
		out.Messages[i] = msg
	}
	return out
}
