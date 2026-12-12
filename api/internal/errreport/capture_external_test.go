package errreport_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Writ-HQ/writ/api/internal/errreport"
)

// What Writ's own error tracking keeps (decision 0080) is what the error
// tracker is sent: the type, the safe summary and the stack, never the
// error's text. These run outside package errreport, whose own frames are
// dropped.
func TestCaptureErrorKeepsNoText(t *testing.T) {
	const email, name = "jane.doe@example.ca", "Jane Doe"
	pgErr := &pgconn.PgError{Code: "23505", Message: "duplicate key value", Detail: "Key (email)=(" + email + ") already exists."}
	c := errreport.CaptureError(fmt.Errorf("saving %s for %s: %w", email, name, pgErr))
	if c.Level != errreport.LevelError || c.Type != "*pgconn.PgError" || c.Summary != "SQLSTATE 23505" {
		t.Errorf("captured = %+v", c)
	}
	encoded, err := json.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{email, name, "duplicate key"} {
		if strings.Contains(string(encoded), s) {
			t.Errorf("captured holds %q: %s", s, encoded)
		}
	}
	if len(c.Frames) == 0 {
		t.Fatal("no stack")
	}
	for _, f := range c.Frames {
		if strings.HasPrefix(f.Function, "github.com/Writ-HQ/writ/api/internal/errreport.") {
			t.Errorf("errreport's own frame kept: %+v", f)
		}
	}
	if last := c.Frames[len(c.Frames)-1]; !strings.Contains(last.Function, "TestCaptureErrorKeepsNoText") || last.Line == 0 || !last.InApp {
		t.Errorf("innermost frame = %+v, want this test, as Writ's own code", last)
	}
}

func TestCaptureKeepsTheInnermostFrames(t *testing.T) {
	var c errreport.Captured
	var deep func(n int)
	deep = func(n int) {
		if n == 0 {
			c = errreport.CaptureError(errors.New("deep"))
			return
		}
		deep(n - 1)
	}
	deep(70)
	if len(c.Frames) != 50 {
		t.Errorf("%d frames, want 50", len(c.Frames))
	}
}
