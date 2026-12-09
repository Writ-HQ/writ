package forms

import (
	"context"
	"errors"
	"net/http"

	"github.com/google/uuid"

	"github.com/Writ-HQ/writ/api/internal/apierror"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/oapi"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

// Handler implements the signup form operations of
// oapi.StrictServerInterface: the team's, under a tenant, and the public
// ones, which no one signs in for.
type Handler struct {
	service *Service
}

// NewHandler returns a Handler.
func NewHandler(service *Service) *Handler {
	return &Handler{service: service}
}

var (
	errNoUser       = errors.New("forms: handler reached without an authenticated user")
	errNoMembership = errors.New("forms: handler reached without a resolved tenant")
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
	case errors.Is(err, ErrNoFiles):
		return http.StatusServiceUnavailable, apierror.New(ctx, apierror.ProviderNotConfigured, "File storage is not set up on this server.")
	case errors.Is(err, ErrMailOff):
		return http.StatusServiceUnavailable, apierror.New(ctx, apierror.ProviderNotConfigured, "Email is not set up on this server.")
	case errors.Is(err, ErrNoSettings):
		return http.StatusConflict, apierror.New(ctx, apierror.MailSettingsRequired,
			"Set who the tenant's email is from, and its postal address, before opening a form.")
	}
	return 0, oapi.Error{}
}

func invalidParam(ctx context.Context, name string) oapi.Error {
	return apierror.New(ctx, apierror.BadRequest, "The request is malformed.",
		apierror.Detail(name, apierror.DetailInvalid, "The parameter is missing or invalid."))
}

// ListSignupForms lists the tenant's forms.
func (h *Handler) ListSignupForms(ctx context.Context, req oapi.ListSignupFormsRequestObject) (oapi.ListSignupFormsResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	cursor := ""
	if req.Params.Cursor != nil {
		cursor = *req.Params.Cursor
	}
	limit := 0
	if req.Params.Limit != nil {
		limit = int(*req.Params.Limit)
		if limit < 1 || limit > MaxPageSize {
			return oapi.ListSignupForms400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(invalidParam(ctx, "limit"))}, nil
		}
	}
	page, next, err := h.service.List(ctx, user, m, cursor, limit)
	if err != nil {
		switch status, body := problem(ctx, err); status {
		case http.StatusBadRequest:
			return oapi.ListSignupForms400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(body)}, nil
		case http.StatusForbidden:
			return oapi.ListSignupForms403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(body)}, nil
		default:
			return nil, err
		}
	}
	out := oapi.SignupFormPage{Data: make([]oapi.SignupForm, len(page))}
	for i, f := range page {
		out.Data[i] = toAPIForm(f)
	}
	if next != "" {
		out.Page.NextCursor = &next
	}
	return oapi.ListSignupForms200JSONResponse(out), nil
}

// CreateSignupForm makes a form.
func (h *Handler) CreateSignupForm(ctx context.Context, req oapi.CreateSignupFormRequestObject) (oapi.CreateSignupFormResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	if !m.Role.Can(tenants.FormManage) {
		_, body := problem(ctx, ErrForbidden)
		return oapi.CreateSignupForm403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(body)}, nil
	}
	if req.Body == nil {
		return oapi.CreateSignupForm400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(invalidParam(ctx, "body"))}, nil
	}
	b := req.Body
	d := Draft{Name: b.Name, EN: fromAPIContent(b.En), FR: fromAPIContent(b.Fr)}
	if b.AskPhone != nil {
		d.AskPhone = *b.AskPhone
	}
	if b.TagIds != nil {
		d.TagIDs = *b.TagIds
	}
	if b.Status != nil {
		d.Status = Status(*b.Status)
	}
	f, err := h.service.Create(ctx, user, m, d)
	if err != nil {
		switch status, body := problem(ctx, err); status {
		case http.StatusForbidden:
			return oapi.CreateSignupForm403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(body)}, nil
		case http.StatusConflict:
			return oapi.CreateSignupForm409JSONResponse{ConflictJSONResponse: oapi.ConflictJSONResponse(body)}, nil
		case http.StatusUnprocessableEntity:
			return oapi.CreateSignupForm422JSONResponse{ValidationFailedJSONResponse: oapi.ValidationFailedJSONResponse(body)}, nil
		default:
			return nil, err
		}
	}
	return oapi.CreateSignupForm201JSONResponse(toAPIForm(f)), nil
}

// GetSignupForm returns one form.
func (h *Handler) GetSignupForm(ctx context.Context, req oapi.GetSignupFormRequestObject) (oapi.GetSignupFormResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	f, err := h.service.Get(ctx, user, m, req.FormId)
	if err != nil {
		switch status, body := problem(ctx, err); status {
		case http.StatusForbidden:
			return oapi.GetSignupForm403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(body)}, nil
		case http.StatusNotFound:
			return oapi.GetSignupForm404JSONResponse{NotFoundJSONResponse: oapi.NotFoundJSONResponse(body)}, nil
		default:
			return nil, err
		}
	}
	return oapi.GetSignupForm200JSONResponse(toAPIForm(f)), nil
}

// UpdateSignupForm changes a form.
func (h *Handler) UpdateSignupForm(ctx context.Context, req oapi.UpdateSignupFormRequestObject) (oapi.UpdateSignupFormResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	if !m.Role.Can(tenants.FormManage) {
		_, body := problem(ctx, ErrForbidden)
		return oapi.UpdateSignupForm403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(body)}, nil
	}
	if req.Body == nil {
		return oapi.UpdateSignupForm400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(invalidParam(ctx, "body"))}, nil
	}
	b := req.Body
	p := Patch{Name: b.Name, AskPhone: b.AskPhone}
	if b.En != nil {
		c := fromAPIContent(*b.En)
		p.EN = &c
	}
	if b.Fr != nil {
		c := fromAPIContent(*b.Fr)
		p.FR = &c
	}
	if b.TagIds != nil {
		ids := []uuid.UUID(*b.TagIds)
		p.TagIDs = &ids
	}
	if b.Status != nil {
		st := Status(*b.Status)
		p.Status = &st
	}
	f, err := h.service.Update(ctx, user, m, req.FormId, p)
	if err != nil {
		switch status, body := problem(ctx, err); status {
		case http.StatusForbidden:
			return oapi.UpdateSignupForm403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(body)}, nil
		case http.StatusNotFound:
			return oapi.UpdateSignupForm404JSONResponse{NotFoundJSONResponse: oapi.NotFoundJSONResponse(body)}, nil
		case http.StatusConflict:
			return oapi.UpdateSignupForm409JSONResponse{ConflictJSONResponse: oapi.ConflictJSONResponse(body)}, nil
		case http.StatusUnprocessableEntity:
			return oapi.UpdateSignupForm422JSONResponse{ValidationFailedJSONResponse: oapi.ValidationFailedJSONResponse(body)}, nil
		default:
			return nil, err
		}
	}
	return oapi.UpdateSignupForm200JSONResponse(toAPIForm(f)), nil
}

// DeleteSignupForm deletes a form; its link stops working.
func (h *Handler) DeleteSignupForm(ctx context.Context, req oapi.DeleteSignupFormRequestObject) (oapi.DeleteSignupFormResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	if err := h.service.Delete(ctx, user, m, req.FormId); err != nil {
		switch status, body := problem(ctx, err); status {
		case http.StatusForbidden:
			return oapi.DeleteSignupForm403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(body)}, nil
		case http.StatusNotFound:
			return oapi.DeleteSignupForm404JSONResponse{NotFoundJSONResponse: oapi.NotFoundJSONResponse(body)}, nil
		default:
			return nil, err
		}
	}
	return oapi.DeleteSignupForm204Response{}, nil
}

// GetPublicSignupForm returns what an open form's page shows.
func (h *Handler) GetPublicSignupForm(ctx context.Context, req oapi.GetPublicSignupFormRequestObject) (oapi.GetPublicSignupFormResponseObject, error) {
	f, err := h.service.PublicForm(ctx, req.Params.Key)
	if errors.Is(err, ErrNotFound) {
		_, body := problem(ctx, err)
		return oapi.GetPublicSignupForm404JSONResponse{NotFoundJSONResponse: oapi.NotFoundJSONResponse(body)}, nil
	}
	if err != nil {
		return nil, err
	}
	return oapi.GetPublicSignupForm200JSONResponse{
		Key: f.Key, En: toPublicContent(f.EN), Fr: toPublicContent(f.FR), AskPhone: f.AskPhone, Picture: toAPIPicture(f.Picture),
		Organisation: oapi.SignupOrganisation{
			Name: f.Organisation.Name, PostalAddress: f.Organisation.PostalAddress, Email: f.Organisation.Email,
		},
	}, nil
}

// SignUp asks to join through a form. The answer is the same whether or
// not the address is already known.
func (h *Handler) SignUp(ctx context.Context, req oapi.SignUpRequestObject) (oapi.SignUpResponseObject, error) {
	if req.Body == nil {
		return oapi.SignUp400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(invalidParam(ctx, "body"))}, nil
	}
	b := req.Body
	err := h.service.SignUp(ctx, req.Params.Key, Request{
		FirstName: b.FirstName, LastName: deref(b.LastName), Email: b.Email, Phone: deref(b.Phone),
		Language: string(b.Language), Consent: b.Consent, Website: deref(b.Website),
	})
	if err != nil {
		switch status, body := problem(ctx, err); status {
		case http.StatusNotFound:
			return oapi.SignUp404JSONResponse{NotFoundJSONResponse: oapi.NotFoundJSONResponse(body)}, nil
		case http.StatusUnprocessableEntity:
			return oapi.SignUp422JSONResponse{ValidationFailedJSONResponse: oapi.ValidationFailedJSONResponse(body)}, nil
		case http.StatusServiceUnavailable:
			return oapi.SignUp503JSONResponse{ServiceUnavailableJSONResponse: oapi.ServiceUnavailableJSONResponse(body)}, nil
		default:
			return nil, err
		}
	}
	return oapi.SignUp202Response{}, nil
}

// GetSignupConfirmation says what a confirmation link is for, changing
// nothing.
func (h *Handler) GetSignupConfirmation(ctx context.Context, req oapi.GetSignupConfirmationRequestObject) (oapi.GetSignupConfirmationResponseObject, error) {
	c, err := h.service.LookUpConfirmation(ctx, req.Params.Token)
	if errors.Is(err, ErrNotFound) {
		_, body := problem(ctx, err)
		return oapi.GetSignupConfirmation404JSONResponse{NotFoundJSONResponse: oapi.NotFoundJSONResponse(body)}, nil
	}
	if err != nil {
		return nil, err
	}
	return oapi.GetSignupConfirmation200JSONResponse(toAPIConfirmation(c)), nil
}

// ConfirmSignup follows a confirmation link.
func (h *Handler) ConfirmSignup(ctx context.Context, req oapi.ConfirmSignupRequestObject) (oapi.ConfirmSignupResponseObject, error) {
	c, err := h.service.Confirm(ctx, req.Params.Token)
	if errors.Is(err, ErrNotFound) {
		_, body := problem(ctx, err)
		return oapi.ConfirmSignup404JSONResponse{NotFoundJSONResponse: oapi.NotFoundJSONResponse(body)}, nil
	}
	if err != nil {
		return nil, err
	}
	return oapi.ConfirmSignup200JSONResponse(toAPIConfirmation(c)), nil
}

func fromAPIContent(c oapi.SignupFormContent) Content {
	return Content{Title: c.Title, Intro: deref(c.Intro), Thanks: deref(c.Thanks), PictureAlt: deref(c.PictureAlt)}
}

func toAPIContent(c Content) oapi.SignupFormContent {
	out := oapi.SignupFormContent{Title: c.Title, Intro: optional(c.Intro), Thanks: optional(c.Thanks), PictureAlt: optional(c.PictureAlt)}
	return out
}

// toPublicContent is toAPIContent without the thank-you message, which
// the public sees only once they confirm.
func toPublicContent(c Content) oapi.SignupFormContent {
	out := toAPIContent(c)
	out.Thanks = nil
	return out
}

func optional(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func toAPIPicture(p *Picture) *oapi.SignupFormPicture {
	if p == nil {
		return nil
	}
	return &oapi.SignupFormPicture{Id: p.ID, Width: p.Width, Height: p.Height}
}

func toAPIForm(f Form) oapi.SignupForm {
	tags := f.TagIDs
	if tags == nil {
		tags = []uuid.UUID{}
	}
	return oapi.SignupForm{
		Id: f.ID, Key: f.Key, Name: f.Name, Status: oapi.SignupFormStatus(f.Status),
		En: toAPIContent(f.EN), Fr: toAPIContent(f.FR), AskPhone: f.AskPhone, TagIds: tags, Picture: toAPIPicture(f.Picture),
		Stats:     oapi.SignupFormStats{Pending: int32(f.Stats.Pending), Confirmed: int32(f.Stats.Confirmed)}, //nolint:gosec // counts of one form's requests
		CreatedBy: f.CreatedBy, CreatedAt: f.CreatedAt.UTC(), UpdatedAt: f.UpdatedAt.UTC(),
	}
}

func toAPIConfirmation(c Confirmation) oapi.SignupConfirmation {
	return oapi.SignupConfirmation{
		OrganisationName: c.OrganisationName, Title: c.Title, Thanks: c.Thanks,
		Language: oapi.SignupConfirmationLanguage(c.Language), Confirmed: c.Confirmed,
	}
}
