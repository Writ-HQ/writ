package bedrock

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/aws/aws-sdk-go-v2/config"

	"github.com/Writ-HQ/writ/api/internal/assist"
)

// Settings are the worker's AI settings, as the environment gives them.
type Settings struct {
	// Model is ASSIST_MODEL: "bedrock", "bedrock-nova" (local only) or
	// empty.
	Model string
	// Environment is ENVIRONMENT: bedrock-nova works only in "local".
	Environment string
	// Dir is ASSIST_DIR: the stand-in's folder, or empty.
	Dir string
	// MonthlyTokens is ASSIST_MONTHLY_TOKENS, or empty for the default.
	MonthlyTokens string
}

// Setup returns the model the settings ask for, nil for none, and each
// workspace's monthly allowance. Bedrock's credentials come from the
// standard AWS chain (the task role in ECS); Writ keeps no AWS keys.
func Setup(ctx context.Context, s Settings) (assist.Model, int64, error) {
	monthly := int64(assist.DefaultMonthlyTokens)
	if v := strings.TrimSpace(s.MonthlyTokens); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n < 1 {
			return nil, 0, errors.New("ASSIST_MONTHLY_TOKENS: must be a whole number of tokens, 1 or more")
		}
		monthly = n
	}
	switch model, dir := strings.TrimSpace(s.Model), strings.TrimSpace(s.Dir); {
	case model != "" && dir != "":
		return nil, 0, errors.New("ASSIST_MODEL and ASSIST_DIR: set one, not both (Bedrock or the stand-in)")
	case model == "bedrock-nova" && s.Environment != "local":
		return nil, 0, errors.New("ASSIST_MODEL: bedrock-nova is for trying the assistants out on a developer's machine (ENVIRONMENT=local)")
	case model == "bedrock", model == "bedrock-nova":
		cfg, err := config.LoadDefaultConfig(ctx, config.WithRegion(Region))
		if err != nil {
			return nil, 0, fmt.Errorf("bedrock: loading the AWS configuration: %w", err)
		}
		m := New(cfg)
		if model == "bedrock-nova" {
			m.IDs = NovaModels
		}
		return m, monthly, nil
	case model != "":
		return nil, 0, fmt.Errorf("ASSIST_MODEL: %q is not a model Writ knows (bedrock, or bedrock-nova locally)", model)
	case dir != "":
		return assist.NewStandIn(dir), monthly, nil
	}
	return nil, monthly, nil
}

// Mode names the model for the startup log: bedrock, stand-in or off.
func Mode(m assist.Model) string {
	switch m.(type) {
	case *Model:
		return "bedrock"
	case *assist.StandIn:
		return "stand-in"
	case nil:
		return "off"
	}
	return "other"
}
