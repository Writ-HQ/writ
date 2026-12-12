package platform

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/adminlog"
	"github.com/Writ-HQ/writ/api/internal/apierror"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/oapi"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

// eventsShown is how many of an account's security events its page lists.
const eventsShown = 50

// eventsReported is the most an access report lists: more than an account
// gathers before the retention purge removes them.
const eventsReported = 10000

// Team takes a closing account off a workspace's team (decision 0077).
// *tenants.Service implements it.
type Team interface {
	RemoveClosingAccount(ctx context.Context, admin auth.User, tenantID, userID uuid.UUID) error
}

// Provider closes an account at the identity provider (decision 0077).
// *signin.Service implements it.
type Provider interface {
	CloseAccount(ctx context.Context, subject string, id uuid.UUID) error
}

// WithAccounts lets the handler close accounts: team takes them off
// workspaces and provider closes them at the identity provider. Without
// it, closing is 503.
func (h *Handler) WithAccounts(team Team, provider Provider) *Handler {
	h.team, h.provider = team, provider
	return h
}

// ListAdminAccounts returns one page of accounts, newest first.
func (h *Handler) ListAdminAccounts(ctx context.Context, req oapi.ListAdminAccountsRequestObject) (oapi.ListAdminAccountsResponseObject, error) {
	p := req.Params
	var limit *int
	if p.Limit != nil {
		l := int(*p.Limit)
		limit = &l
	}
	page, bad, err := h.accountPage(ctx, accountQuery{status: p.Status, admin: p.PlatformAdmin, noWorkspace: p.NoWorkspace, cursor: p.Cursor, limit: limit})
	switch {
	case bad != nil:
		return oapi.ListAdminAccounts400JSONResponse{BadRequestJSONResponse: *bad}, nil
	case errors.Is(err, errForbidden):
		return oapi.ListAdminAccounts403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	case err != nil:
		return nil, err
	}
	return oapi.ListAdminAccounts200JSONResponse(page), nil
}

// SearchAdminAccounts is ListAdminAccounts for accounts whose name or
// address holds the text, which comes in the body, never the URL.
func (h *Handler) SearchAdminAccounts(ctx context.Context, req oapi.SearchAdminAccountsRequestObject) (oapi.SearchAdminAccountsResponseObject, error) {
	if user, ok := auth.UserFromContext(ctx); ok && !user.PlatformAdmin {
		return oapi.SearchAdminAccounts403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	}
	b := req.Body
	if b == nil {
		return oapi.SearchAdminAccounts400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(
			apierror.New(ctx, apierror.BadRequest, "A request body is required."))}, nil
	}
	q := strings.TrimSpace(b.Query)
	if q == "" || utf8.RuneCountInString(q) > maxQuery {
		return oapi.SearchAdminAccounts422JSONResponse{ValidationFailedJSONResponse: oapi.ValidationFailedJSONResponse(
			apierror.New(ctx, apierror.ValidationFailed, "The request is not valid.",
				apierror.Detail("query", apierror.DetailInvalid, fmt.Sprintf("query must be 1 to %d characters.", maxQuery))))}, nil
	}
	page, bad, err := h.accountPage(ctx, accountQuery{
		query: &q, status: b.Status, admin: b.PlatformAdmin, noWorkspace: b.NoWorkspace, cursor: b.Cursor, limit: b.Limit,
	})
	switch {
	case bad != nil:
		return oapi.SearchAdminAccounts400JSONResponse{BadRequestJSONResponse: *bad}, nil
	case errors.Is(err, errForbidden):
		return oapi.SearchAdminAccounts403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	case err != nil:
		return nil, err
	}
	return oapi.SearchAdminAccounts200JSONResponse(page), nil
}

// accountQuery is what the list and the search both take.
type accountQuery struct {
	query       *string
	status      *oapi.AdminAccountStatus
	admin       *bool
	noWorkspace *bool
	cursor      *string
	limit       *int
}

// accountPage reads one page of accounts, or says which parameter is bad.
func (h *Handler) accountPage(ctx context.Context, aq accountQuery) (oapi.AdminAccountPage, *oapi.BadRequestJSONResponse, error) {
	badParam := func(name string) *oapi.BadRequestJSONResponse {
		b := oapi.BadRequestJSONResponse(apierror.New(ctx, apierror.BadRequest, "The request is malformed.",
			apierror.Detail(name, apierror.DetailInvalid, "The parameter is missing or invalid.")))
		return &b
	}
	f := auth.AccountFilter{Limit: DefaultPageSize, Query: aq.query, Admin: aq.admin, NoWorkspace: aq.noWorkspace}
	if aq.limit != nil {
		f.Limit = *aq.limit
		if f.Limit < 1 || f.Limit > MaxPageSize {
			return oapi.AdminAccountPage{}, badParam("limit"), nil
		}
	}
	if aq.status != nil {
		if !aq.status.Valid() {
			return oapi.AdminAccountPage{}, badParam("status"), nil
		}
		st := auth.AccountStatus(*aq.status)
		f.Status = &st
	}
	if aq.cursor != nil && *aq.cursor != "" {
		id, err := decodeCursor(*aq.cursor)
		if err != nil {
			b := oapi.BadRequestJSONResponse(apierror.New(ctx, apierror.InvalidCursor, "The cursor is not valid for this request."))
			return oapi.AdminAccountPage{}, &b, nil
		}
		f.After = id
	}

	out := oapi.AdminAccountPage{Data: []oapi.AdminAccount{}}
	limit := f.Limit
	f.Limit++
	err := h.asAdmin(ctx, func(_ auth.User, tx pgx.Tx) error {
		rows, err := auth.PlatformAccounts(ctx, tx, f)
		if err != nil {
			return err
		}
		if len(rows) > limit {
			rows = rows[:limit]
			next := encodeCursor(rows[limit-1].ID)
			out.Page.NextCursor = &next
		}
		out.Data = make([]oapi.AdminAccount, len(rows))
		for i, a := range rows {
			out.Data[i] = toAPIAccount(a)
		}
		return nil
	})
	if err != nil && !errors.Is(err, errForbidden) {
		err = fmt.Errorf("platform: listing accounts: %w", err)
	}
	return out, nil, err
}

func toAPIAccount(a auth.AdminAccount) oapi.AdminAccount {
	out := oapi.AdminAccount{
		Id: a.ID, DisplayName: a.DisplayName, Email: a.Email, Locale: oapi.AdminAccountLocale(a.Locale),
		PlatformAdmin: a.PlatformAdmin, Status: oapi.AdminAccountStatus(a.Status()),
		CreatedAt: a.CreatedAt.UTC(), Workspaces: a.Workspaces,
	}
	if a.LockedAt != nil {
		t := a.LockedAt.UTC()
		out.LockedAt = &t
	}
	if a.ClosedAt != nil {
		t := a.ClosedAt.UTC()
		out.ClosedAt = &t
	}
	return out
}

func toAPIAccountWorkspaces(ws []tenants.AccountWorkspace) []oapi.AdminAccountWorkspace {
	out := make([]oapi.AdminAccountWorkspace, len(ws))
	for i, w := range ws {
		out[i] = oapi.AdminAccountWorkspace{
			Workspace: oapi.AdminWorkspaceName{Id: w.Workspace.ID, Name: w.Workspace.Name, Kind: oapi.TenantKind(w.Workspace.Kind)},
			Role:      oapi.Role(w.Role), Status: oapi.AdminAccountWorkspaceStatus(w.Status),
			SoleOwner: w.SoleOwner, JoinedAt: w.JoinedAt.UTC(),
		}
	}
	return out
}

// activeWorkspaces counts the workspaces where the membership is active,
// as the account list does.
func activeWorkspaces(ws []tenants.AccountWorkspace) int64 {
	var n int64
	for _, w := range ws {
		if w.Status == "active" {
			n++
		}
	}
	return n
}

// GetAdminAccount opens one account: who, the workspaces it is on with
// its role, and the types and times of its latest security events.
func (h *Handler) GetAdminAccount(ctx context.Context, req oapi.GetAdminAccountRequestObject) (oapi.GetAdminAccountResponseObject, error) {
	var out oapi.AdminAccountDetail
	err := h.asAdmin(ctx, func(_ auth.User, tx pgx.Tx) error {
		a, err := auth.PlatformAccountByID(ctx, tx, req.AccountId)
		if err != nil {
			return err
		}
		ws, err := tenants.PlatformAccountWorkspaces(ctx, tx, a.ID)
		if err != nil {
			return err
		}
		a.Workspaces = activeWorkspaces(ws)
		events, err := auth.PlatformAccountEvents(ctx, tx, a.ID, eventsShown)
		if err != nil {
			return err
		}
		out.Account = toAPIAccount(a)
		out.Workspaces = toAPIAccountWorkspaces(ws)
		out.Events = make([]oapi.AdminAccountEvent, len(events))
		for i, e := range events {
			out.Events[i] = oapi.AdminAccountEvent{Id: e.ID, Type: e.Type, CreatedAt: e.CreatedAt.UTC()}
		}
		return nil
	})
	switch {
	case errors.Is(err, errForbidden):
		return oapi.GetAdminAccount403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	case errors.Is(err, auth.ErrNoSuchAccount):
		return oapi.GetAdminAccount404JSONResponse{NotFoundJSONResponse: notFound(ctx)}, nil
	case err != nil:
		return nil, fmt.Errorf("platform: opening an account: %w", err)
	}
	return oapi.GetAdminAccount200JSONResponse(out), nil
}

// CreateAdminAccountAccessReport records that an administrator read what
// Writ holds about an account, then returns it.
func (h *Handler) CreateAdminAccountAccessReport(ctx context.Context, req oapi.CreateAdminAccountAccessReportRequestObject) (oapi.CreateAdminAccountAccessReportResponseObject, error) {
	out := oapi.AdminAccountReport{GeneratedAt: h.now().UTC()}
	err := h.asAdmin(ctx, func(_ auth.User, tx pgx.Tx) error {
		a, err := auth.PlatformAccountByID(ctx, tx, req.AccountId)
		if err != nil {
			return err
		}
		if err := adminlog.Record(ctx, tx, adminlog.Event{
			Action: adminlog.AccountAccessReport, Target: adminlog.TargetUser, TargetID: a.ID,
		}); err != nil {
			return err
		}
		ws, err := tenants.PlatformAccountWorkspaces(ctx, tx, a.ID)
		if err != nil {
			return err
		}
		a.Workspaces = activeWorkspaces(ws)
		out.Account = toAPIAccount(a)
		out.Workspaces = toAPIAccountWorkspaces(ws)
		created, err := tenants.PlatformAccountCreations(ctx, tx, a.ID)
		if err != nil {
			return err
		}
		out.CreatedWorkspaces = make([]oapi.AdminAccountCreation, len(created))
		for i, c := range created {
			out.CreatedWorkspaces[i] = oapi.AdminAccountCreation{
				Workspace: oapi.AdminWorkspaceName{Id: c.Workspace.ID, Name: c.Workspace.Name, Kind: oapi.TenantKind(c.Workspace.Kind)},
				Trial:     c.Trial, CreatedAt: c.CreatedAt.UTC(),
			}
		}
		terms, err := auth.PlatformAccountTerms(ctx, tx, a.ID)
		if err != nil {
			return err
		}
		out.Terms = make([]oapi.AdminAccountTerms, len(terms))
		for i, t := range terms {
			out.Terms[i] = oapi.AdminAccountTerms{Version: t.Version, AcceptedAt: t.AcceptedAt.UTC()}
		}
		events, err := auth.PlatformAccountEvents(ctx, tx, a.ID, eventsReported)
		if err != nil {
			return err
		}
		out.Events = make([]oapi.AdminAccountReportEvent, len(events))
		for i, e := range events {
			out.Events[i] = oapi.AdminAccountReportEvent{Id: e.ID, Type: e.Type, Details: e.Details, CreatedAt: e.CreatedAt.UTC()}
		}
		return nil
	})
	switch {
	case errors.Is(err, errForbidden):
		return oapi.CreateAdminAccountAccessReport403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	case errors.Is(err, auth.ErrNoSuchAccount):
		return oapi.CreateAdminAccountAccessReport404JSONResponse{NotFoundJSONResponse: notFound(ctx)}, nil
	case err != nil:
		return nil, fmt.Errorf("platform: an account's access report: %w", err)
	}
	return oapi.CreateAdminAccountAccessReport200JSONResponse(out), nil
}

// outcome is the result of a change to an account: at most one field is
// set.
type outcome struct {
	forbidden   *oapi.ForbiddenJSONResponse
	bad         *oapi.BadRequestJSONResponse
	invalid     *oapi.ValidationFailedJSONResponse
	unavailable *oapi.ServiceUnavailableJSONResponse
	notFound    *oapi.NotFoundJSONResponse
	conflict    *oapi.ConflictJSONResponse
	err         error
}

func forbiddenOutcome(ctx context.Context) outcome {
	f := forbidden(ctx)
	return outcome{forbidden: &f}
}

func conflictOutcome(ctx context.Context, code apierror.Code, message string) outcome {
	c := oapi.ConflictJSONResponse(apierror.New(ctx, code, message))
	return outcome{conflict: &c}
}

func notFoundOutcome(ctx context.Context) outcome {
	n := notFound(ctx)
	return outcome{notFound: &n}
}

func unavailableOutcome(ctx context.Context, code apierror.Code, message string) outcome {
	u := oapi.ServiceUnavailableJSONResponse(apierror.New(ctx, code, message))
	return outcome{unavailable: &u}
}

// confirmed checks a change to an account before anything is read: the
// caller, the body, a reason of at most maxReason characters and that they
// have just confirmed who they are. It returns the caller and the trimmed
// reason, or the outcome to answer with.
func (h *Handler) confirmed(ctx context.Context, body *oapi.AdminAccountAction, maxReason int) (auth.User, string, *outcome) {
	user, ok := auth.UserFromContext(ctx)
	if !ok {
		return auth.User{}, "", &outcome{err: errNoUser}
	}
	// Permission before the body, as for workspaces.
	if !user.PlatformAdmin {
		o := forbiddenOutcome(ctx)
		return user, "", &o
	}
	if body == nil {
		b := oapi.BadRequestJSONResponse(apierror.New(ctx, apierror.BadRequest, "A request body is required."))
		return user, "", &outcome{bad: &b}
	}
	reason := strings.TrimSpace(body.Reason)
	var detail *oapi.ErrorDetail
	switch {
	case reason == "":
		d := apierror.Detail("reason", apierror.DetailRequired, "reason is required.")
		detail = &d
	case utf8.RuneCountInString(reason) > maxReason:
		d := apierror.Detail("reason", apierror.DetailInvalid, fmt.Sprintf("reason must be at most %d characters.", maxReason))
		detail = &d
	}
	if detail != nil {
		v := oapi.ValidationFailedJSONResponse(apierror.New(ctx, apierror.ValidationFailed, "The request is not valid.", *detail))
		return user, "", &outcome{invalid: &v}
	}
	if h.confirmer == nil {
		o := unavailableOutcome(ctx, apierror.ProviderNotConfigured,
			"This server does not run Writ's own sign-in, which changing an account needs.")
		return user, "", &o
	}
	if !h.confirmer.Confirmed(user, body.Confirmation) {
		b := oapi.BadRequestJSONResponse(apierror.New(ctx, apierror.SignInExpired, "Confirm who you are again."))
		return user, "", &outcome{bad: &b}
	}
	return user, reason, nil
}

// LockAdminAccount locks an account.
func (h *Handler) LockAdminAccount(ctx context.Context, req oapi.LockAdminAccountRequestObject) (oapi.LockAdminAccountResponseObject, error) {
	r := h.lock(ctx, req.AccountId, req.Body, true)
	switch {
	case r.forbidden != nil:
		return oapi.LockAdminAccount403JSONResponse{ForbiddenJSONResponse: *r.forbidden}, nil
	case r.bad != nil:
		return oapi.LockAdminAccount400JSONResponse{BadRequestJSONResponse: *r.bad}, nil
	case r.invalid != nil:
		return oapi.LockAdminAccount422JSONResponse{ValidationFailedJSONResponse: *r.invalid}, nil
	case r.unavailable != nil:
		return oapi.LockAdminAccount503JSONResponse{ServiceUnavailableJSONResponse: *r.unavailable}, nil
	case r.notFound != nil:
		return oapi.LockAdminAccount404JSONResponse{NotFoundJSONResponse: *r.notFound}, nil
	case r.conflict != nil:
		return oapi.LockAdminAccount409JSONResponse{ConflictJSONResponse: *r.conflict}, nil
	case r.err != nil:
		return nil, r.err
	}
	return oapi.LockAdminAccount204Response{}, nil
}

// UnlockAdminAccount unlocks an account.
func (h *Handler) UnlockAdminAccount(ctx context.Context, req oapi.UnlockAdminAccountRequestObject) (oapi.UnlockAdminAccountResponseObject, error) {
	r := h.lock(ctx, req.AccountId, req.Body, false)
	switch {
	case r.forbidden != nil:
		return oapi.UnlockAdminAccount403JSONResponse{ForbiddenJSONResponse: *r.forbidden}, nil
	case r.bad != nil:
		return oapi.UnlockAdminAccount400JSONResponse{BadRequestJSONResponse: *r.bad}, nil
	case r.invalid != nil:
		return oapi.UnlockAdminAccount422JSONResponse{ValidationFailedJSONResponse: *r.invalid}, nil
	case r.unavailable != nil:
		return oapi.UnlockAdminAccount503JSONResponse{ServiceUnavailableJSONResponse: *r.unavailable}, nil
	case r.notFound != nil:
		return oapi.UnlockAdminAccount404JSONResponse{NotFoundJSONResponse: *r.notFound}, nil
	case r.conflict != nil:
		return oapi.UnlockAdminAccount409JSONResponse{ConflictJSONResponse: *r.conflict}, nil
	case r.err != nil:
		return nil, r.err
	}
	return oapi.UnlockAdminAccount204Response{}, nil
}

// errClosed stops a change to a closed account inside its transaction.
var errClosed = errors.New("platform: the account is closed")

// lock locks or unlocks the account by id, as the lock by address does
// (decision 0021), once the administrator has confirmed who they are. A
// change is recorded in the account's security events and the admin
// panel's activity, with the reason; doing what is already done records
// nothing.
func (h *Handler) lock(ctx context.Context, id uuid.UUID, body *oapi.AdminAccountAction, locked bool) outcome {
	user, reason, stop := h.confirmed(ctx, body, auth.MaxReasonRunes)
	if stop != nil {
		return *stop
	}
	action := adminlog.AccountUnlocked
	if locked {
		action = adminlog.AccountLocked
	}
	err := h.asAdmin(ctx, func(_ auth.User, tx pgx.Tx) error {
		a, err := auth.PlatformAccountByID(ctx, tx, id)
		if err != nil {
			return err
		}
		if a.ClosedAt != nil {
			return errClosed
		}
		changed, err := auth.SetLockedByID(ctx, tx, id, locked, reason)
		if err != nil || !changed {
			return err
		}
		return adminlog.Record(ctx, tx, adminlog.Event{Action: action, Target: adminlog.TargetUser, TargetID: id, Reason: reason})
	})
	switch {
	case err == nil:
		return outcome{}
	case errors.Is(err, errForbidden):
		return forbiddenOutcome(ctx)
	case errors.Is(err, auth.ErrNoSuchAccount):
		return notFoundOutcome(ctx)
	case errors.Is(err, errClosed):
		return conflictOutcome(ctx, apierror.AccountClosed, "The account is closed.")
	case errors.Is(err, auth.ErrOwnAccount) || id == user.ID:
		return conflictOutcome(ctx, apierror.Conflict, "A platform administrator cannot lock or unlock their own account.")
	default:
		return outcome{err: fmt.Errorf("platform: locking an account: %w", err)}
	}
}

// CloseAdminAccount closes an account (decision 0077).
func (h *Handler) CloseAdminAccount(ctx context.Context, req oapi.CloseAdminAccountRequestObject) (oapi.CloseAdminAccountResponseObject, error) {
	r := h.close(ctx, req.AccountId, req.Body)
	switch {
	case r.forbidden != nil:
		return oapi.CloseAdminAccount403JSONResponse{ForbiddenJSONResponse: *r.forbidden}, nil
	case r.bad != nil:
		return oapi.CloseAdminAccount400JSONResponse{BadRequestJSONResponse: *r.bad}, nil
	case r.invalid != nil:
		return oapi.CloseAdminAccount422JSONResponse{ValidationFailedJSONResponse: *r.invalid}, nil
	case r.unavailable != nil:
		return oapi.CloseAdminAccount503JSONResponse{ServiceUnavailableJSONResponse: *r.unavailable}, nil
	case r.notFound != nil:
		return oapi.CloseAdminAccount404JSONResponse{NotFoundJSONResponse: *r.notFound}, nil
	case r.conflict != nil:
		return oapi.CloseAdminAccount409JSONResponse{ConflictJSONResponse: *r.conflict}, nil
	case r.err != nil:
		return nil, r.err
	}
	return oapi.CloseAdminAccount204Response{}, nil
}

// close closes an account, in three steps that each can be done again: it
// takes the account off every workspace, closes it at the identity
// provider, then closes it in Writ and records it with the reason. A step
// that fails leaves the account open, and closing again finishes.
func (h *Handler) close(ctx context.Context, id uuid.UUID, body *oapi.AdminAccountAction) outcome {
	user, reason, stop := h.confirmed(ctx, body, adminlog.MaxReason)
	if stop != nil {
		return *stop
	}
	if h.team == nil || h.provider == nil {
		return unavailableOutcome(ctx, apierror.ProviderNotConfigured,
			"This server does not run Writ's own sign-in, which closing an account needs.")
	}
	if id == user.ID {
		return conflictOutcome(ctx, apierror.Conflict, "A platform administrator cannot close their own account.")
	}

	var (
		account auth.AdminAccount
		ws      []tenants.AccountWorkspace
	)
	err := h.asAdmin(ctx, func(_ auth.User, tx pgx.Tx) error {
		var err error
		if account, err = auth.PlatformAccountByID(ctx, tx, id); err != nil {
			return err
		}
		ws, err = tenants.PlatformAccountWorkspaces(ctx, tx, id)
		return err
	})
	if o, done := closeError(ctx, err); done {
		return o
	}
	switch {
	case account.ClosedAt != nil:
		return conflictOutcome(ctx, apierror.AccountClosed, "The account is closed.")
	case account.PlatformAdmin:
		return conflictOutcome(ctx, apierror.Conflict, "Take the account's platform administrator rights away before closing it.")
	}
	for _, w := range ws {
		if w.SoleOwner {
			return conflictOutcome(ctx, apierror.LastOwner, "The account is the only owner of a workspace; it needs another owner first.")
		}
	}

	for _, w := range ws {
		err := h.team.RemoveClosingAccount(ctx, user, w.Workspace.ID, id)
		if o, done := closeError(ctx, err); done {
			return o
		}
	}
	if err := h.provider.CloseAccount(ctx, account.Subject, id); err != nil {
		return unavailableOutcome(ctx, apierror.ServiceUnavailable,
			"The identity provider could not close the account; try again.")
	}
	err = h.asAdmin(ctx, func(_ auth.User, tx pgx.Tx) error {
		if err := auth.CloseByID(ctx, tx, id, reason); err != nil {
			return err
		}
		return adminlog.Record(ctx, tx, adminlog.Event{
			Action: adminlog.AccountClosed, Target: adminlog.TargetUser, TargetID: id, Reason: reason,
			Metadata: map[string]any{"workspaces": len(ws)},
		})
	})
	if o, done := closeError(ctx, err); done {
		return o
	}
	return outcome{}
}

// closeError turns an error from a step of closing into its outcome, and
// says whether there was one.
func closeError(ctx context.Context, err error) (outcome, bool) {
	switch {
	case err == nil:
		return outcome{}, false
	case errors.Is(err, errForbidden), errors.Is(err, tenants.ErrNotPlatformAdmin):
		return forbiddenOutcome(ctx), true
	case errors.Is(err, auth.ErrNoSuchAccount):
		return notFoundOutcome(ctx), true
	case errors.Is(err, auth.ErrAccountClosed):
		return conflictOutcome(ctx, apierror.AccountClosed, "The account is closed."), true
	case errors.Is(err, auth.ErrAdminAccount):
		return conflictOutcome(ctx, apierror.Conflict, "Take the account's platform administrator rights away before closing it."), true
	case errors.Is(err, tenants.ErrLastOwner):
		return conflictOutcome(ctx, apierror.LastOwner, "The account is the only owner of a workspace; it needs another owner first."), true
	case errors.Is(err, auth.ErrOnAWorkspace):
		return conflictOutcome(ctx, apierror.Conflict, "The account joined a workspace while it was being closed; try again."), true
	case errors.Is(err, auth.ErrOwnAccount):
		return conflictOutcome(ctx, apierror.Conflict, "A platform administrator cannot close their own account."), true
	default:
		return outcome{err: fmt.Errorf("platform: closing an account: %w", err)}, true
	}
}
