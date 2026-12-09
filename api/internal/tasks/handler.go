package tasks

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/Writ-HQ/writ/api/internal/apierror"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/oapi"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

// Handler implements the task operations of oapi.StrictServerInterface.
type Handler struct {
	service *Service
}

// NewHandler returns a Handler.
func NewHandler(s *Service) *Handler {
	return &Handler{service: s}
}

var (
	errNoUser       = errors.New("tasks: handler reached without an authenticated user")
	errNoMembership = errors.New("tasks: handler reached without a resolved tenant")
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

// ListTasks lists the tenant's tasks.
func (h *Handler) ListTasks(ctx context.Context, req oapi.ListTasksRequestObject) (oapi.ListTasksResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	p := req.Params
	cursor, limit, ok := pageParams(p.Cursor, p.Limit)
	if !ok {
		return oapi.ListTasks400JSONResponse{BadRequestJSONResponse: invalidParam(ctx, "limit")}, nil
	}
	f := Filter{Unassigned: p.Unassigned != nil && *p.Unassigned, PersonID: idOf(p.PersonId), AssigneeID: idOf(p.AssigneeId)}
	if p.Status != nil {
		switch *p.Status {
		case oapi.TaskStatus("open"):
		case oapi.TaskStatus("done"):
			f.Done = true
		default:
			return oapi.ListTasks400JSONResponse{BadRequestJSONResponse: invalidParam(ctx, "status")}, nil
		}
	}
	if p.Mine != nil && *p.Mine {
		if f.AssigneeID != nil {
			return oapi.ListTasks400JSONResponse{BadRequestJSONResponse: invalidParam(ctx, "mine")}, nil
		}
		id := user.ID
		f.AssigneeID = &id
	}
	if f.Unassigned && f.AssigneeID != nil {
		return oapi.ListTasks400JSONResponse{BadRequestJSONResponse: invalidParam(ctx, "unassigned")}, nil
	}
	if p.Due != nil {
		switch {
		case f.Done:
			return oapi.ListTasks400JSONResponse{BadRequestJSONResponse: invalidParam(ctx, "due")}, nil
		case *p.Due == oapi.ListTasksParamsDueOverdue:
			f.Overdue = true
		case *p.Due == oapi.ListTasksParamsDueToday:
			f.DueToday = true
		default:
			return oapi.ListTasks400JSONResponse{BadRequestJSONResponse: invalidParam(ctx, "due")}, nil
		}
	}

	page, next, err := h.service.List(ctx, user, m, f, cursor, limit)
	switch {
	case errors.Is(err, ErrInvalidCursor):
		return oapi.ListTasks400JSONResponse{BadRequestJSONResponse: invalidCursor(ctx)}, nil
	case errors.Is(err, ErrForbidden):
		return oapi.ListTasks403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	case err != nil:
		return nil, err
	}
	out := oapi.TaskPage{Data: make([]oapi.Task, len(page))}
	for i, t := range page {
		out.Data[i] = ToAPI(t)
	}
	if next != "" {
		out.Page.NextCursor = &next
	}
	return oapi.ListTasks200JSONResponse(out), nil
}

// CreateTask adds a task.
func (h *Handler) CreateTask(ctx context.Context, req oapi.CreateTaskRequestObject) (oapi.CreateTaskResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	var in New
	if b := req.Body; b != nil {
		in = New{Title: b.Title, PersonID: idOf(b.PersonId), AssigneeID: idOf(b.AssigneeId), DueOn: dayOf(b.DueOn)}
		if b.Notes != nil {
			in.Notes = *b.Notes
		}
	}
	t, err := h.service.Create(ctx, user, m, in)
	var inv *InvalidError
	switch {
	case errors.As(err, &inv):
		return oapi.CreateTask422JSONResponse{ValidationFailedJSONResponse: validationFailed(ctx, inv)}, nil
	case errors.Is(err, ErrForbidden):
		return oapi.CreateTask403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	case err != nil:
		return nil, err
	}
	return oapi.CreateTask201JSONResponse(ToAPI(t)), nil
}

// GetTask returns a task.
func (h *Handler) GetTask(ctx context.Context, req oapi.GetTaskRequestObject) (oapi.GetTaskResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	t, err := h.service.Get(ctx, user, m, uuid.UUID(req.TaskId))
	switch {
	case errors.Is(err, ErrForbidden):
		return oapi.GetTask403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	case errors.Is(err, ErrNotFound):
		return oapi.GetTask404JSONResponse{NotFoundJSONResponse: notFound(ctx)}, nil
	case err != nil:
		return nil, err
	}
	return oapi.GetTask200JSONResponse(ToAPI(t)), nil
}

// UpdateTask changes a task, marks it done or opens it again.
func (h *Handler) UpdateTask(ctx context.Context, req oapi.UpdateTaskRequestObject) (oapi.UpdateTaskResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	var p Patch
	if b := req.Body; b != nil {
		p = Patch{
			Title: b.Title, Notes: b.Notes, PersonID: idOf(b.PersonId), AssigneeID: idOf(b.AssigneeId),
			DueOn: dayOf(b.DueOn), Done: b.Done,
		}
		if b.Clear != nil {
			for _, c := range *b.Clear {
				switch c {
				case oapi.UpdateTaskRequestClearPersonId:
					p.ClearPerson = true
				case oapi.UpdateTaskRequestClearAssigneeId:
					p.ClearAssignee = true
				case oapi.UpdateTaskRequestClearDueOn:
					p.ClearDueOn = true
				default:
					return oapi.UpdateTask422JSONResponse{ValidationFailedJSONResponse: validationFailed(ctx,
						&InvalidError{Field: "clear", Message: "clear names a field that cannot be cleared."})}, nil
				}
			}
		}
	}
	t, err := h.service.Update(ctx, user, m, uuid.UUID(req.TaskId), p)
	var inv *InvalidError
	switch {
	case errors.As(err, &inv):
		return oapi.UpdateTask422JSONResponse{ValidationFailedJSONResponse: validationFailed(ctx, inv)}, nil
	case errors.Is(err, ErrForbidden):
		return oapi.UpdateTask403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	case errors.Is(err, ErrNotFound):
		return oapi.UpdateTask404JSONResponse{NotFoundJSONResponse: notFound(ctx)}, nil
	case err != nil:
		return nil, err
	}
	return oapi.UpdateTask200JSONResponse(ToAPI(t)), nil
}

// DeleteTask deletes a task.
func (h *Handler) DeleteTask(ctx context.Context, req oapi.DeleteTaskRequestObject) (oapi.DeleteTaskResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	err = h.service.Delete(ctx, user, m, uuid.UUID(req.TaskId))
	switch {
	case errors.Is(err, ErrForbidden):
		return oapi.DeleteTask403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	case errors.Is(err, ErrNotFound):
		return oapi.DeleteTask404JSONResponse{NotFoundJSONResponse: notFound(ctx)}, nil
	case err != nil:
		return nil, err
	}
	return oapi.DeleteTask204Response{}, nil
}

// ToAPI is a task as the API returns it.
func ToAPI(t Task) oapi.Task {
	out := oapi.Task{
		Id: openapi_types.UUID(t.ID), Title: t.Title, Notes: t.Notes, Overdue: t.Overdue,
		Done: t.DoneAt != nil, Assignee: teammate(t.Assignee), DoneBy: teammate(t.DoneBy), CreatedBy: teammate(t.CreatedBy),
		CreatedAt: t.CreatedAt.UTC(), UpdatedAt: t.UpdatedAt.UTC(),
	}
	if t.DoneAt != nil {
		at := t.DoneAt.UTC()
		out.DoneAt = &at
	}
	if t.DueOn != nil {
		out.DueOn = &openapi_types.Date{Time: *t.DueOn}
	}
	if t.Person != nil {
		out.Person = &oapi.TaskPerson{
			Id: openapi_types.UUID(t.Person.ID), FirstName: t.Person.FirstName, LastName: t.Person.LastName, Deleted: t.Person.Deleted,
		}
	}
	return out
}

func teammate(t *Teammate) *oapi.Teammate {
	if t == nil {
		return nil
	}
	return &oapi.Teammate{Id: openapi_types.UUID(t.ID), DisplayName: t.DisplayName}
}

func idOf(id *openapi_types.UUID) *uuid.UUID {
	if id == nil {
		return nil
	}
	u := uuid.UUID(*id)
	return &u
}

func dayOf(d *openapi_types.Date) *time.Time {
	if d == nil {
		return nil
	}
	t := time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, time.UTC)
	return &t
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

func invalidCursor(ctx context.Context) oapi.BadRequestJSONResponse {
	return oapi.BadRequestJSONResponse(apierror.New(ctx, apierror.InvalidCursor, "The cursor is not valid for this request."))
}

func validationFailed(ctx context.Context, e *InvalidError) oapi.ValidationFailedJSONResponse {
	code := apierror.DetailInvalid
	if e.Required {
		code = apierror.DetailRequired
	}
	return oapi.ValidationFailedJSONResponse(apierror.New(ctx, apierror.ValidationFailed, "The request body is invalid.",
		apierror.Detail(e.Field, code, e.Message)))
}
