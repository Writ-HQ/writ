// Package assist is the assist module (decision 0094): AI assistants that
// do several steps of work through Writ's own services and stop at a
// suggestion a person approves or dismisses.
//
// The model sits behind Model, as SES and Meta sit behind their own
// interfaces: Bedrock (package assist/bedrock) in deployed environments,
// StandIn in development and tests. Only the worker calls a model.
//
// Prompts, answers, tool inputs and suggestions may hold personal data:
// never log them. Log ids, sizes, counts and stop reasons only.
package assist

import (
	"context"
	"encoding/json"
	"errors"
)

// Size is which model a call needs. Fast is cheap and quick, for
// sorting, matching and short summaries; Strong writes what people read
// and checks what goes out (decision 0094).
type Size string

// The two sizes.
const (
	Fast   Size = "fast"
	Strong Size = "strong"
)

// Role is who said a message in a conversation with the model.
type Role string

// The two roles.
const (
	RoleUser      Role = "user"
	RoleAssistant Role = "assistant"
)

// StopReason is why the model stopped.
type StopReason string

const (
	// StopEndTurn means the model finished its answer.
	StopEndTurn StopReason = "end_turn"
	// StopToolUse means the model asked for one or more tools.
	StopToolUse StopReason = "tool_use"
	// StopMaxTokens means the answer reached Request.MaxTokens.
	StopMaxTokens StopReason = "max_tokens"
	// StopRefused means the model or the provider's filter declined.
	StopRefused StopReason = "refused"
)

// Request is one call to a model.
type Request struct {
	Size      Size
	System    string
	Messages  []Message
	Tools     []ToolSpec
	MaxTokens int
}

// Message is one turn of the conversation.
type Message struct {
	Role  Role
	Parts []Part
}

// Part is one piece of a message: text, a tool call the model made, or
// the result Writ sends back for one. Exactly one field is set.
type Part struct {
	Text       string
	ToolUse    *ToolUse
	ToolResult *ToolResult
}

// ToolUse is the model asking Writ to run a tool.
type ToolUse struct {
	ID    string
	Name  string
	Input json.RawMessage
}

// ToolResult is what a tool returned, for the ToolUse with the same ID.
type ToolResult struct {
	ToolUseID string
	Content   string
	IsError   bool
}

// ToolSpec describes a tool to the model. InputSchema is a JSON Schema
// object.
type ToolSpec struct {
	Name        string
	Description string
	InputSchema map[string]any
}

// Usage is the tokens one call used.
type Usage struct {
	InputTokens  int64
	OutputTokens int64
}

// Response is the model's answer to one Request.
type Response struct {
	Parts      []Part
	StopReason StopReason
	Usage      Usage
}

// Text is the response's text parts joined.
func (r Response) Text() string {
	var out []byte
	for _, p := range r.Parts {
		if p.Text != "" {
			if len(out) > 0 {
				out = append(out, '\n')
			}
			out = append(out, p.Text...)
		}
	}
	return string(out)
}

// Model answers requests. Implementations return ErrThrottled when the
// provider asks Writ to slow down (the job may retry later) and
// ErrRejected for a request the provider will never take; any other error
// may be temporary.
type Model interface {
	Respond(ctx context.Context, req Request) (Response, error)
}

var (
	// ErrThrottled means the provider asked Writ to slow down.
	ErrThrottled = errors.New("assist: the model provider is throttling requests")
	// ErrRejected means the provider refused the request for good, such as
	// one that is too long or malformed.
	ErrRejected = errors.New("assist: the model provider rejected the request")
	// ErrOverBudget means the workspace has used its tokens for the month.
	ErrOverBudget = errors.New("assist: the workspace has used its AI allowance for this month")
)
