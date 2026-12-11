package petitions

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

// Handler implements the petition operations of oapi.StrictServerInterface.
type Handler struct {
	service *Service
}

// NewHandler returns a Handler.
func NewHandler(s *Service) *Handler {
	return &Handler{service: s}
}

var (
	errNoUser       = errors.New("petitions: handler reached without an authenticated user")
	errNoMembership = errors.New("petitions: handler reached without a resolved tenant")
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
	var inv *InvalidError
	var con *ConflictError
	switch {
	case errors.Is(err, ErrNotFound):
		return http.StatusNotFound, apierror.New(ctx, apierror.NotFound, "The resource was not found.")
	case errors.Is(err, ErrForbidden):
		return http.StatusForbidden, apierror.New(ctx, apierror.PermissionDenied, "The caller is not allowed to perform this action.")
	case errors.Is(err, ErrInvalidCursor):
		return http.StatusBadRequest, apierror.New(ctx, apierror.InvalidCursor, "The cursor is not valid for this request.")
	case errors.Is(err, ErrNoSettings):
		return http.StatusConflict, apierror.New(ctx, apierror.MailSettingsRequired,
			"Set the workspace's mail settings first: the page says who is asking, and the link to confirm is sent in its name.")
	case errors.Is(err, ErrMailOff):
		return http.StatusServiceUnavailable, apierror.New(ctx, apierror.ProviderNotConfigured, "Email is not set up on this server.")
	case errors.As(err, &con):
		return http.StatusConflict, apierror.New(ctx, apierror.Conflict, con.Message)
	case errors.As(err, &inv):
		code := apierror.DetailInvalid
		if inv.Required {
			code = apierror.DetailRequired
		}
		return http.StatusUnprocessableEntity, apierror.New(ctx, apierror.ValidationFailed, "The request body is invalid.",
			apierror.Detail(inv.Field, code, inv.Message))
	}
	return 0, oapi.Error{}
}

func badParam(ctx context.Context, name string) oapi.Error {
	return apierror.New(ctx, apierror.BadRequest, "The request is malformed.",
		apierror.Detail(name, apierror.DetailInvalid, "The parameter is missing or invalid."))
}

func pageParams(cursor *string, limit *int32) (after string, size int, ok bool) {
	if cursor != nil {
		after = *cursor
	}
	if limit != nil {
		size = int(*limit)
		if size < 1 || size > MaxPageSize {
			return "", 0, false
		}
	}
	return after, size, true
}

// ---- Petitions ----

// ListPetitions lists the workspace's petitions.
func (h *Handler) ListPetitions(ctx context.Context, req oapi.ListPetitionsRequestObject) (oapi.ListPetitionsResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	p := req.Params
	cursor, limit, ok := pageParams(p.Cursor, p.Limit)
	if !ok {
		return oapi.ListPetitions400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(badParam(ctx, "limit"))}, nil
	}
	var status *Status
	if p.Status != nil {
		if !p.Status.Valid() {
			return oapi.ListPetitions400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(badParam(ctx, "status"))}, nil
		}
		status = new(Status(*p.Status))
	}
	page, next, err := h.service.List(ctx, user, m, status, cursor, limit)
	if err != nil {
		switch status, body := problem(ctx, err); status {
		case http.StatusBadRequest:
			return oapi.ListPetitions400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(body)}, nil
		case http.StatusForbidden:
			return oapi.ListPetitions403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(body)}, nil
		default:
			return nil, err
		}
	}
	out := oapi.PetitionPage{Data: make([]oapi.Petition, len(page))}
	for i, s := range page {
		out.Data[i] = petitionToAPI(s)
	}
	if next != "" {
		out.Page.NextCursor = &next
	}
	return oapi.ListPetitions200JSONResponse(out), nil
}

// CreatePetition writes a petition.
func (h *Handler) CreatePetition(ctx context.Context, req oapi.CreatePetitionRequestObject) (oapi.CreatePetitionResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	p, err := h.service.Create(ctx, user, m, petitionInput(req.Body))
	if err != nil {
		switch status, body := problem(ctx, err); status {
		case http.StatusForbidden:
			return oapi.CreatePetition403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(body)}, nil
		case http.StatusUnprocessableEntity:
			return oapi.CreatePetition422JSONResponse{ValidationFailedJSONResponse: oapi.ValidationFailedJSONResponse(body)}, nil
		default:
			return nil, err
		}
	}
	return oapi.CreatePetition201JSONResponse(petitionToAPI(p)), nil
}

// GetPetition returns a petition.
func (h *Handler) GetPetition(ctx context.Context, req oapi.GetPetitionRequestObject) (oapi.GetPetitionResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	p, err := h.service.Get(ctx, user, m, uuid.UUID(req.PetitionId))
	if err != nil {
		switch status, body := problem(ctx, err); status {
		case http.StatusForbidden:
			return oapi.GetPetition403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(body)}, nil
		case http.StatusNotFound:
			return oapi.GetPetition404JSONResponse{NotFoundJSONResponse: oapi.NotFoundJSONResponse(body)}, nil
		default:
			return nil, err
		}
	}
	return oapi.GetPetition200JSONResponse(petitionToAPI(p)), nil
}

// UpdatePetition replaces a petition.
func (h *Handler) UpdatePetition(ctx context.Context, req oapi.UpdatePetitionRequestObject) (oapi.UpdatePetitionResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	p, err := h.service.Update(ctx, user, m, uuid.UUID(req.PetitionId), petitionInput(req.Body))
	if err != nil {
		switch status, body := problem(ctx, err); status {
		case http.StatusForbidden:
			return oapi.UpdatePetition403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(body)}, nil
		case http.StatusNotFound:
			return oapi.UpdatePetition404JSONResponse{NotFoundJSONResponse: oapi.NotFoundJSONResponse(body)}, nil
		case http.StatusConflict:
			return oapi.UpdatePetition409JSONResponse{ConflictJSONResponse: oapi.ConflictJSONResponse(body)}, nil
		case http.StatusUnprocessableEntity:
			return oapi.UpdatePetition422JSONResponse{ValidationFailedJSONResponse: oapi.ValidationFailedJSONResponse(body)}, nil
		default:
			return nil, err
		}
	}
	return oapi.UpdatePetition200JSONResponse(petitionToAPI(p)), nil
}

// DeletePetition deletes a petition.
func (h *Handler) DeletePetition(ctx context.Context, req oapi.DeletePetitionRequestObject) (oapi.DeletePetitionResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	if err := h.service.Delete(ctx, user, m, uuid.UUID(req.PetitionId)); err != nil {
		switch status, body := problem(ctx, err); status {
		case http.StatusForbidden:
			return oapi.DeletePetition403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(body)}, nil
		case http.StatusNotFound:
			return oapi.DeletePetition404JSONResponse{NotFoundJSONResponse: oapi.NotFoundJSONResponse(body)}, nil
		default:
			return nil, err
		}
	}
	return oapi.DeletePetition204Response{}, nil
}

// OpenPetition opens a petition for signatures.
func (h *Handler) OpenPetition(ctx context.Context, req oapi.OpenPetitionRequestObject) (oapi.OpenPetitionResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	p, err := h.service.OpenPetition(ctx, user, m, uuid.UUID(req.PetitionId))
	if err != nil {
		switch status, body := problem(ctx, err); status {
		case http.StatusForbidden:
			return oapi.OpenPetition403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(body)}, nil
		case http.StatusNotFound:
			return oapi.OpenPetition404JSONResponse{NotFoundJSONResponse: oapi.NotFoundJSONResponse(body)}, nil
		case http.StatusConflict:
			return oapi.OpenPetition409JSONResponse{ConflictJSONResponse: oapi.ConflictJSONResponse(body)}, nil
		default:
			return nil, err
		}
	}
	return oapi.OpenPetition200JSONResponse(petitionToAPI(p)), nil
}

// ClosePetition stops a petition taking signatures.
func (h *Handler) ClosePetition(ctx context.Context, req oapi.ClosePetitionRequestObject) (oapi.ClosePetitionResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	p, err := h.service.ClosePetition(ctx, user, m, uuid.UUID(req.PetitionId))
	if err != nil {
		switch status, body := problem(ctx, err); status {
		case http.StatusForbidden:
			return oapi.ClosePetition403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(body)}, nil
		case http.StatusNotFound:
			return oapi.ClosePetition404JSONResponse{NotFoundJSONResponse: oapi.NotFoundJSONResponse(body)}, nil
		case http.StatusConflict:
			return oapi.ClosePetition409JSONResponse{ConflictJSONResponse: oapi.ConflictJSONResponse(body)}, nil
		default:
			return nil, err
		}
	}
	return oapi.ClosePetition200JSONResponse(petitionToAPI(p)), nil
}

// ---- Signatures ----

// ListPetitionSignatures lists who signed a petition.
func (h *Handler) ListPetitionSignatures(ctx context.Context, req oapi.ListPetitionSignaturesRequestObject) (oapi.ListPetitionSignaturesResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	cursor, limit, ok := pageParams(req.Params.Cursor, req.Params.Limit)
	if !ok {
		return oapi.ListPetitionSignatures400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(badParam(ctx, "limit"))}, nil
	}
	page, next, err := h.service.Signatures(ctx, user, m, uuid.UUID(req.PetitionId), cursor, limit)
	if err != nil {
		switch status, body := problem(ctx, err); status {
		case http.StatusBadRequest:
			return oapi.ListPetitionSignatures400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(body)}, nil
		case http.StatusForbidden:
			return oapi.ListPetitionSignatures403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(body)}, nil
		case http.StatusNotFound:
			return oapi.ListPetitionSignatures404JSONResponse{NotFoundJSONResponse: oapi.NotFoundJSONResponse(body)}, nil
		default:
			return nil, err
		}
	}
	out := oapi.PetitionSignaturePage{Data: make([]oapi.PetitionSignature, len(page))}
	for i, s := range page {
		out.Data[i] = oapi.PetitionSignature{
			Id: openapi_types.UUID(s.ID),
			Person: oapi.PetitionSigner{
				Id: openapi_types.UUID(s.Person.ID), FirstName: s.Person.FirstName, LastName: s.Person.LastName, Deleted: s.Person.Deleted,
			},
			PostalCode: s.PostalCode, Comment: s.Comment, Language: oapi.PetitionSignatureLanguage(s.Language), SignedAt: s.SignedAt.UTC(),
		}
	}
	if next != "" {
		out.Page.NextCursor = &next
	}
	return oapi.ListPetitionSignatures200JSONResponse(out), nil
}

// RemovePetitionSignature takes a signature off a petition.
func (h *Handler) RemovePetitionSignature(ctx context.Context, req oapi.RemovePetitionSignatureRequestObject) (oapi.RemovePetitionSignatureResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	if err := h.service.RemoveSignature(ctx, user, m, uuid.UUID(req.PetitionId), uuid.UUID(req.SignatureId)); err != nil {
		switch status, body := problem(ctx, err); status {
		case http.StatusForbidden:
			return oapi.RemovePetitionSignature403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(body)}, nil
		case http.StatusNotFound:
			return oapi.RemovePetitionSignature404JSONResponse{NotFoundJSONResponse: oapi.NotFoundJSONResponse(body)}, nil
		default:
			return nil, err
		}
	}
	return oapi.RemovePetitionSignature204Response{}, nil
}

// RecordPetitionSheet records that a signature sheet was made.
func (h *Handler) RecordPetitionSheet(ctx context.Context, req oapi.RecordPetitionSheetRequestObject) (oapi.RecordPetitionSheetResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	if err := h.service.RecordSheet(ctx, user, m, uuid.UUID(req.PetitionId)); err != nil {
		switch status, body := problem(ctx, err); status {
		case http.StatusForbidden:
			return oapi.RecordPetitionSheet403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(body)}, nil
		case http.StatusNotFound:
			return oapi.RecordPetitionSheet404JSONResponse{NotFoundJSONResponse: oapi.NotFoundJSONResponse(body)}, nil
		default:
			return nil, err
		}
	}
	return oapi.RecordPetitionSheet204Response{}, nil
}

// ---- Public ----

// GetPublicPetition returns what a petition's page shows.
func (h *Handler) GetPublicPetition(ctx context.Context, req oapi.GetPublicPetitionRequestObject) (oapi.GetPublicPetitionResponseObject, error) {
	p, err := h.service.Public(ctx, req.Params.Key)
	if err != nil {
		if status, body := problem(ctx, err); status == http.StatusNotFound {
			return oapi.GetPublicPetition404JSONResponse{NotFoundJSONResponse: oapi.NotFoundJSONResponse(body)}, nil
		}
		return nil, err
	}
	out := oapi.GetPublicPetition200JSONResponse{
		Key: p.Key, TitleEn: p.TitleEN, TitleFr: p.TitleFR, StatementEn: p.StatementEN, StatementFr: p.StatementFR, AddressedTo: p.AddressedTo,
		Goal: p.Goal, Signatures: p.Signatures, AskPostalCode: p.AskPostalCode, AskComment: p.AskComment,
		Organisation: oapi.SignupOrganisation{Name: p.Organisation.Name, PostalAddress: p.Organisation.PostalAddress, Email: p.Organisation.Email},
	}
	if p.ClosesAt != nil {
		out.ClosesAt = new(p.ClosesAt.UTC())
	}
	return out, nil
}

// SignPetition signs a petition.
func (h *Handler) SignPetition(ctx context.Context, req oapi.SignPetitionRequestObject) (oapi.SignPetitionResponseObject, error) {
	b := req.Body
	if b == nil {
		return oapi.SignPetition400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(badParam(ctx, "body"))}, nil
	}
	err := h.service.Sign(ctx, req.Params.Key, Request{
		FirstName: b.FirstName, LastName: b.LastName, Email: b.Email, Language: string(b.Language),
		PostalCode: deref(b.PostalCode), Comment: deref(b.Comment),
		KeepInformed: b.KeepInformed != nil && *b.KeepInformed, Website: deref(b.Website),
	})
	if err != nil {
		switch status, body := problem(ctx, err); status {
		case http.StatusNotFound:
			return oapi.SignPetition404JSONResponse{NotFoundJSONResponse: oapi.NotFoundJSONResponse(body)}, nil
		case http.StatusUnprocessableEntity:
			return oapi.SignPetition422JSONResponse{ValidationFailedJSONResponse: oapi.ValidationFailedJSONResponse(body)}, nil
		case http.StatusServiceUnavailable:
			return oapi.SignPetition503JSONResponse{ServiceUnavailableJSONResponse: oapi.ServiceUnavailableJSONResponse(body)}, nil
		default:
			return nil, err
		}
	}
	return oapi.SignPetition202Response{}, nil
}

// GetPetitionSignatureConfirmation says what a confirmation link is for,
// changing nothing.
func (h *Handler) GetPetitionSignatureConfirmation(ctx context.Context, req oapi.GetPetitionSignatureConfirmationRequestObject) (oapi.GetPetitionSignatureConfirmationResponseObject, error) {
	c, err := h.service.LookUpConfirmation(ctx, req.Params.Token)
	if err != nil {
		if status, body := problem(ctx, err); status == http.StatusNotFound {
			return oapi.GetPetitionSignatureConfirmation404JSONResponse{NotFoundJSONResponse: oapi.NotFoundJSONResponse(body)}, nil
		}
		return nil, err
	}
	return oapi.GetPetitionSignatureConfirmation200JSONResponse(confirmationToAPI(c)), nil
}

// ConfirmPetitionSignature follows a confirmation link.
func (h *Handler) ConfirmPetitionSignature(ctx context.Context, req oapi.ConfirmPetitionSignatureRequestObject) (oapi.ConfirmPetitionSignatureResponseObject, error) {
	c, err := h.service.Confirm(ctx, req.Params.Token)
	if err != nil {
		if status, body := problem(ctx, err); status == http.StatusNotFound {
			return oapi.ConfirmPetitionSignature404JSONResponse{NotFoundJSONResponse: oapi.NotFoundJSONResponse(body)}, nil
		}
		return nil, err
	}
	return oapi.ConfirmPetitionSignature200JSONResponse(confirmationToAPI(c)), nil
}

// ---- Conversions ----

func petitionInput(b *oapi.PetitionInput) Input {
	if b == nil {
		return Input{Settings: Settings{ShowCount: true}}
	}
	in := Input{
		Text: Text{
			TitleEN: b.TitleEn, TitleFR: b.TitleFr, StatementEN: deref(b.StatementEn), StatementFR: deref(b.StatementFr),
			AddressedTo: deref(b.AddressedTo),
		},
		Settings: Settings{
			Goal: b.Goal, ShowCount: b.ShowCount == nil || *b.ShowCount, AskPostalCode: b.AskPostalCode != nil && *b.AskPostalCode,
			AskComment: b.AskComment != nil && *b.AskComment, ClosesAt: b.ClosesAt,
		},
	}
	if b.TagIds != nil {
		for _, id := range *b.TagIds {
			in.TagIDs = append(in.TagIDs, uuid.UUID(id))
		}
	}
	return in
}

func petitionToAPI(p Petition) oapi.Petition {
	out := oapi.Petition{
		Id: openapi_types.UUID(p.ID), TitleEn: p.TitleEN, TitleFr: p.TitleFR, StatementEn: p.StatementEN, StatementFr: p.StatementFR,
		AddressedTo: p.AddressedTo, Goal: p.Goal, ShowCount: p.ShowCount, AskPostalCode: p.AskPostalCode, AskComment: p.AskComment,
		TagIds: make([]openapi_types.UUID, len(p.TagIDs)), Status: oapi.PetitionStatus(p.Status), Signatures: p.Signatures,
		PublicKey: p.PublicKey, CreatedAt: p.CreatedAt.UTC(), UpdatedAt: p.UpdatedAt.UTC(),
	}
	for i, id := range p.TagIDs {
		out.TagIds[i] = openapi_types.UUID(id)
	}
	if p.ClosesAt != nil {
		out.ClosesAt = new(p.ClosesAt.UTC())
	}
	if p.OpenedAt != nil {
		out.OpenedAt = new(p.OpenedAt.UTC())
	}
	return out
}

func confirmationToAPI(c Confirmation) oapi.PetitionSignatureConfirmation {
	return oapi.PetitionSignatureConfirmation{
		OrganisationName: c.OrganisationName, Title: c.Title, Language: oapi.PetitionSignatureConfirmationLanguage(c.Language),
		Confirmed: c.Confirmed, AlreadySigned: c.AlreadySigned,
	}
}

// ListPersonPetitionSignatures lists the signatures linked to a person, for
// their access report (decision 0068).
func (h *Handler) ListPersonPetitionSignatures(ctx context.Context, req oapi.ListPersonPetitionSignaturesRequestObject) (oapi.ListPersonPetitionSignaturesResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	cursor, limit, ok := pageParams(req.Params.Cursor, req.Params.Limit)
	if !ok {
		return oapi.ListPersonPetitionSignatures400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(badParam(ctx, "limit"))}, nil
	}
	page, next, err := h.service.SignaturesOf(ctx, user, m, uuid.UUID(req.PersonId), cursor, limit)
	if err != nil {
		switch status, body := problem(ctx, err); status {
		case http.StatusBadRequest:
			return oapi.ListPersonPetitionSignatures400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(body)}, nil
		case http.StatusForbidden:
			return oapi.ListPersonPetitionSignatures403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(body)}, nil
		default:
			return nil, err
		}
	}
	out := oapi.PersonPetitionSignaturePage{Data: make([]oapi.PersonPetitionSignature, len(page))}
	for i, s := range page {
		out.Data[i] = oapi.PersonPetitionSignature{
			Id: openapi_types.UUID(s.ID),
			Petition: oapi.SignedPetition{
				Id: openapi_types.UUID(s.PetitionID), TitleEn: s.TitleEN, TitleFr: s.TitleFR, Deleted: s.PetitionDeleted,
			},
			Status: oapi.PersonPetitionSignatureStatus(s.Status), Language: oapi.PersonPetitionSignatureLanguage(s.Language),
			PostalCode: s.PostalCode, Comment: s.Comment, KeepInformed: s.KeepInformed, SignedAt: s.SignedAt.UTC(), RemovedAt: utcPtr(s.RemovedAt),
		}
	}
	if next != "" {
		out.Page.NextCursor = &next
	}
	return oapi.ListPersonPetitionSignatures200JSONResponse(out), nil
}

func utcPtr(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	u := t.UTC()
	return &u
}
