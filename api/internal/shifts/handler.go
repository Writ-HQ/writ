package shifts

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

// Handler implements the shift operations of oapi.StrictServerInterface.
type Handler struct {
	service *Service
}

// NewHandler returns a Handler.
func NewHandler(s *Service) *Handler {
	return &Handler{service: s}
}

var (
	errNoUser       = errors.New("shifts: handler reached without an authenticated user")
	errNoMembership = errors.New("shifts: handler reached without a resolved tenant")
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
	case errors.Is(err, ErrFull):
		return http.StatusConflict, apierror.New(ctx, apierror.ShiftFull, "No place is left on the shift.")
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

// ---- Skills ----

// ListVolunteerSkills lists the workspace's skills.
func (h *Handler) ListVolunteerSkills(ctx context.Context, _ oapi.ListVolunteerSkillsRequestObject) (oapi.ListVolunteerSkillsResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	skills, err := h.service.ListSkills(ctx, user, m)
	if err != nil {
		switch status, body := problem(ctx, err); status {
		case http.StatusForbidden:
			return oapi.ListVolunteerSkills403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(body)}, nil
		default:
			return nil, err
		}
	}
	out := oapi.VolunteerSkillList{Data: make([]oapi.VolunteerSkill, len(skills))}
	for i, s := range skills {
		out.Data[i] = skillToAPI(s)
	}
	return oapi.ListVolunteerSkills200JSONResponse(out), nil
}

// CreateVolunteerSkill adds a skill.
func (h *Handler) CreateVolunteerSkill(ctx context.Context, req oapi.CreateVolunteerSkillRequestObject) (oapi.CreateVolunteerSkillResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	var in SkillInput
	if b := req.Body; b != nil {
		in = SkillInput{NameEN: b.NameEn, NameFR: b.NameFr}
	}
	s, err := h.service.CreateSkill(ctx, user, m, in)
	if err != nil {
		switch status, body := problem(ctx, err); status {
		case http.StatusForbidden:
			return oapi.CreateVolunteerSkill403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(body)}, nil
		case http.StatusConflict:
			return oapi.CreateVolunteerSkill409JSONResponse{ConflictJSONResponse: oapi.ConflictJSONResponse(body)}, nil
		case http.StatusUnprocessableEntity:
			return oapi.CreateVolunteerSkill422JSONResponse{ValidationFailedJSONResponse: oapi.ValidationFailedJSONResponse(body)}, nil
		default:
			return nil, err
		}
	}
	return oapi.CreateVolunteerSkill201JSONResponse(skillToAPI(s)), nil
}

// UpdateVolunteerSkill replaces a skill.
func (h *Handler) UpdateVolunteerSkill(ctx context.Context, req oapi.UpdateVolunteerSkillRequestObject) (oapi.UpdateVolunteerSkillResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	var in SkillInput
	if b := req.Body; b != nil {
		in = SkillInput{NameEN: b.NameEn, NameFR: b.NameFr, Archived: b.Archived}
	}
	s, err := h.service.UpdateSkill(ctx, user, m, uuid.UUID(req.SkillId), in)
	if err != nil {
		switch status, body := problem(ctx, err); status {
		case http.StatusForbidden:
			return oapi.UpdateVolunteerSkill403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(body)}, nil
		case http.StatusNotFound:
			return oapi.UpdateVolunteerSkill404JSONResponse{NotFoundJSONResponse: oapi.NotFoundJSONResponse(body)}, nil
		case http.StatusConflict:
			return oapi.UpdateVolunteerSkill409JSONResponse{ConflictJSONResponse: oapi.ConflictJSONResponse(body)}, nil
		case http.StatusUnprocessableEntity:
			return oapi.UpdateVolunteerSkill422JSONResponse{ValidationFailedJSONResponse: oapi.ValidationFailedJSONResponse(body)}, nil
		default:
			return nil, err
		}
	}
	return oapi.UpdateVolunteerSkill200JSONResponse(skillToAPI(s)), nil
}

// ---- Shifts ----

// ListShifts lists shifts.
func (h *Handler) ListShifts(ctx context.Context, req oapi.ListShiftsRequestObject) (oapi.ListShiftsResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	p := req.Params
	cursor, limit, ok := pageParams(p.Cursor, p.Limit)
	if !ok {
		return oapi.ListShifts400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(badParam(ctx, "limit"))}, nil
	}
	when := Upcoming
	if p.When != nil {
		if !p.When.Valid() {
			return oapi.ListShifts400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(badParam(ctx, "when"))}, nil
		}
		when = When(*p.When)
	}
	page, next, err := h.service.ListShifts(ctx, user, m, when, cursor, limit)
	if err != nil {
		switch status, body := problem(ctx, err); status {
		case http.StatusBadRequest:
			return oapi.ListShifts400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(body)}, nil
		case http.StatusForbidden:
			return oapi.ListShifts403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(body)}, nil
		default:
			return nil, err
		}
	}
	out := oapi.ShiftPage{Data: make([]oapi.Shift, len(page))}
	for i, s := range page {
		out.Data[i] = shiftToAPI(s)
	}
	if next != "" {
		out.Page.NextCursor = &next
	}
	return oapi.ListShifts200JSONResponse(out), nil
}

// CreateShift adds a shift.
func (h *Handler) CreateShift(ctx context.Context, req oapi.CreateShiftRequestObject) (oapi.CreateShiftResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	s, err := h.service.CreateShift(ctx, user, m, shiftInput(req.Body))
	if err != nil {
		switch status, body := problem(ctx, err); status {
		case http.StatusForbidden:
			return oapi.CreateShift403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(body)}, nil
		case http.StatusUnprocessableEntity:
			return oapi.CreateShift422JSONResponse{ValidationFailedJSONResponse: oapi.ValidationFailedJSONResponse(body)}, nil
		default:
			return nil, err
		}
	}
	return oapi.CreateShift201JSONResponse(shiftToAPI(s)), nil
}

// GetShift returns a shift.
func (h *Handler) GetShift(ctx context.Context, req oapi.GetShiftRequestObject) (oapi.GetShiftResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	s, err := h.service.GetShift(ctx, user, m, uuid.UUID(req.ShiftId))
	if err != nil {
		switch status, body := problem(ctx, err); status {
		case http.StatusForbidden:
			return oapi.GetShift403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(body)}, nil
		case http.StatusNotFound:
			return oapi.GetShift404JSONResponse{NotFoundJSONResponse: oapi.NotFoundJSONResponse(body)}, nil
		default:
			return nil, err
		}
	}
	return oapi.GetShift200JSONResponse(shiftToAPI(s)), nil
}

// UpdateShift replaces a shift.
func (h *Handler) UpdateShift(ctx context.Context, req oapi.UpdateShiftRequestObject) (oapi.UpdateShiftResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	s, err := h.service.UpdateShift(ctx, user, m, uuid.UUID(req.ShiftId), shiftInput(req.Body))
	if err != nil {
		switch status, body := problem(ctx, err); status {
		case http.StatusForbidden:
			return oapi.UpdateShift403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(body)}, nil
		case http.StatusNotFound:
			return oapi.UpdateShift404JSONResponse{NotFoundJSONResponse: oapi.NotFoundJSONResponse(body)}, nil
		case http.StatusConflict:
			return oapi.UpdateShift409JSONResponse{ConflictJSONResponse: oapi.ConflictJSONResponse(body)}, nil
		case http.StatusUnprocessableEntity:
			return oapi.UpdateShift422JSONResponse{ValidationFailedJSONResponse: oapi.ValidationFailedJSONResponse(body)}, nil
		default:
			return nil, err
		}
	}
	return oapi.UpdateShift200JSONResponse(shiftToAPI(s)), nil
}

// DeleteShift deletes a shift.
func (h *Handler) DeleteShift(ctx context.Context, req oapi.DeleteShiftRequestObject) (oapi.DeleteShiftResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	if err := h.service.DeleteShift(ctx, user, m, uuid.UUID(req.ShiftId)); err != nil {
		switch status, body := problem(ctx, err); status {
		case http.StatusForbidden:
			return oapi.DeleteShift403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(body)}, nil
		case http.StatusNotFound:
			return oapi.DeleteShift404JSONResponse{NotFoundJSONResponse: oapi.NotFoundJSONResponse(body)}, nil
		default:
			return nil, err
		}
	}
	return oapi.DeleteShift204Response{}, nil
}

// ---- Sign-ups ----

// ListShiftSignups lists who is on a shift.
func (h *Handler) ListShiftSignups(ctx context.Context, req oapi.ListShiftSignupsRequestObject) (oapi.ListShiftSignupsResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	signups, err := h.service.ListSignups(ctx, user, m, uuid.UUID(req.ShiftId))
	if err != nil {
		switch status, body := problem(ctx, err); status {
		case http.StatusForbidden:
			return oapi.ListShiftSignups403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(body)}, nil
		case http.StatusNotFound:
			return oapi.ListShiftSignups404JSONResponse{NotFoundJSONResponse: oapi.NotFoundJSONResponse(body)}, nil
		default:
			return nil, err
		}
	}
	out := oapi.ShiftSignupList{Data: make([]oapi.ShiftSignup, len(signups))}
	for i, g := range signups {
		out.Data[i] = signupToAPI(g)
	}
	return oapi.ListShiftSignups200JSONResponse(out), nil
}

// CreateShiftSignup signs someone up.
func (h *Handler) CreateShiftSignup(ctx context.Context, req oapi.CreateShiftSignupRequestObject) (oapi.CreateShiftSignupResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	var person uuid.UUID
	if req.Body != nil {
		person = uuid.UUID(req.Body.PersonId)
	}
	g, err := h.service.CreateSignup(ctx, user, m, uuid.UUID(req.ShiftId), person)
	if err != nil {
		switch status, body := problem(ctx, err); status {
		case http.StatusForbidden:
			return oapi.CreateShiftSignup403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(body)}, nil
		case http.StatusNotFound:
			return oapi.CreateShiftSignup404JSONResponse{NotFoundJSONResponse: oapi.NotFoundJSONResponse(body)}, nil
		case http.StatusConflict:
			return oapi.CreateShiftSignup409JSONResponse{ConflictJSONResponse: oapi.ConflictJSONResponse(body)}, nil
		case http.StatusUnprocessableEntity:
			return oapi.CreateShiftSignup422JSONResponse{ValidationFailedJSONResponse: oapi.ValidationFailedJSONResponse(body)}, nil
		default:
			return nil, err
		}
	}
	return oapi.CreateShiftSignup201JSONResponse(signupToAPI(g)), nil
}

// UpdateShiftSignup cancels a place, or marks it.
func (h *Handler) UpdateShiftSignup(ctx context.Context, req oapi.UpdateShiftSignupRequestObject) (oapi.UpdateShiftSignupResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	var to SignupStatus
	if req.Body != nil {
		to = SignupStatus(req.Body.Status)
	}
	g, err := h.service.UpdateSignup(ctx, user, m, uuid.UUID(req.ShiftId), uuid.UUID(req.SignupId), to)
	if err != nil {
		switch status, body := problem(ctx, err); status {
		case http.StatusForbidden:
			return oapi.UpdateShiftSignup403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(body)}, nil
		case http.StatusNotFound:
			return oapi.UpdateShiftSignup404JSONResponse{NotFoundJSONResponse: oapi.NotFoundJSONResponse(body)}, nil
		case http.StatusConflict:
			return oapi.UpdateShiftSignup409JSONResponse{ConflictJSONResponse: oapi.ConflictJSONResponse(body)}, nil
		case http.StatusUnprocessableEntity:
			return oapi.UpdateShiftSignup422JSONResponse{ValidationFailedJSONResponse: oapi.ValidationFailedJSONResponse(body)}, nil
		default:
			return nil, err
		}
	}
	return oapi.UpdateShiftSignup200JSONResponse(signupToAPI(g)), nil
}

// ---- Volunteers ----

// GetVolunteering returns a person as a volunteer.
func (h *Handler) GetVolunteering(ctx context.Context, req oapi.GetVolunteeringRequestObject) (oapi.GetVolunteeringResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	v, err := h.service.GetVolunteering(ctx, user, m, uuid.UUID(req.PersonId))
	if err != nil {
		switch status, body := problem(ctx, err); status {
		case http.StatusForbidden:
			return oapi.GetVolunteering403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(body)}, nil
		case http.StatusNotFound:
			return oapi.GetVolunteering404JSONResponse{NotFoundJSONResponse: oapi.NotFoundJSONResponse(body)}, nil
		default:
			return nil, err
		}
	}
	return oapi.GetVolunteering200JSONResponse(volunteeringToAPI(v)), nil
}

// SetVolunteering replaces a person's skills and availability.
func (h *Handler) SetVolunteering(ctx context.Context, req oapi.SetVolunteeringRequestObject) (oapi.SetVolunteeringResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	var skills []uuid.UUID
	var slots []Slot
	if b := req.Body; b != nil {
		for _, id := range b.SkillIds {
			skills = append(skills, uuid.UUID(id))
		}
		for _, s := range b.Availability {
			slots = append(slots, Slot(s))
		}
	}
	v, err := h.service.SetVolunteering(ctx, user, m, uuid.UUID(req.PersonId), skills, slots)
	if err != nil {
		switch status, body := problem(ctx, err); status {
		case http.StatusForbidden:
			return oapi.SetVolunteering403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(body)}, nil
		case http.StatusNotFound:
			return oapi.SetVolunteering404JSONResponse{NotFoundJSONResponse: oapi.NotFoundJSONResponse(body)}, nil
		case http.StatusUnprocessableEntity:
			return oapi.SetVolunteering422JSONResponse{ValidationFailedJSONResponse: oapi.ValidationFailedJSONResponse(body)}, nil
		default:
			return nil, err
		}
	}
	return oapi.SetVolunteering200JSONResponse(volunteeringToAPI(v)), nil
}

// ListVolunteerHours lists a person's hours.
func (h *Handler) ListVolunteerHours(ctx context.Context, req oapi.ListVolunteerHoursRequestObject) (oapi.ListVolunteerHoursResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	cursor, limit, ok := pageParams(req.Params.Cursor, req.Params.Limit)
	if !ok {
		return oapi.ListVolunteerHours400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(badParam(ctx, "limit"))}, nil
	}
	page, next, err := h.service.ListHours(ctx, user, m, uuid.UUID(req.PersonId), cursor, limit)
	if err != nil {
		switch status, body := problem(ctx, err); status {
		case http.StatusBadRequest:
			return oapi.ListVolunteerHours400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(body)}, nil
		case http.StatusForbidden:
			return oapi.ListVolunteerHours403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(body)}, nil
		case http.StatusNotFound:
			return oapi.ListVolunteerHours404JSONResponse{NotFoundJSONResponse: oapi.NotFoundJSONResponse(body)}, nil
		default:
			return nil, err
		}
	}
	out := oapi.VolunteerHoursPage{Data: make([]oapi.VolunteerHours, len(page))}
	for i, hrs := range page {
		out.Data[i] = hoursToAPI(hrs)
	}
	if next != "" {
		out.Page.NextCursor = &next
	}
	return oapi.ListVolunteerHours200JSONResponse(out), nil
}

// CreateVolunteerHours logs hours by hand.
func (h *Handler) CreateVolunteerHours(ctx context.Context, req oapi.CreateVolunteerHoursRequestObject) (oapi.CreateVolunteerHoursResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	var person uuid.UUID
	var in HoursInput
	if b := req.Body; b != nil {
		person = uuid.UUID(b.PersonId)
		in = HoursInput{WorkedOn: day(b.WorkedOn), Minutes: b.Minutes, Note: deref(b.Note)}
	}
	hrs, err := h.service.CreateHours(ctx, user, m, person, in)
	if err != nil {
		switch status, body := problem(ctx, err); status {
		case http.StatusForbidden:
			return oapi.CreateVolunteerHours403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(body)}, nil
		case http.StatusUnprocessableEntity:
			return oapi.CreateVolunteerHours422JSONResponse{ValidationFailedJSONResponse: oapi.ValidationFailedJSONResponse(body)}, nil
		default:
			return nil, err
		}
	}
	return oapi.CreateVolunteerHours201JSONResponse(hoursToAPI(hrs)), nil
}

// UpdateVolunteerHours changes hours.
func (h *Handler) UpdateVolunteerHours(ctx context.Context, req oapi.UpdateVolunteerHoursRequestObject) (oapi.UpdateVolunteerHoursResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	var in HoursInput
	if b := req.Body; b != nil {
		in = HoursInput{WorkedOn: day(b.WorkedOn), Minutes: b.Minutes, Note: deref(b.Note)}
	}
	hrs, err := h.service.UpdateHours(ctx, user, m, uuid.UUID(req.HoursId), in)
	if err != nil {
		switch status, body := problem(ctx, err); status {
		case http.StatusForbidden:
			return oapi.UpdateVolunteerHours403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(body)}, nil
		case http.StatusNotFound:
			return oapi.UpdateVolunteerHours404JSONResponse{NotFoundJSONResponse: oapi.NotFoundJSONResponse(body)}, nil
		case http.StatusUnprocessableEntity:
			return oapi.UpdateVolunteerHours422JSONResponse{ValidationFailedJSONResponse: oapi.ValidationFailedJSONResponse(body)}, nil
		default:
			return nil, err
		}
	}
	return oapi.UpdateVolunteerHours200JSONResponse(hoursToAPI(hrs)), nil
}

// DeleteVolunteerHours deletes hours.
func (h *Handler) DeleteVolunteerHours(ctx context.Context, req oapi.DeleteVolunteerHoursRequestObject) (oapi.DeleteVolunteerHoursResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	if err := h.service.DeleteHours(ctx, user, m, uuid.UUID(req.HoursId)); err != nil {
		switch status, body := problem(ctx, err); status {
		case http.StatusForbidden:
			return oapi.DeleteVolunteerHours403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(body)}, nil
		case http.StatusNotFound:
			return oapi.DeleteVolunteerHours404JSONResponse{NotFoundJSONResponse: oapi.NotFoundJSONResponse(body)}, nil
		default:
			return nil, err
		}
	}
	return oapi.DeleteVolunteerHours204Response{}, nil
}

// ---- Public ----

// GetPublicShift returns a shift's page.
func (h *Handler) GetPublicShift(ctx context.Context, req oapi.GetPublicShiftRequestObject) (oapi.GetPublicShiftResponseObject, error) {
	s, err := h.service.PublicShift(ctx, req.Params.Key)
	if err != nil {
		if status, body := problem(ctx, err); status == http.StatusNotFound {
			return oapi.GetPublicShift404JSONResponse{NotFoundJSONResponse: oapi.NotFoundJSONResponse(body)}, nil
		}
		return nil, err
	}
	return oapi.GetPublicShift200JSONResponse{
		Key: s.Key, TitleEn: s.TitleEN, TitleFr: s.TitleFR, DescriptionEn: s.DescriptionEN, DescriptionFr: s.DescriptionFR, Place: s.Place,
		StartsAt: s.StartsAt.UTC(), EndsAt: s.EndsAt.UTC(), TimeZone: s.TimeZone, PlacesLeft: s.PlacesLeft,
		Organisation: oapi.SignupOrganisation{Name: s.Organisation.Name, PostalAddress: s.Organisation.PostalAddress, Email: s.Organisation.Email},
	}, nil
}

// SignUpForShift asks for a place on a shift.
func (h *Handler) SignUpForShift(ctx context.Context, req oapi.SignUpForShiftRequestObject) (oapi.SignUpForShiftResponseObject, error) {
	b := req.Body
	if b == nil {
		return oapi.SignUpForShift400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(badParam(ctx, "body"))}, nil
	}
	err := h.service.SignUp(ctx, req.Params.Key, Request{
		FirstName: b.FirstName, LastName: deref(b.LastName), Email: b.Email, Language: string(b.Language),
		KeepInformed: b.KeepInformed != nil && *b.KeepInformed, Website: deref(b.Website),
	})
	if err != nil {
		switch status, body := problem(ctx, err); status {
		case http.StatusNotFound:
			return oapi.SignUpForShift404JSONResponse{NotFoundJSONResponse: oapi.NotFoundJSONResponse(body)}, nil
		case http.StatusConflict:
			return oapi.SignUpForShift409JSONResponse{ConflictJSONResponse: oapi.ConflictJSONResponse(body)}, nil
		case http.StatusUnprocessableEntity:
			return oapi.SignUpForShift422JSONResponse{ValidationFailedJSONResponse: oapi.ValidationFailedJSONResponse(body)}, nil
		case http.StatusServiceUnavailable:
			return oapi.SignUpForShift503JSONResponse{ServiceUnavailableJSONResponse: oapi.ServiceUnavailableJSONResponse(body)}, nil
		default:
			return nil, err
		}
	}
	return oapi.SignUpForShift202Response{}, nil
}

// GetShiftSignupConfirmation says what a confirmation link is for,
// changing nothing.
func (h *Handler) GetShiftSignupConfirmation(ctx context.Context, req oapi.GetShiftSignupConfirmationRequestObject) (oapi.GetShiftSignupConfirmationResponseObject, error) {
	c, err := h.service.LookUpConfirmation(ctx, req.Params.Token)
	if err != nil {
		if status, body := problem(ctx, err); status == http.StatusNotFound {
			return oapi.GetShiftSignupConfirmation404JSONResponse{NotFoundJSONResponse: oapi.NotFoundJSONResponse(body)}, nil
		}
		return nil, err
	}
	return oapi.GetShiftSignupConfirmation200JSONResponse(confirmationToAPI(c)), nil
}

// ConfirmShiftSignup follows a confirmation link.
func (h *Handler) ConfirmShiftSignup(ctx context.Context, req oapi.ConfirmShiftSignupRequestObject) (oapi.ConfirmShiftSignupResponseObject, error) {
	c, err := h.service.Confirm(ctx, req.Params.Token)
	if err != nil {
		if status, body := problem(ctx, err); status == http.StatusNotFound {
			return oapi.ConfirmShiftSignup404JSONResponse{NotFoundJSONResponse: oapi.NotFoundJSONResponse(body)}, nil
		}
		return nil, err
	}
	return oapi.ConfirmShiftSignup200JSONResponse(confirmationToAPI(c)), nil
}

// ---- Conversions ----

func shiftInput(b *oapi.ShiftInput) ShiftInput {
	if b == nil {
		return ShiftInput{}
	}
	in := ShiftInput{
		ShiftDetails: ShiftDetails{
			TitleEN: b.TitleEn, TitleFR: b.TitleFr, DescriptionEN: deref(b.DescriptionEn), DescriptionFR: deref(b.DescriptionFr),
			Place: deref(b.Place), StartsAt: b.StartsAt, EndsAt: b.EndsAt,
		},
		Spots: b.Spots, Public: b.Public != nil && *b.Public,
	}
	if b.SkillIds != nil {
		for _, id := range *b.SkillIds {
			in.SkillIDs = append(in.SkillIDs, uuid.UUID(id))
		}
	}
	return in
}

func skillToAPI(s Skill) oapi.VolunteerSkill {
	return oapi.VolunteerSkill{
		Id: openapi_types.UUID(s.ID), NameEn: s.NameEN, NameFr: s.NameFR, Archived: s.Archived,
		CreatedAt: s.CreatedAt.UTC(), UpdatedAt: s.UpdatedAt.UTC(),
	}
}

func shiftToAPI(s Shift) oapi.Shift {
	return oapi.Shift{
		Id: openapi_types.UUID(s.ID), TitleEn: s.TitleEN, TitleFr: s.TitleFR, DescriptionEn: s.DescriptionEN, DescriptionFr: s.DescriptionFR,
		Place: s.Place, StartsAt: s.StartsAt.UTC(), EndsAt: s.EndsAt.UTC(), Spots: s.Spots, Taken: s.Taken, SkillIds: ids(s.SkillIDs),
		Public: s.Public, PublicKey: s.PublicKey, CreatedAt: s.CreatedAt.UTC(), UpdatedAt: s.UpdatedAt.UTC(),
	}
}

func signupToAPI(g Signup) oapi.ShiftSignup {
	out := oapi.ShiftSignup{
		Id: openapi_types.UUID(g.ID), ShiftId: openapi_types.UUID(g.ShiftID),
		Person: oapi.VolunteerPerson{Id: openapi_types.UUID(g.Person.ID), FirstName: g.Person.FirstName, LastName: g.Person.LastName, Deleted: g.Person.Deleted},
		Status: oapi.ShiftSignupStatus(g.Status), Source: oapi.ShiftSignupSource(g.Source),
		SignedUpBy: teammate(g.SignedUpBy), StatusChangedBy: teammate(g.StatusChangedBy), Minutes: g.Minutes, CreatedAt: g.CreatedAt.UTC(),
	}
	if g.StatusChangedAt != nil {
		at := g.StatusChangedAt.UTC()
		out.StatusChangedAt = &at
	}
	if g.HoursID != nil {
		id := openapi_types.UUID(*g.HoursID)
		out.HoursId = &id
	}
	return out
}

func volunteeringToAPI(v Volunteering) oapi.Volunteering {
	out := oapi.Volunteering{
		PersonId: openapi_types.UUID(v.PersonID), SkillIds: ids(v.SkillIDs), Availability: make([]oapi.AvailabilitySlot, len(v.Availability)),
		Minutes: v.Minutes, Upcoming: make([]oapi.UpcomingShift, len(v.Upcoming)),
	}
	for i, s := range v.Availability {
		out.Availability[i] = oapi.AvailabilitySlot(s)
	}
	for i, u := range v.Upcoming {
		out.Upcoming[i] = oapi.UpcomingShift{
			SignupId: openapi_types.UUID(u.SignupID), ShiftId: openapi_types.UUID(u.ShiftID), TitleEn: u.TitleEN, TitleFr: u.TitleFR,
			StartsAt: u.StartsAt.UTC(), EndsAt: u.EndsAt.UTC(),
		}
	}
	return out
}

func hoursToAPI(h Hours) oapi.VolunteerHours {
	out := oapi.VolunteerHours{
		Id: openapi_types.UUID(h.ID), PersonId: openapi_types.UUID(h.PersonID), ShiftTitleEn: h.ShiftTitleEN, ShiftTitleFr: h.ShiftTitleFR,
		WorkedOn: openapi_types.Date{Time: h.WorkedOn}, Minutes: h.Minutes, Note: h.Note, RecordedBy: teammate(h.RecordedBy),
		CreatedAt: h.CreatedAt.UTC(), UpdatedAt: h.UpdatedAt.UTC(),
	}
	if h.ShiftID != nil {
		id := openapi_types.UUID(*h.ShiftID)
		out.ShiftId = &id
	}
	if h.SignupID != nil {
		id := openapi_types.UUID(*h.SignupID)
		out.SignupId = &id
	}
	return out
}

func confirmationToAPI(c Confirmation) oapi.ShiftSignupConfirmation {
	return oapi.ShiftSignupConfirmation{
		OrganisationName: c.OrganisationName, Title: c.Title, Place: c.Place, StartsAt: c.StartsAt.UTC(), EndsAt: c.EndsAt.UTC(),
		TimeZone: c.TimeZone, Language: oapi.ShiftSignupConfirmationLanguage(c.Language), Confirmed: c.Confirmed,
	}
}

func teammate(t *Teammate) *oapi.Teammate {
	if t == nil {
		return nil
	}
	return &oapi.Teammate{Id: openapi_types.UUID(t.ID), DisplayName: t.DisplayName}
}

func ids(in []uuid.UUID) []openapi_types.UUID {
	out := make([]openapi_types.UUID, len(in))
	for i, id := range in {
		out[i] = openapi_types.UUID(id)
	}
	return out
}

func day(d openapi_types.Date) time.Time {
	return time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, time.UTC)
}
