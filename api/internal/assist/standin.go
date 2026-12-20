package assist

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/google/uuid"
)

// StandInAnswer is what StandIn says when it has nothing scripted.
const StandInAnswer = "Stand-in answer: this server has no AI model (ASSIST_DIR)."

// StandIn is the model for development and tests: it answers from a
// script, or with StandInAnswer, and never leaves the machine. With Dir
// set, it writes each request and answer to a file there for a developer
// to read, as messaging.FileSender does for email. Those files may hold
// personal data from a local database; Dir is for development only.
type StandIn struct {
	Dir string

	mu     sync.Mutex
	script []Response
	calls  []Request
}

// NewStandIn returns a StandIn that writes to dir, or nowhere if dir is
// empty.
func NewStandIn(dir string) *StandIn {
	return &StandIn{Dir: dir}
}

// Script queues answers, given in order, one per call.
func (s *StandIn) Script(answers ...Response) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.script = append(s.script, answers...)
}

// Calls returns the requests answered so far.
func (s *StandIn) Calls() []Request {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Request(nil), s.calls...)
}

// Respond answers with the next scripted answer, or StandInAnswer.
func (s *StandIn) Respond(ctx context.Context, req Request) (Response, error) {
	if err := ctx.Err(); err != nil {
		return Response{}, err
	}
	s.mu.Lock()
	s.calls = append(s.calls, req)
	var resp Response
	if len(s.script) > 0 {
		resp, s.script = s.script[0], s.script[1:]
	} else {
		resp = Response{Parts: []Part{{Text: StandInAnswer}}, StopReason: StopEndTurn}
	}
	s.mu.Unlock()
	if resp.Usage == (Usage{}) {
		resp.Usage = Usage{InputTokens: int64(estimateTokens(req)), OutputTokens: int64(len(resp.Text())/4 + 1)}
	}
	if s.Dir != "" {
		if err := s.write(req, resp); err != nil {
			return Response{}, err
		}
	}
	return resp, nil
}

func (s *StandIn) write(req Request, resp Response) error {
	if err := os.MkdirAll(s.Dir, 0o700); err != nil {
		return fmt.Errorf("assist: making ASSIST_DIR: %w", err)
	}
	b, err := json.MarshalIndent(map[string]any{"request": req, "response": resp}, "", "  ")
	if err != nil {
		return fmt.Errorf("assist: encoding a stand-in call: %w", err)
	}
	name := time.Now().UTC().Format("20060102T150405Z") + "-" + uuid.NewString() + ".json"
	if err := os.WriteFile(filepath.Join(s.Dir, name), b, 0o600); err != nil {
		return fmt.Errorf("assist: writing a stand-in call: %w", err)
	}
	return nil
}

// estimateTokens is a rough count, about four characters a token, for
// the stand-in's usage.
func estimateTokens(req Request) int {
	n := len(req.System)
	for _, m := range req.Messages {
		for _, p := range m.Parts {
			n += len(p.Text)
			if p.ToolUse != nil {
				n += len(p.ToolUse.Input)
			}
			if p.ToolResult != nil {
				n += len(p.ToolResult.Content)
			}
		}
	}
	return n/4 + 1
}
