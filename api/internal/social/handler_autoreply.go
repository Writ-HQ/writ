package social

import (
	"context"
	"fmt"
	"net/http"
	"regexp"
	"strconv"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/Writ-HQ/writ/api/internal/oapi"
)

// GetAutoReplies returns an account's auto-replies (decision 0041).
func (h *Handler) GetAutoReplies(ctx context.Context, req oapi.GetAutoRepliesRequestObject) (oapi.GetAutoRepliesResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	got, err := h.service.GetAutoReplies(ctx, user, m, uuid.UUID(req.AccountId))
	if err != nil {
		switch status, body := problem(ctx, err); status {
		case http.StatusForbidden:
			return oapi.GetAutoReplies403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(body)}, nil
		case http.StatusNotFound:
			return oapi.GetAutoReplies404JSONResponse{NotFoundJSONResponse: oapi.NotFoundJSONResponse(body)}, nil
		default:
			return nil, err
		}
	}
	return oapi.GetAutoReplies200JSONResponse(toAPIAutoReplies(got)), nil
}

// SetAutoReplies replaces an account's auto-replies.
func (h *Handler) SetAutoReplies(ctx context.Context, req oapi.SetAutoRepliesRequestObject) (oapi.SetAutoRepliesResponseObject, error) {
	user, m, err := userAndMembership(ctx)
	if err != nil {
		return nil, err
	}
	if req.Body == nil {
		return oapi.SetAutoReplies400JSONResponse{BadRequestJSONResponse: oapi.BadRequestJSONResponse(invalidParam(ctx, "body"))}, nil
	}
	b := req.Body
	a := AutoReplies{
		AccountID: uuid.UUID(req.AccountId), InstantOn: b.InstantOn, Instant: Texts{EN: b.Instant.En, FR: b.Instant.Fr},
		AwayOn: b.AwayOn, Away: Texts{EN: b.Away.En, FR: b.Away.Fr}, Days: b.Hours.Days,
	}
	var bad error
	if a.Opens, bad = parseClock("hours.opens", b.Hours.Opens); bad == nil {
		a.Closes, bad = parseClock("hours.closes", b.Hours.Closes)
	}
	var got AutoReplies
	if bad == nil {
		got, err = h.service.SetAutoReplies(ctx, user, m, a)
	} else {
		err = bad
	}
	if err != nil {
		switch status, body := problem(ctx, err); status {
		case http.StatusForbidden:
			return oapi.SetAutoReplies403JSONResponse{ForbiddenJSONResponse: oapi.ForbiddenJSONResponse(body)}, nil
		case http.StatusNotFound:
			return oapi.SetAutoReplies404JSONResponse{NotFoundJSONResponse: oapi.NotFoundJSONResponse(body)}, nil
		case http.StatusUnprocessableEntity:
			return oapi.SetAutoReplies422JSONResponse{ValidationFailedJSONResponse: oapi.ValidationFailedJSONResponse(body)}, nil
		default:
			return nil, err
		}
	}
	return oapi.SetAutoReplies200JSONResponse(toAPIAutoReplies(got)), nil
}

var clockPattern = regexp.MustCompile(`^([01][0-9]|2[0-3]):([0-5][0-9])$`)

// parseClock reads HH:MM as minutes after midnight.
func parseClock(field, s string) (int, error) {
	m := clockPattern.FindStringSubmatch(s)
	if m == nil {
		return 0, invalid(field, field+" must be a time as HH:MM.")
	}
	h, _ := strconv.Atoi(m[1])
	mm, _ := strconv.Atoi(m[2])
	return h*60 + mm, nil
}

func formatClock(minute int) string {
	return fmt.Sprintf("%02d:%02d", minute/60, minute%60)
}

func toAPIAutoReplies(a AutoReplies) oapi.AutoReplies {
	days := a.Days
	if days == nil {
		days = []int{}
	}
	out := oapi.AutoReplies{
		AccountId: openapi_types.UUID(a.AccountID), InstantOn: a.InstantOn,
		Instant: oapi.AutoReplyTexts{En: a.Instant.EN, Fr: a.Instant.FR}, AwayOn: a.AwayOn,
		Away:  oapi.AutoReplyTexts{En: a.Away.EN, Fr: a.Away.FR},
		Hours: oapi.OfficeHours{Days: days, Opens: formatClock(a.Opens), Closes: formatClock(a.Closes)},
	}
	if a.UpdatedBy != nil {
		out.UpdatedBy = &oapi.Teammate{Id: openapi_types.UUID(a.UpdatedBy.ID), DisplayName: a.UpdatedBy.DisplayName}
	}
	if a.UpdatedAt != nil {
		at := a.UpdatedAt.UTC()
		out.UpdatedAt = &at
	}
	return out
}
