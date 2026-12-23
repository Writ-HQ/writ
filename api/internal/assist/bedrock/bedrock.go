// Package bedrock is assist.Model on Amazon Bedrock's Converse API, with
// Claude models through Bedrock's Canada inference profiles (decision
// 0094). Those profiles answer from ca-central-1 or ca-west-1 only, and
// the client always calls ca-central-1, whatever AWS_REGION says.
//
// Requests and answers may hold personal data: this package never logs
// them.
package bedrock

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/bedrockruntime"
	"github.com/aws/aws-sdk-go-v2/service/bedrockruntime/document"
	"github.com/aws/aws-sdk-go-v2/service/bedrockruntime/types"

	"github.com/Writ-HQ/writ/api/internal/assist"
)

// Region is where every call goes.
const Region = "ca-central-1"

// Models are the Canada inference profiles for each size. Their only
// destinations are ca-central-1 and ca-west-1 (checked with
// GetInferenceProfile on 2026-12-21; decision 0094). Opus and Fable have
// no Canada profile and are not used.
var Models = map[assist.Size]string{
	assist.Fast:   "ca.anthropic.claude-haiku-5-5",
	assist.Strong: "ca.anthropic.claude-sonnet-5-5",
}

// NovaModels stand in for Models on a developer's machine while the AWS
// account may not use Claude (decision 0100): Amazon Nova Lite for both
// sizes, through its Canada profile, with the same two destinations. It is
// a smaller model, for trying the assistants out, never for real data.
var NovaModels = map[assist.Size]string{
	assist.Fast:   "ca.amazon.nova-lite-v1:0",
	assist.Strong: "ca.amazon.nova-lite-v1:0",
}

// Converser is the part of the Bedrock runtime client this package uses.
type Converser interface {
	Converse(ctx context.Context, in *bedrockruntime.ConverseInput, opts ...func(*bedrockruntime.Options)) (*bedrockruntime.ConverseOutput, error)
}

// Model is assist.Model on Bedrock.
type Model struct {
	Client Converser
	// IDs are the inference profile for each size; Models without any.
	IDs map[assist.Size]string
}

// New returns a Model calling Bedrock in Region with cfg's credentials.
func New(cfg aws.Config) *Model {
	cfg = cfg.Copy()
	cfg.Region = Region
	return &Model{Client: bedrockruntime.NewFromConfig(cfg)}
}

// Respond calls Converse once.
func (m *Model) Respond(ctx context.Context, req assist.Request) (assist.Response, error) {
	ids := m.IDs
	if ids == nil {
		ids = Models
	}
	modelID, ok := ids[req.Size]
	if !ok {
		return assist.Response{}, fmt.Errorf("bedrock: no model for size %q", req.Size)
	}
	in, err := converseInput(modelID, req)
	if err != nil {
		return assist.Response{}, err
	}
	out, err := m.Client.Converse(ctx, in)
	if err != nil {
		return assist.Response{}, classify(err)
	}
	return response(out)
}

func converseInput(modelID string, req assist.Request) (*bedrockruntime.ConverseInput, error) {
	in := &bedrockruntime.ConverseInput{ModelId: aws.String(modelID)}
	if req.System != "" {
		in.System = []types.SystemContentBlock{&types.SystemContentBlockMemberText{Value: req.System}}
	}
	if req.MaxTokens > 0 {
		// No model answers with more than this; a larger request is a bug.
		const most = 128_000
		if req.MaxTokens > most {
			return nil, fmt.Errorf("bedrock: %d tokens is more than any answer may have", req.MaxTokens)
		}
		in.InferenceConfig = &types.InferenceConfiguration{MaxTokens: aws.Int32(int32(req.MaxTokens))}
	}
	for _, msg := range req.Messages {
		role := types.ConversationRoleUser
		if msg.Role == assist.RoleAssistant {
			role = types.ConversationRoleAssistant
		}
		blocks := make([]types.ContentBlock, 0, len(msg.Parts))
		for _, p := range msg.Parts {
			switch {
			case p.ToolUse != nil:
				var input any = map[string]any{}
				if len(p.ToolUse.Input) > 0 {
					if err := json.Unmarshal(p.ToolUse.Input, &input); err != nil {
						return nil, fmt.Errorf("bedrock: a tool call's input is not JSON: %w", err)
					}
				}
				blocks = append(blocks, &types.ContentBlockMemberToolUse{Value: types.ToolUseBlock{
					ToolUseId: aws.String(p.ToolUse.ID), Name: aws.String(p.ToolUse.Name), Input: document.NewLazyDocument(input),
				}})
			case p.ToolResult != nil:
				status := types.ToolResultStatusSuccess
				if p.ToolResult.IsError {
					status = types.ToolResultStatusError
				}
				blocks = append(blocks, &types.ContentBlockMemberToolResult{Value: types.ToolResultBlock{
					ToolUseId: aws.String(p.ToolResult.ToolUseID), Status: status,
					Content: []types.ToolResultContentBlock{&types.ToolResultContentBlockMemberText{Value: p.ToolResult.Content}},
				}})
			case p.Text != "":
				blocks = append(blocks, &types.ContentBlockMemberText{Value: p.Text})
			}
		}
		in.Messages = append(in.Messages, types.Message{Role: role, Content: blocks})
	}
	if len(req.Tools) > 0 {
		cfg := &types.ToolConfiguration{}
		for _, t := range req.Tools {
			schema := t.InputSchema
			if schema == nil {
				schema = map[string]any{"type": "object", "properties": map[string]any{}}
			}
			cfg.Tools = append(cfg.Tools, &types.ToolMemberToolSpec{Value: types.ToolSpecification{
				Name: aws.String(t.Name), Description: aws.String(t.Description),
				InputSchema: &types.ToolInputSchemaMemberJson{Value: document.NewLazyDocument(schema)},
			}})
		}
		in.ToolConfig = cfg
	}
	return in, nil
}

func response(out *bedrockruntime.ConverseOutput) (assist.Response, error) {
	var resp assist.Response
	if out.Usage != nil {
		resp.Usage = assist.Usage{InputTokens: int64(aws.ToInt32(out.Usage.InputTokens)), OutputTokens: int64(aws.ToInt32(out.Usage.OutputTokens))}
	}
	switch out.StopReason {
	case types.StopReasonEndTurn, types.StopReasonStopSequence:
		resp.StopReason = assist.StopEndTurn
	case types.StopReasonToolUse:
		resp.StopReason = assist.StopToolUse
	case types.StopReasonMaxTokens, types.StopReasonModelContextWindowExceeded:
		resp.StopReason = assist.StopMaxTokens
	case types.StopReasonGuardrailIntervened, types.StopReasonContentFiltered:
		resp.StopReason = assist.StopRefused
	default:
		return resp, fmt.Errorf("bedrock: the model stopped with %q", out.StopReason)
	}
	msg, ok := out.Output.(*types.ConverseOutputMemberMessage)
	if !ok {
		return resp, errors.New("bedrock: the answer has no message")
	}
	for _, block := range msg.Value.Content {
		switch b := block.(type) {
		case *types.ContentBlockMemberText:
			resp.Parts = append(resp.Parts, assist.Part{Text: b.Value})
		case *types.ContentBlockMemberToolUse:
			input := json.RawMessage(`{}`)
			if b.Value.Input != nil {
				raw, err := b.Value.Input.MarshalSmithyDocument()
				if err != nil {
					return resp, fmt.Errorf("bedrock: reading a tool call's input: %w", err)
				}
				input = raw
			}
			resp.Parts = append(resp.Parts, assist.Part{ToolUse: &assist.ToolUse{
				ID: aws.ToString(b.Value.ToolUseId), Name: aws.ToString(b.Value.Name), Input: input,
			}})
		}
	}
	return resp, nil
}

// classify turns Bedrock's errors into assist's: throttling and quota may
// clear by themselves; a malformed or refused request will not. Others
// are returned as they are, which the job treats as temporary.
func classify(err error) error {
	var (
		throttled *types.ThrottlingException
		quota     *types.ServiceQuotaExceededException
		invalid   *types.ValidationException
		denied    *types.AccessDeniedException
		notFound  *types.ResourceNotFoundException
	)
	switch {
	case errors.As(err, &throttled), errors.As(err, &quota):
		return fmt.Errorf("%w: %w", assist.ErrThrottled, err)
	case errors.As(err, &invalid), errors.As(err, &denied), errors.As(err, &notFound):
		return fmt.Errorf("%w: %w", assist.ErrRejected, err)
	}
	return fmt.Errorf("bedrock: %w", err)
}
