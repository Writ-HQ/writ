package errreport

import (
	"context"
	"path"
	"strings"
	"time"

	"github.com/getsentry/sentry-go"
)

// Frame is one line of a stack: a function and where it is. Never a
// variable's value.
type Frame struct {
	Function string `json:"function"`
	File     string `json:"file"`
	Line     int    `json:"line"`
	// InApp is Writ's own code, not the standard library's or a
	// dependency's.
	InApp bool `json:"in_app,omitempty"`
}

// Levels of a captured report.
const (
	LevelError = "error"
	LevelPanic = "panic"
)

// maxFrames is the most frames kept of a stack: the innermost.
const maxFrames = 50

// Captured is all that may be kept of an error or a panic, the same as
// the error tracker is sent: its level, type, safe summary and stack,
// outermost first.
type Captured struct {
	Level   string
	Type    string
	Summary string
	Frames  []Frame
}

// CaptureError is what may be kept of err.
func CaptureError(err error) Captured {
	stack := sentry.ExtractStacktrace(err)
	if stack == nil {
		stack = sentry.NewStacktrace()
	}
	return Captured{Level: LevelError, Type: typeName(rootCause(err)), Summary: errorSummary(err), Frames: frames(stack)}
}

// CapturePanic is what may be kept of a recovered panic. trace is as
// Reporter.Panic takes it.
func CapturePanic(value any, trace string) Captured {
	stack := parseTrace(trace)
	if stack == nil {
		stack = sentry.NewStacktrace()
	}
	return Captured{Level: LevelPanic, Type: typeName(value), Summary: panicSummary(value), Frames: frames(stack)}
}

// thisPackage is errreport's own import path: its frames say nothing
// about where an error happened.
const thisPackage = "github.com/Writ-HQ/writ/api/internal/errreport"

func frames(stack *sentry.Stacktrace) []Frame {
	var out []Frame
	for _, f := range stack.Frames {
		if f.Module == thisPackage || strings.HasPrefix(f.Module, thisPackage+".") {
			continue
		}
		function := f.Function
		if f.Module != "" {
			function = f.Module + "." + f.Function
		}
		file := f.Filename
		if file == "" {
			file = path.Base(f.AbsPath)
		}
		out = append(out, Frame{Function: function, File: file, Line: f.Lineno, InApp: f.InApp})
	}
	if len(out) > maxFrames {
		out = out[len(out)-maxFrames:]
	}
	return out
}

// Multi reports to each of reporters.
func Multi(reporters ...Reporter) Reporter {
	return multi(reporters)
}

type multi []Reporter

func (m multi) Error(ctx context.Context, err error, tags Tags) {
	for _, r := range m {
		r.Error(ctx, err, tags)
	}
}

func (m multi) Panic(ctx context.Context, value any, trace string, tags Tags) {
	for _, r := range m {
		r.Panic(ctx, value, trace, tags)
	}
}

// Flush flushes each, sharing the time out, and says whether all were.
func (m multi) Flush(timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	ok := true
	for _, r := range m {
		ok = r.Flush(max(time.Until(deadline), 0)) && ok
	}
	return ok
}

// IsUUID reports whether s is a UUID as Writ writes them.
func IsUUID(s string) bool { return isUUID(s) }
