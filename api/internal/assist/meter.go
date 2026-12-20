package assist

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/assist/assistdb"
	"github.com/Writ-HQ/writ/api/internal/database"
)

// Metered is a Model for one workspace that keeps to its monthly
// allowance: before each call it checks the tokens used since the first
// of the month (UTC), and after each it adds what the call used. A
// workspace over its allowance gets ErrOverBudget and no call is made.
// The counts are ids and numbers only.
type Metered struct {
	Model    Model
	DB       database.Beginner
	TenantID uuid.UUID
	// Monthly is the allowance in tokens, input and output together.
	Monthly int64
	Now     func() time.Time
}

// Respond checks the allowance, calls the model and records the usage.
func (m Metered) Respond(ctx context.Context, req Request) (Response, error) {
	now := time.Now
	if m.Now != nil {
		now = m.Now
	}
	t := now().UTC()
	month := time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, time.UTC)
	var used int64
	err := database.WithSystem(ctx, m.DB, m.TenantID, func(tx pgx.Tx) error {
		var err error
		used, err = assistdb.New(tx).TokensSince(ctx, month)
		return err
	})
	if err != nil {
		return Response{}, err
	}
	if m.Monthly > 0 && used >= m.Monthly {
		return Response{}, ErrOverBudget
	}
	resp, callErr := m.Model.Respond(ctx, req)
	if resp.Usage != (Usage{}) {
		day := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
		err := database.WithSystem(ctx, m.DB, m.TenantID, func(tx pgx.Tx) error {
			return assistdb.New(tx).AddUsage(ctx, assistdb.AddUsageParams{
				Day: day, Size: string(req.Size), InputTokens: resp.Usage.InputTokens, OutputTokens: resp.Usage.OutputTokens,
			})
		})
		if err != nil && callErr == nil {
			return resp, err
		}
	}
	return resp, callErr
}
