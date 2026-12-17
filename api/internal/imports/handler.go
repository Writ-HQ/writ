package imports

import (
	"context"
	"errors"
	"io"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/Writ-HQ/writ/api/internal/apierror"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/contacts"
	"github.com/Writ-HQ/writ/api/internal/oapi"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

// Handler implements the import operations of oapi.StrictServerInterface.
// Permission is checked before anything in the request is read.
type Handler struct {
	service *Service
}

// NewHandler returns a Handler.
func NewHandler(service *Service) *Handler {
	return &Handler{service: service}
}

var (
	errNoUser       = errors.New("imports: handler reached without an authenticated user")
	errNoMembership = errors.New("imports: handler reached without a resolved tenant")
)

// ListImports lists the tenant's imports.
func (h *Handler) ListImports(ctx context.Context, req oapi.ListImportsRequestObject) (oapi.ListImportsResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	if !m.Role.Can(tenants.ImportManage) {
		return oapi.ListImports403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	}
	var cursor string
	if req.Params.Cursor != nil {
		cursor = *req.Params.Cursor
	}
	limit := 0
	if req.Params.Limit != nil {
		limit = int(*req.Params.Limit)
		if limit < 1 || limit > MaxPageSize {
			return oapi.ListImports400JSONResponse{BadRequestJSONResponse: invalidParam(ctx, "limit")}, nil
		}
	}
	page, next, err := h.service.ListImports(ctx, user, m, cursor, limit)
	switch {
	case errors.Is(err, ErrInvalidCursor):
		return oapi.ListImports400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(
			apierror.New(ctx, apierror.InvalidCursor, "The cursor is not valid for this request."))}, nil
	case err != nil:
		return nil, err
	}
	out := oapi.ImportPage{Data: make([]oapi.Import, len(page))}
	for i, imp := range page {
		out.Data[i] = toAPIImport(imp)
	}
	if next != "" {
		out.Page.NextCursor = &next
	}
	return oapi.ListImports200JSONResponse(out), nil
}

// UploadImport takes a CSV file.
func (h *Handler) UploadImport(ctx context.Context, req oapi.UploadImportRequestObject) (oapi.UploadImportResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	if !m.Role.Can(tenants.ImportManage) {
		return oapi.UploadImport403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	}
	var data []byte
	if req.Body != nil {
		// One byte past the limit, to tell a file at the limit from one
		// over it.
		if data, err = io.ReadAll(io.LimitReader(req.Body, MaxFileBytes+1)); err != nil {
			return oapi.UploadImport400JSONResponse{BadRequestJSONResponse: invalidParam(ctx, "file")}, nil
		}
	}
	imp, err := h.service.Upload(ctx, user, m, data)
	var invalidErr *InvalidError
	switch {
	case errors.As(err, &invalidErr):
		return oapi.UploadImport422JSONResponse{ValidationFailedJSONResponse: validationFailed(ctx, invalidErr)}, nil
	case err != nil:
		return nil, err
	}
	return oapi.UploadImport201JSONResponse(toAPIImport(imp)), nil
}

// UploadMailchimpImport takes an audience exported from Mailchimp: its
// ZIP or one of its CSVs (decision 0092).
func (h *Handler) UploadMailchimpImport(ctx context.Context, req oapi.UploadMailchimpImportRequestObject) (oapi.UploadMailchimpImportResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	if !m.Role.Can(tenants.ImportManage) {
		return oapi.UploadMailchimpImport403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	}
	var data []byte
	if req.Body != nil {
		if data, err = io.ReadAll(io.LimitReader(req.Body, MaxFileBytes+1)); err != nil {
			return oapi.UploadMailchimpImport400JSONResponse{BadRequestJSONResponse: invalidParam(ctx, "file")}, nil
		}
	}
	filename := ""
	if req.Params.Filename != nil {
		filename = *req.Params.Filename
	}
	imp, err := h.service.UploadMailchimp(ctx, user, m, data, filename)
	var invalidErr *InvalidError
	switch {
	case errors.As(err, &invalidErr):
		return oapi.UploadMailchimpImport422JSONResponse{ValidationFailedJSONResponse: validationFailed(ctx, invalidErr)}, nil
	case err != nil:
		return nil, err
	}
	return oapi.UploadMailchimpImport201JSONResponse(toAPIImport(imp)), nil
}

// GetImport returns one import.
func (h *Handler) GetImport(ctx context.Context, req oapi.GetImportRequestObject) (oapi.GetImportResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	imp, err := h.service.GetImport(ctx, user, m, uuid.UUID(req.ImportId))
	switch {
	case errors.Is(err, ErrForbidden):
		return oapi.GetImport403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	case errors.Is(err, ErrNotFound):
		return oapi.GetImport404JSONResponse{NotFoundJSONResponse: notFound(ctx)}, nil
	case err != nil:
		return nil, err
	}
	return oapi.GetImport200JSONResponse(toAPIImport(imp)), nil
}

// CheckImport checks an import against a mapping.
func (h *Handler) CheckImport(ctx context.Context, req oapi.CheckImportRequestObject) (oapi.CheckImportResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	if !m.Role.Can(tenants.ImportManage) {
		return oapi.CheckImport403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	}
	var (
		mapping []ColumnMapping
		opts    Options
	)
	if b := req.Body; b != nil {
		for _, c := range b.Mapping {
			cm := ColumnMapping{Column: int(c.Column), Target: Target(c.Target)}
			if c.FieldId != nil {
				cm.FieldID = uuid.UUID(*c.FieldId)
			}
			mapping = append(mapping, cm)
		}
		if o := b.Options; o != nil {
			if o.TagIds != nil {
				for _, id := range *o.TagIds {
					opts.TagIDs = append(opts.TagIDs, uuid.UUID(id))
				}
			}
			if o.Consent != nil {
				opts.Consent = &contacts.ConsentCondition{
					Channel: contacts.Channel(o.Consent.Channel), Status: contacts.ConsentStatus(o.Consent.Status),
				}
			}
			if o.OnDuplicate != nil {
				opts.OnDuplicate = OnDuplicate(*o.OnDuplicate)
			}
		}
	}
	imp, err := h.service.Check(ctx, user, m, uuid.UUID(req.ImportId), mapping, opts)
	var invalidErr *InvalidError
	switch {
	case errors.As(err, &invalidErr):
		return oapi.CheckImport422JSONResponse{ValidationFailedJSONResponse: validationFailed(ctx, invalidErr)}, nil
	case errors.Is(err, ErrNotFound):
		return oapi.CheckImport404JSONResponse{NotFoundJSONResponse: notFound(ctx)}, nil
	case errors.Is(err, ErrWrongStep):
		return oapi.CheckImport409JSONResponse{ConflictJSONResponse: wrongStep(ctx)}, nil
	case err != nil:
		return nil, err
	}
	return oapi.CheckImport200JSONResponse(toAPIImport(imp)), nil
}

// CommitImport starts writing a checked import.
func (h *Handler) CommitImport(ctx context.Context, req oapi.CommitImportRequestObject) (oapi.CommitImportResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	if !m.Role.Can(tenants.ImportManage) {
		return oapi.CommitImport403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	}
	imp, err := h.service.Commit(ctx, user, m, uuid.UUID(req.ImportId))
	switch {
	case errors.Is(err, ErrNotFound):
		return oapi.CommitImport404JSONResponse{NotFoundJSONResponse: notFound(ctx)}, nil
	case errors.Is(err, ErrWrongStep):
		return oapi.CommitImport409JSONResponse{ConflictJSONResponse: wrongStep(ctx)}, nil
	case err != nil:
		return nil, err
	}
	return oapi.CommitImport202JSONResponse(toAPIImport(imp)), nil
}

// UndoImport undoes a committed import.
func (h *Handler) UndoImport(ctx context.Context, req oapi.UndoImportRequestObject) (oapi.UndoImportResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	if !m.Role.Can(tenants.ImportManage) {
		return oapi.UndoImport403JSONResponse{ForbiddenJSONResponse: forbidden(ctx)}, nil
	}
	imp, err := h.service.Undo(ctx, user, m, uuid.UUID(req.ImportId))
	switch {
	case errors.Is(err, ErrNotFound):
		return oapi.UndoImport404JSONResponse{NotFoundJSONResponse: notFound(ctx)}, nil
	case errors.Is(err, ErrWrongStep):
		return oapi.UndoImport409JSONResponse{ConflictJSONResponse: wrongStep(ctx)}, nil
	case err != nil:
		return nil, err
	}
	return oapi.UndoImport200JSONResponse(toAPIImport(imp)), nil
}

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

func notFound(ctx context.Context) oapi.NotFoundJSONResponse {
	return oapi.NotFoundJSONResponse(apierror.New(ctx, apierror.NotFound, "The resource was not found."))
}

func forbidden(ctx context.Context) oapi.ForbiddenJSONResponse {
	return oapi.ForbiddenJSONResponse(apierror.New(ctx, apierror.PermissionDenied,
		"The caller is not allowed to perform this action."))
}

func wrongStep(ctx context.Context) oapi.ConflictJSONResponse {
	return oapi.ConflictJSONResponse(apierror.New(ctx, apierror.Conflict, "The import is not at the step this needs."))
}

func invalidParam(ctx context.Context, name string) oapi.BadRequestJSONResponse {
	return oapi.BadRequestJSONResponse(apierror.New(ctx, apierror.BadRequest, "The request is malformed.",
		apierror.Detail(name, apierror.DetailInvalid, "The parameter is missing or invalid.")))
}

func validationFailed(ctx context.Context, e *InvalidError) oapi.ValidationFailedJSONResponse {
	code := apierror.DetailInvalid
	if e.Required {
		code = apierror.DetailRequired
	}
	return oapi.ValidationFailedJSONResponse(apierror.New(ctx, apierror.ValidationFailed, "The request body is invalid.",
		apierror.Detail(e.Field, code, e.Message)))
}

func toAPIImport(imp Import) oapi.Import {
	columns := make([]oapi.ImportColumn, len(imp.Columns))
	for i, c := range imp.Columns {
		columns[i] = oapi.ImportColumn{Index: int32(c.Index), Name: c.Name} //nolint:gosec // at most MaxColumns
		if c.Suggested != "" {
			t := oapi.ImportTarget(c.Suggested)
			columns[i].Suggested = &t
		}
	}
	out := oapi.Import{
		Id: openapi_types.UUID(imp.ID), Status: oapi.ImportStatus(imp.Status), RowCount: int32(imp.RowCount), //nolint:gosec // at most MaxRows
		Columns: columns, CreatedBy: openapi_types.UUID(imp.CreatedBy),
		CreatedCount: int32p(imp.Created), SkippedCount: int32p(imp.Skipped), UndoneCount: int32p(imp.Undone),
		CommittedAt: utc(imp.CommittedAt), UndoneAt: utc(imp.UndoneAt),
		CreatedAt: imp.CreatedAt.UTC(), UpdatedAt: imp.UpdatedAt.UTC(), Source: oapi.ImportSource(imp.Source),
	}
	if out.Source == "" {
		out.Source = oapi.ImportSource(SourceCSV)
	}
	if f := imp.Mailchimp; f != nil {
		out.Mailchimp = &oapi.ImportMailchimpFiles{
			Subscribed: n32(f.Subscribed), Unsubscribed: n32(f.Unsubscribed), Cleaned: n32(f.Cleaned),
			NonSubscribed: n32(f.NonSubscribed), Unknown: n32(f.Unknown), LeftOut: n32(f.LeftOut),
		}
	}
	if imp.Mapping != nil {
		mapping := make([]oapi.ImportColumnMapping, len(imp.Mapping))
		for i, c := range imp.Mapping {
			mapping[i] = oapi.ImportColumnMapping{Column: int32(c.Column), Target: oapi.ImportTarget(c.Target)} //nolint:gosec // at most MaxColumns
			if c.FieldID != uuid.Nil {
				id := openapi_types.UUID(c.FieldID)
				mapping[i].FieldId = &id
			}
		}
		out.Mapping = &mapping
	}
	if o := imp.Options; o != nil {
		opts := oapi.ImportOptions{}
		if len(o.TagIDs) > 0 {
			ids := make([]openapi_types.UUID, len(o.TagIDs))
			for i, id := range o.TagIDs {
				ids[i] = openapi_types.UUID(id)
			}
			opts.TagIds = &ids
		}
		if o.Consent != nil {
			opts.Consent = &oapi.ListConsentCondition{
				Channel: oapi.ConsentChannel(o.Consent.Channel), Status: oapi.ConsentStatus(o.Consent.Status),
			}
		}
		if o.OnDuplicate != "" {
			d := oapi.ImportOnDuplicate(o.OnDuplicate)
			opts.OnDuplicate = &d
		}
		out.Options = &opts
	}
	if c := imp.Check; c != nil {
		check := oapi.ImportCheckResult{
			Ok: int32(c.OK), Errors: int32(c.Errors), Duplicates: int32(c.Duplicates), Erased: int32(c.Erased), //nolint:gosec // at most MaxRows
			Problems: make([]oapi.ImportProblem, len(c.Problems)), Preview: make([]oapi.ImportPreviewRow, len(c.Preview)),
			NewTags: orEmpty(c.NewTags), AddressesUnread: n32(c.AddressesUnread),
		}
		if mc := c.Mailchimp; mc != nil {
			check.Mailchimp = &oapi.ImportMailchimpCheck{
				OptedIn: n32(mc.OptedIn), NoOptInTime: n32(mc.NoOptInTime), OptedOut: n32(mc.OptedOut),
				Suppressed: n32(mc.Suppressed), NotSubscribed: n32(mc.NotSubscribed), UnknownKind: n32(mc.UnknownKind),
				KnownOptedOut: n32(mc.KnownOptedOut), KnownSuppressed: n32(mc.KnownSuppressed),
			}
		}
		for i, p := range c.Problems {
			check.Problems[i] = oapi.ImportProblem{Row: int32(p.Row), Target: p.Target, Message: p.Message} //nolint:gosec // at most MaxRows
		}
		for i, p := range c.Preview {
			check.Preview[i] = oapi.ImportPreviewRow{
				Row: int32(p.Row), FirstName: p.FirstName, LastName: p.LastName, Emails: orEmpty(p.Emails), //nolint:gosec // at most MaxRows
				Phones: orEmpty(p.Phones), Language: oapi.PersonLanguage(p.Language), City: p.City,
			}
		}
		out.Check = &check
	}
	return out
}

// n32 is a count as the API gives it; every count is at most MaxRows.
func n32(n int) int32 { return int32(min(n, MaxRows)) } //nolint:gosec // capped at MaxRows

func int32p(n *int) *int32 {
	if n == nil {
		return nil
	}
	v := int32(*n) //nolint:gosec // at most MaxRows
	return &v
}

func utc[T interface{ UTC() T }](t *T) *T {
	if t == nil {
		return nil
	}
	u := (*t).UTC()
	return &u
}

func orEmpty(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}
