package bedrock

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/bedrockruntime"
	"github.com/aws/aws-sdk-go-v2/service/bedrockruntime/document"
	"github.com/aws/aws-sdk-go-v2/service/bedrockruntime/types"

	"github.com/Writ-HQ/writ/api/internal/assist"
)

type fakeClient struct {
	got *bedrockruntime.ConverseInput
	out *bedrockruntime.ConverseOutput
	err error
}

func (f *fakeClient) Converse(_ context.Context, in *bedrockruntime.ConverseInput, _ ...func(*bedrockruntime.Options)) (*bedrockruntime.ConverseOutput, error) {
	f.got = in
	return f.out, f.err
}

func TestRespondSendsTheConversationAndReadsToolCalls(t *testing.T) {
	client := &fakeClient{out: &bedrockruntime.ConverseOutput{
		StopReason: types.StopReasonToolUse,
		Usage:      &types.TokenUsage{InputTokens: aws.Int32(120), OutputTokens: aws.Int32(30)},
		Output: &types.ConverseOutputMemberMessage{Value: types.Message{Role: types.ConversationRoleAssistant, Content: []types.ContentBlock{
			&types.ContentBlockMemberText{Value: "Looking."},
			&types.ContentBlockMemberToolUse{Value: types.ToolUseBlock{
				ToolUseId: aws.String("t1"), Name: aws.String("find_person"),
				Input: document.NewLazyDocument(map[string]any{"email": "alex@example.test"}),
			}},
		}}},
	}}
	resp, err := (&Model{Client: client}).Respond(t.Context(), assist.Request{
		Size: assist.Strong, System: "Be brief.", MaxTokens: 500,
		Messages: []assist.Message{
			{Role: assist.RoleUser, Parts: []assist.Part{{Text: "Who wrote?"}}},
			{Role: assist.RoleAssistant, Parts: []assist.Part{{ToolUse: &assist.ToolUse{ID: "t0", Name: "find_person", Input: json.RawMessage(`{"email":"a@example.test"}`)}}}},
			{Role: assist.RoleUser, Parts: []assist.Part{{ToolResult: &assist.ToolResult{ToolUseID: "t0", Content: "none", IsError: true}}}},
		},
		Tools: []assist.ToolSpec{{Name: "find_person", Description: "Find a person.", InputSchema: map[string]any{"type": "object"}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	in := client.got
	if aws.ToString(in.ModelId) != Models[assist.Strong] || aws.ToInt32(in.InferenceConfig.MaxTokens) != 500 {
		t.Errorf("model %q, max tokens %v", aws.ToString(in.ModelId), in.InferenceConfig.MaxTokens)
	}
	if len(in.System) != 1 || len(in.Messages) != 3 || in.ToolConfig == nil || len(in.ToolConfig.Tools) != 1 {
		t.Fatalf("input: %d system, %d messages, tools %+v", len(in.System), len(in.Messages), in.ToolConfig)
	}
	result, ok := in.Messages[2].Content[0].(*types.ContentBlockMemberToolResult)
	if !ok || aws.ToString(result.Value.ToolUseId) != "t0" || result.Value.Status != types.ToolResultStatusError {
		t.Errorf("tool result sent as %#v", in.Messages[2].Content[0])
	}
	if resp.StopReason != assist.StopToolUse || resp.Usage != (assist.Usage{InputTokens: 120, OutputTokens: 30}) || resp.Text() != "Looking." {
		t.Errorf("response = %+v", resp)
	}
	use := resp.Parts[1].ToolUse
	if use == nil || use.ID != "t1" || use.Name != "find_person" || string(use.Input) != `{"email":"alex@example.test"}` {
		t.Errorf("tool use = %+v", use)
	}
}

func TestModelsStayInCanada(t *testing.T) {
	for size, id := range Models {
		if id[:3] != "ca." {
			t.Errorf("%s uses %q, which is not a Canada profile", size, id)
		}
	}
	if Region != "ca-central-1" {
		t.Errorf("Region = %q", Region)
	}
}

func TestRespondClassifiesErrors(t *testing.T) {
	for _, tt := range []struct {
		err  error
		want error
	}{
		{&types.ThrottlingException{}, assist.ErrThrottled},
		{&types.AccessDeniedException{}, assist.ErrRejected},
		{&types.ValidationException{}, assist.ErrRejected},
	} {
		_, err := (&Model{Client: &fakeClient{err: tt.err}}).Respond(t.Context(), assist.Request{Size: assist.Fast})
		if !errors.Is(err, tt.want) {
			t.Errorf("%T: err = %v, want %v", tt.err, err, tt.want)
		}
	}
}

// Every profile Writ may call stays in Canada.
func TestModelsAreCanadian(t *testing.T) {
	for _, ids := range []map[assist.Size]string{Models, NovaModels} {
		for size, id := range ids {
			if !strings.HasPrefix(id, "ca.") {
				t.Errorf("%s uses %s, which may leave Canada", size, id)
			}
		}
	}
}

func TestRespondUsesTheModelsGiven(t *testing.T) {
	client := &fakeClient{err: errors.New("stop here")}
	_, _ = (&Model{Client: client, IDs: NovaModels}).Respond(t.Context(), assist.Request{Size: assist.Strong})
	if id := aws.ToString(client.got.ModelId); id != "ca.amazon.nova-lite-v1:0" {
		t.Errorf("called %q", id)
	}
}

func TestSetup(t *testing.T) {
	m, monthly, err := Setup(t.Context(), Settings{Dir: t.TempDir(), MonthlyTokens: "5000"})
	if err != nil || Mode(m) != "stand-in" || monthly != 5000 {
		t.Errorf("stand-in: %v %d %v", Mode(m), monthly, err)
	}
	m, monthly, err = Setup(t.Context(), Settings{})
	if err != nil || m != nil || monthly != assist.DefaultMonthlyTokens {
		t.Errorf("off: %v %d %v", m, monthly, err)
	}
	m, _, err = Setup(t.Context(), Settings{Model: "bedrock-nova", Environment: "local"})
	if nova, ok := m.(*Model); err != nil || !ok || nova.IDs[assist.Strong] != NovaModels[assist.Strong] {
		t.Errorf("bedrock-nova locally: %+v %v", m, err)
	}
	for _, s := range []Settings{{Model: "bedrock-nova", Environment: "staging"}, {Model: "bedrock-nova"}, {Model: "bedrock", Dir: "/tmp/x"}, {Model: "openai"}, {MonthlyTokens: "0"}, {MonthlyTokens: "lots"}} {
		if _, _, err := Setup(t.Context(), s); err == nil {
			t.Errorf("%+v was accepted", s)
		}
	}
}
