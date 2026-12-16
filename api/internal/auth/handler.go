package auth

import (
	"context"
	"errors"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/Writ-HQ/writ/api/internal/apierror"
	"github.com/Writ-HQ/writ/api/internal/oapi"
)

// Handler implements the account operations of oapi.StrictServerInterface:
// the caller's own account, and locking and unlocking accounts for
// platform administrators.
type Handler struct {
	accounts *Accounts
	// creation says whether a user may create a workspace now, and of
	// which kinds; nil is only platform administrators, of any kind. The
	// tenants module decides (it imports this one, so it is passed in).
	creation func(context.Context, User) (WorkspaceCreation, error)
	// sessionsEnd says whether tokens are checked with the identity
	// provider, without which signing out everywhere would end nothing.
	sessionsEnd bool
}

// WorkspaceCreation is whether a user may create a workspace now, and the
// kinds they may choose (decision 0067).
type WorkspaceCreation struct {
	Allowed bool
	Kinds   []string
}

// NewHandler returns a Handler. accounts may be nil where no test calls
// the platform operations.
func NewHandler(accounts *Accounts) *Handler { return &Handler{accounts: accounts} }

// WithWorkspaceCreation sets what GetMe says about creating a workspace:
// tenants.Service.Creation.
func (h *Handler) WithWorkspaceCreation(creation func(context.Context, User) (WorkspaceCreation, error)) *Handler {
	h.creation = creation
	return h
}

// WithSessionEnding says the server asks the identity provider about
// every token (OIDC_INTROSPECTION_*), so SignOutEverywhere can work.
func (h *Handler) WithSessionEnding(on bool) *Handler {
	h.sessionsEnd = on
	return h
}

// SignOutEverywhere ends every login of the caller's, this one included.
func (h *Handler) SignOutEverywhere(ctx context.Context, _ oapi.SignOutEverywhereRequestObject) (oapi.SignOutEverywhereResponseObject, error) {
	user, ok := UserFromContext(ctx)
	if !ok {
		return nil, errors.New("auth: SignOutEverywhere reached without an authenticated user")
	}
	if !h.sessionsEnd {
		return oapi.SignOutEverywhere503JSONResponse{ServiceUnavailableJSONResponse: oapi.ServiceUnavailableJSONResponse(
			apierror.New(ctx, apierror.ProviderNotConfigured, "This server cannot end logins."))}, nil
	}
	if err := h.accounts.EndSessions(ctx, user.ID); err != nil {
		return nil, err
	}
	return oapi.SignOutEverywhere204Response{}, nil
}

// GetMe returns the authenticated user's own account.
func (h *Handler) GetMe(ctx context.Context, _ oapi.GetMeRequestObject) (oapi.GetMeResponseObject, error) {
	user, ok := UserFromContext(ctx)
	if !ok {
		// The authentication middleware runs before every operation that
		// is not public, so this is a wiring mistake, not a client error.
		return nil, errors.New("auth: GetMe reached without an authenticated user")
	}
	creation := WorkspaceCreation{Allowed: user.PlatformAdmin}
	if user.PlatformAdmin {
		creation.Kinds = []string{"office", "campaign", "advocacy", "charity", "business"}
	}
	if h.creation != nil {
		var err error
		if creation, err = h.creation(ctx, user); err != nil {
			return nil, err
		}
	}
	kinds := make([]oapi.TenantKind, len(creation.Kinds))
	for i, k := range creation.Kinds {
		kinds[i] = oapi.TenantKind(k)
	}
	return oapi.GetMe200JSONResponse{
		Id:                 openapi_types.UUID(user.ID),
		Email:              user.Email,
		DisplayName:        user.DisplayName,
		Locale:             oapi.CurrentUserLocale(user.Locale),
		Avatar:             user.Avatar,
		TourSeenAt:         user.TourSeenAt,
		PlatformAdmin:      user.PlatformAdmin,
		CanCreateWorkspace: creation.Allowed,
		WorkspaceKinds:     kinds,
	}, nil
}

// MarkMyTourSeen records that the user finished or skipped the welcome
// tour. The first time is kept.
func (h *Handler) MarkMyTourSeen(ctx context.Context, _ oapi.MarkMyTourSeenRequestObject) (oapi.MarkMyTourSeenResponseObject, error) {
	user, ok := UserFromContext(ctx)
	if !ok {
		return nil, errors.New("auth: MarkMyTourSeen reached without an authenticated user")
	}
	if err := h.accounts.MarkTourSeen(ctx, user.ID); err != nil {
		return nil, err
	}
	return oapi.MarkMyTourSeen204Response{}, nil
}

// SetMyAvatar saves the face the user chose, or clears it (decision 0073).
func (h *Handler) SetMyAvatar(ctx context.Context, req oapi.SetMyAvatarRequestObject) (oapi.SetMyAvatarResponseObject, error) {
	user, ok := UserFromContext(ctx)
	if !ok {
		return nil, errors.New("auth: SetMyAvatar reached without an authenticated user")
	}
	if req.Body == nil {
		return oapi.SetMyAvatar400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(
			apierror.New(ctx, apierror.BadRequest, "A request body is required."))}, nil
	}
	err := h.accounts.SetAvatar(ctx, user.ID, req.Body.Avatar)
	var invalid *InvalidError
	switch {
	case err == nil:
		return oapi.SetMyAvatar204Response{}, nil
	case errors.As(err, &invalid):
		return oapi.SetMyAvatar422JSONResponse{ValidationFailedJSONResponse: oapi.ValidationFailedJSONResponse(
			apierror.New(ctx, apierror.ValidationFailed, "The request body is invalid.",
				apierror.Detail(invalid.Field, apierror.DetailInvalid, invalid.Message)))}, nil
	default:
		return nil, err
	}
}

// LockAccount locks an account.
func (h *Handler) LockAccount(ctx context.Context, req oapi.LockAccountRequestObject) (oapi.LockAccountResponseObject, error) {
	res, status, body, err := h.setLocked(ctx, req.Body, true)
	if err != nil {
		return nil, err
	}
	if status == 0 {
		return oapi.LockAccount200JSONResponse(res), nil
	}
	switch status {
	case 400:
		return oapi.LockAccount400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(body)}, nil
	case 403:
		return oapi.LockAccount403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(body)}, nil
	case 404:
		return oapi.LockAccount404JSONResponse{NotFoundJSONResponse: oapi.NotFoundJSONResponse(body)}, nil
	case 409:
		return oapi.LockAccount409JSONResponse{ConflictJSONResponse: oapi.ConflictJSONResponse(body)}, nil
	default:
		return oapi.LockAccount422JSONResponse{ValidationFailedJSONResponse: oapi.ValidationFailedJSONResponse(body)}, nil
	}
}

// UnlockAccount unlocks an account.
func (h *Handler) UnlockAccount(ctx context.Context, req oapi.UnlockAccountRequestObject) (oapi.UnlockAccountResponseObject, error) {
	res, status, body, err := h.setLocked(ctx, req.Body, false)
	if err != nil {
		return nil, err
	}
	if status == 0 {
		return oapi.UnlockAccount200JSONResponse(res), nil
	}
	switch status {
	case 400:
		return oapi.UnlockAccount400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(body)}, nil
	case 403:
		return oapi.UnlockAccount403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(body)}, nil
	case 404:
		return oapi.UnlockAccount404JSONResponse{NotFoundJSONResponse: oapi.NotFoundJSONResponse(body)}, nil
	case 409:
		return oapi.UnlockAccount409JSONResponse{ConflictJSONResponse: oapi.ConflictJSONResponse(body)}, nil
	default:
		return oapi.UnlockAccount422JSONResponse{ValidationFailedJSONResponse: oapi.ValidationFailedJSONResponse(body)}, nil
	}
}

// setLocked does the work of both operations. A status of 0 means
// success; otherwise status and body are the error to answer with.
// Permission is checked before the body is read.
func (h *Handler) setLocked(ctx context.Context, body *oapi.AccountLockRequest, locked bool) (oapi.AccountLockResult, int, oapi.Error, error) {
	user, ok := UserFromContext(ctx)
	if !ok {
		return oapi.AccountLockResult{}, 0, oapi.Error{}, errors.New("auth: account operation reached without an authenticated user")
	}
	if !user.PlatformAdmin {
		return oapi.AccountLockResult{}, 403, apierror.New(ctx, apierror.PermissionDenied,
			"Only a platform administrator may lock or unlock accounts."), nil
	}
	if body == nil {
		return oapi.AccountLockResult{}, 400, apierror.New(ctx, apierror.BadRequest, "A request body is required."), nil
	}
	id, now, err := h.accounts.SetLocked(ctx, user, body.Email, locked, body.Reason)
	var invalid *InvalidError
	switch {
	case err == nil:
		return oapi.AccountLockResult{UserId: openapi_types.UUID(id), Locked: now}, 0, oapi.Error{}, nil
	case errors.As(err, &invalid):
		return oapi.AccountLockResult{}, 422, apierror.New(ctx, apierror.ValidationFailed, "The request body is invalid.",
			apierror.Detail(invalid.Field, apierror.DetailInvalid, invalid.Message)), nil
	case errors.Is(err, ErrNotPlatformAdmin):
		return oapi.AccountLockResult{}, 403, apierror.New(ctx, apierror.PermissionDenied,
			"Only a platform administrator may lock or unlock accounts."), nil
	case errors.Is(err, ErrNoSuchAccount):
		return oapi.AccountLockResult{}, 404, apierror.New(ctx, apierror.NotFound, "No account has that address."), nil
	case errors.Is(err, ErrAmbiguousAccount):
		return oapi.AccountLockResult{}, 409, apierror.New(ctx, apierror.Conflict,
			"More than one account has that address; lock it in the database."), nil
	case errors.Is(err, ErrOwnAccount):
		return oapi.AccountLockResult{}, 409, apierror.New(ctx, apierror.Conflict,
			"A platform administrator cannot lock or unlock their own account."), nil
	default:
		return oapi.AccountLockResult{}, 0, oapi.Error{}, err
	}
}
