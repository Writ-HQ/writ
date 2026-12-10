package starter

import (
	"context"
	"errors"

	"github.com/Writ-HQ/writ/api/internal/apierror"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/oapi"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

// Handler implements previewWorkspaceSetup.
type Handler struct {
	// mayCreate is tenants.Service.CanCreate: only someone who may create a
	// workspace previews one.
	mayCreate func(auth.User) bool
}

// NewHandler returns a Handler.
func NewHandler(mayCreate func(auth.User) bool) *Handler { return &Handler{mayCreate: mayCreate} }

// PreviewWorkspaceSetup returns what a setup would make. Nothing is made.
func (h *Handler) PreviewWorkspaceSetup(ctx context.Context, req oapi.PreviewWorkspaceSetupRequestObject) (oapi.PreviewWorkspaceSetupResponseObject, error) {
	user, ok := auth.UserFromContext(ctx)
	if !ok {
		return nil, errors.New("starter: reached without an authenticated user")
	}
	if !h.mayCreate(user) {
		return oapi.PreviewWorkspaceSetup403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(
			apierror.New(ctx, apierror.PermissionDenied, "The caller is not allowed to perform this action."))}, nil
	}
	if req.Body == nil {
		return oapi.PreviewWorkspaceSetup400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(
			apierror.New(ctx, apierror.BadRequest, "The request body is missing."))}, nil
	}
	goals := make([]Goal, len(req.Body.Goals))
	for i, g := range req.Body.Goals {
		goals[i] = Goal(g)
	}
	languages := make([]string, len(req.Body.Languages))
	for i, l := range req.Body.Languages {
		languages[i] = string(l)
	}
	p, err := PreviewOf(tenants.Kind(req.Body.Kind), goals, languages)
	var invalid *tenants.InvalidError
	switch {
	case errors.As(err, &invalid):
		code := apierror.DetailInvalid
		if invalid.Required {
			code = apierror.DetailRequired
		}
		return oapi.PreviewWorkspaceSetup422JSONResponse{ValidationFailedJSONResponse: oapi.ValidationFailedJSONResponse(
			apierror.New(ctx, apierror.ValidationFailed, "The request body is invalid.", apierror.Detail(invalid.Field, code, invalid.Message)))}, nil
	case err != nil:
		return nil, err
	}
	return oapi.PreviewWorkspaceSetup200JSONResponse(toAPI(p)), nil
}

func toAPI(p Preview) oapi.WorkspaceSetupPreview {
	out := oapi.WorkspaceSetupPreview{
		Goals:    make([]oapi.SetupGoal, len(p.Goals)),
		Sections: make([]oapi.Section, len(p.Sections)),
		Items:    make([]oapi.StarterItem, len(p.Items)),
	}
	for i, g := range p.Goals {
		out.Goals[i] = oapi.SetupGoal(g)
	}
	for i, s := range p.Sections {
		out.Sections[i] = oapi.Section(s)
	}
	for i, it := range p.Items {
		out.Items[i] = oapi.StarterItem{Id: it.ID, Type: oapi.StarterItemType(it.Type), NameEn: it.Name.EN, NameFr: it.Name.FR}
	}
	return out
}
