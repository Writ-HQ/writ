package errreport

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestCapturePanic(t *testing.T) {
	c := CapturePanic("cannot email "+email, "")
	if c.Level != LevelPanic || c.Type != "string" || c.Summary != "" {
		t.Errorf("captured = %+v, want the type only", c)
	}
	trace := "github.com/Writ-HQ/writ/api/internal/messaging.(*SendWorker).Work\n\t/src/internal/messaging/send.go:42\n" +
		"github.com/riverqueue/river.(*wrapperWorkUnit).Work\n\t/go/river/work_unit.go:10\n"
	c = CapturePanic(errors.New("x"), trace)
	if len(c.Frames) != 2 || c.Frames[1].Line != 42 || !strings.HasSuffix(c.Frames[1].Function, "Work") {
		t.Errorf("frames = %+v, want River's two, outermost first", c.Frames)
	}
}

type counting struct {
	errors, panics int
	flushed        bool
}

func (c *counting) Error(context.Context, error, Tags)       { c.errors++ }
func (c *counting) Panic(context.Context, any, string, Tags) { c.panics++ }
func (c *counting) Flush(time.Duration) bool                 { return c.flushed }

func TestMulti(t *testing.T) {
	a, b := &counting{flushed: true}, &counting{flushed: true}
	m := Multi(a, b)
	m.Error(t.Context(), errors.New("x"), Tags{})
	m.Panic(t.Context(), "x", "", Tags{})
	if a.errors != 1 || b.errors != 1 || a.panics != 1 || b.panics != 1 {
		t.Errorf("a = %+v, b = %+v, want one of each", a, b)
	}
	if !m.Flush(time.Second) {
		t.Error("Flush = false, want true when both are")
	}
	b.flushed = false
	if m.Flush(time.Second) {
		t.Error("Flush = true, want false when one is not")
	}
}

func TestIsUUID(t *testing.T) {
	if !IsUUID(tenantUUID) || IsUUID("not-a-uuid") || IsUUID("") || IsUUID(email) {
		t.Error("IsUUID is wrong")
	}
}
