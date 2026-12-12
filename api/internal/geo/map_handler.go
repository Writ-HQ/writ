package geo

import (
	"context"
	"net/http"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/Writ-HQ/writ/api/internal/apierror"
	"github.com/Writ-HQ/writ/api/internal/cases"
	"github.com/Writ-HQ/writ/api/internal/contacts"
	"github.com/Writ-HQ/writ/api/internal/oapi"
)

// GetMapCells returns the people, or the people with open cases, in a
// part of the map.
func (h *Handler) GetMapCells(ctx context.Context, req oapi.GetMapCellsRequestObject) (oapi.GetMapCellsResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	b := req.Body
	q := MapQuery{Box: contacts.Box{West: b.West, South: b.South, East: b.East, North: b.North}, Zoom: b.Zoom, Layer: string(b.Layer)}
	if q.Layer == LayerPeople {
		if q.People, err = contacts.ListFilterFromAPI(b.People); err != nil {
			return mapCellsProblem(ctx, err)
		}
	}
	if c := b.Cases; c != nil && q.Layer == LayerCases {
		if c.Status != nil {
			q.Cases.Status = cases.Status(*c.Status)
		}
		if c.TopicId != nil {
			id := uuid.UUID(*c.TopicId)
			q.Cases.TopicID = &id
		}
		if c.AssigneeId != nil {
			id := uuid.UUID(*c.AssigneeId)
			q.Cases.AssigneeID = &id
		}
	}
	res, err := h.service.Map(ctx, user, m, q)
	if err != nil {
		return mapCellsProblem(ctx, err)
	}
	out := oapi.GetMapCells200JSONResponse{
		Grid: res.Grid, Truncated: res.Truncated,
		Cells: make([]oapi.MapCell, len(res.Cells)), Households: make([]oapi.MapHousehold, len(res.Households)),
	}
	for i, c := range res.Cells {
		out.Cells[i] = oapi.MapCell{Lon: c.Lon, Lat: c.Lat, Households: c.Households, People: c.People}
	}
	for i, hh := range res.Households {
		people := make([]oapi.MapPerson, len(hh.People))
		for j, p := range hh.People {
			people[j] = oapi.MapPerson{Id: openapi_types.UUID(p.ID), Name: joinName(p.FirstName, p.LastName)}
		}
		out.Households[i] = oapi.MapHousehold{Id: openapi_types.UUID(hh.ID), Lon: hh.Lon, Lat: hh.Lat, People: people}
	}
	return out, nil
}

func mapCellsProblem(ctx context.Context, err error) (oapi.GetMapCellsResponseObject, error) {
	switch status, body := problem(ctx, err); status {
	case http.StatusForbidden:
		return oapi.GetMapCells403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(body)}, nil
	case http.StatusNotFound:
		return oapi.GetMapCells404JSONResponse{NotFoundJSONResponse: oapi.NotFoundJSONResponse(body)}, nil
	case http.StatusUnprocessableEntity:
		return oapi.GetMapCells422JSONResponse{ValidationFailedJSONResponse: oapi.ValidationFailedJSONResponse(body)}, nil
	}
	return nil, err
}

func joinName(first, last string) string {
	switch {
	case first == "":
		return last
	case last == "":
		return first
	}
	return first + " " + last
}

// GetDistrictShape returns a riding's outline.
func (h *Handler) GetDistrictShape(ctx context.Context, req oapi.GetDistrictShapeRequestObject) (oapi.GetDistrictShapeResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	shape, err := h.service.DistrictShape(ctx, user, m, uuid.UUID(req.DistrictId), req.Params.Zoom)
	if err != nil {
		switch status, body := problem(ctx, err); status {
		case http.StatusForbidden:
			return oapi.GetDistrictShape403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(body)}, nil
		case http.StatusNotFound:
			return oapi.GetDistrictShape404JSONResponse{NotFoundJSONResponse: oapi.NotFoundJSONResponse(body)}, nil
		case http.StatusUnprocessableEntity:
			body.Code = apierror.BadRequest
			return oapi.GetDistrictShape400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(body)}, nil
		}
		return nil, err
	}
	return oapi.GetDistrictShape200JSONResponse{Id: openapi_types.UUID(shape.ID), Type: oapi.ShapeMultiPolygon, Coordinates: shape.Coordinates}, nil
}

// GetDistrictAt returns the riding of a set at a point on the map.
func (h *Handler) GetDistrictAt(ctx context.Context, req oapi.GetDistrictAtRequestObject) (oapi.GetDistrictAtResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	d, err := h.service.DistrictAt(ctx, user, m, uuid.UUID(req.SetId), req.Params.Lon, req.Params.Lat)
	if err != nil {
		switch status, body := problem(ctx, err); status {
		case http.StatusForbidden:
			return oapi.GetDistrictAt403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(body)}, nil
		case http.StatusNotFound:
			return oapi.GetDistrictAt404JSONResponse{NotFoundJSONResponse: oapi.NotFoundJSONResponse(body)}, nil
		case http.StatusUnprocessableEntity:
			body.Code = apierror.BadRequest
			return oapi.GetDistrictAt400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(body)}, nil
		}
		return nil, err
	}
	return oapi.GetDistrictAt200JSONResponse{Id: openapi_types.UUID(d.ID), SetId: openapi_types.UUID(d.SetID), Code: d.Code, NameEn: d.NameEN, NameFr: d.NameFR}, nil
}
