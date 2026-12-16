package messaging

import (
	"context"
	"net/http"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/Writ-HQ/writ/api/internal/oapi"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

// GetSendingDomain returns the workspace's sending domain, if any.
func (h *Handler) GetSendingDomain(ctx context.Context, _ oapi.GetSendingDomainRequestObject) (oapi.GetSendingDomainResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	d, err := h.service.GetSendingDomain(ctx, user, m)
	if err != nil {
		if status, body := problem(ctx, err); status == http.StatusForbidden {
			return oapi.GetSendingDomain403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(body)}, nil
		}
		return nil, err
	}
	out := oapi.SendingDomainState{Available: h.service.DomainsOn()}
	if d != nil {
		out.Domain = ptr(SendingDomainToAPI(*d))
	}
	return oapi.GetSendingDomain200JSONResponse(out), nil
}

// AddSendingDomain starts verifying a domain.
func (h *Handler) AddSendingDomain(ctx context.Context, req oapi.AddSendingDomainRequestObject) (oapi.AddSendingDomainResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	if !m.Role.Can(tenants.MailSettingsManage) {
		_, body := problem(ctx, ErrForbidden)
		return oapi.AddSendingDomain403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(body)}, nil
	}
	if req.Body == nil {
		return oapi.AddSendingDomain400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(invalidParam(ctx, "body"))}, nil
	}
	d, err := h.service.AddSendingDomain(ctx, user, m, req.Body.Domain, req.Body.LocalPart)
	if err != nil {
		switch status, body := problem(ctx, err); status {
		case http.StatusForbidden:
			return oapi.AddSendingDomain403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(body)}, nil
		case http.StatusConflict:
			return oapi.AddSendingDomain409JSONResponse{ConflictJSONResponse: oapi.ConflictJSONResponse(body)}, nil
		case http.StatusUnprocessableEntity:
			return oapi.AddSendingDomain422JSONResponse{ValidationFailedJSONResponse: oapi.ValidationFailedJSONResponse(body)}, nil
		case http.StatusServiceUnavailable:
			return oapi.AddSendingDomain503JSONResponse{ServiceUnavailableJSONResponse: oapi.ServiceUnavailableJSONResponse(body)}, nil
		default:
			return nil, err
		}
	}
	return oapi.AddSendingDomain201JSONResponse(SendingDomainToAPI(d)), nil
}

// ChangeSendingDomain changes the part before the @.
func (h *Handler) ChangeSendingDomain(ctx context.Context, req oapi.ChangeSendingDomainRequestObject) (oapi.ChangeSendingDomainResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	if !m.Role.Can(tenants.MailSettingsManage) {
		_, body := problem(ctx, ErrForbidden)
		return oapi.ChangeSendingDomain403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(body)}, nil
	}
	if req.Body == nil {
		return oapi.ChangeSendingDomain400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(invalidParam(ctx, "body"))}, nil
	}
	d, err := h.service.ChangeSendingLocalPart(ctx, user, m, req.Body.LocalPart)
	if err != nil {
		switch status, body := problem(ctx, err); status {
		case http.StatusForbidden:
			return oapi.ChangeSendingDomain403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(body)}, nil
		case http.StatusNotFound:
			return oapi.ChangeSendingDomain404JSONResponse{NotFoundJSONResponse: oapi.NotFoundJSONResponse(body)}, nil
		case http.StatusUnprocessableEntity:
			return oapi.ChangeSendingDomain422JSONResponse{ValidationFailedJSONResponse: oapi.ValidationFailedJSONResponse(body)}, nil
		default:
			return nil, err
		}
	}
	return oapi.ChangeSendingDomain200JSONResponse(SendingDomainToAPI(d)), nil
}

// RemoveSendingDomain removes the sending domain.
func (h *Handler) RemoveSendingDomain(ctx context.Context, _ oapi.RemoveSendingDomainRequestObject) (oapi.RemoveSendingDomainResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	if err := h.service.RemoveSendingDomain(ctx, user, m); err != nil {
		switch status, body := problem(ctx, err); status {
		case http.StatusForbidden:
			return oapi.RemoveSendingDomain403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(body)}, nil
		case http.StatusNotFound:
			return oapi.RemoveSendingDomain404JSONResponse{NotFoundJSONResponse: oapi.NotFoundJSONResponse(body)}, nil
		default:
			return nil, err
		}
	}
	return oapi.RemoveSendingDomain204Response{}, nil
}

// SendingDomainToAPI is a domain as the API returns it.
func SendingDomainToAPI(d SendingDomain) oapi.SendingDomain {
	records := d.Records()
	out := oapi.SendingDomain{
		Id: openapi_types.UUID(d.ID), Domain: d.Domain, LocalPart: d.LocalPart, Address: d.Address(),
		Status: oapi.SendingDomainStatus(d.Status), Dmarc: d.DMARC, VerifiedAt: d.VerifiedAt,
		ExpiresAt: d.ExpiresAt, LastCheckedAt: d.LastCheckedAt, CreatedAt: d.CreatedAt, UpdatedAt: d.UpdatedAt,
		Records: make([]oapi.DnsRecord, len(records)),
	}
	if d.Failure != nil {
		out.Failure = ptr(oapi.SendingDomainFailure(*d.Failure))
	}
	if d.DkimStatus != nil {
		out.DkimStatus = ptr(oapi.SendingDomainDkimStatus(*d.DkimStatus))
	}
	if d.MailFromStatus != nil {
		out.MailFromStatus = ptr(oapi.SendingDomainMailFromStatus(*d.MailFromStatus))
	}
	for i, r := range records {
		out.Records[i] = oapi.DnsRecord{
			Purpose: oapi.DnsRecordPurpose(r.Purpose), Type: oapi.DnsRecordType(r.Type),
			Name: r.Name, Value: r.Value, Required: r.Required,
		}
	}
	return out
}
