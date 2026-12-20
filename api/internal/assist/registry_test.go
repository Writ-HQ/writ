package assist

import (
	"testing"

	"github.com/Writ-HQ/writ/api/internal/oapi"
)

// The assistants Go knows are exactly the spec's AssistantKind values,
// in the same order.
func TestAssistantsMatchTheSpec(t *testing.T) {
	want := []oapi.AssistantKind{oapi.ComplianceCheck, oapi.Intake, oapi.Briefing}
	if len(Assistants) != len(want) {
		t.Fatalf("%d assistants, the spec has %d", len(Assistants), len(want))
	}
	for i, d := range Assistants {
		if string(d.Kind) != string(want[i]) {
			t.Errorf("assistant %d is %q, the spec says %q", i, d.Kind, want[i])
		}
		if d.Read == "" || d.Act == "" {
			t.Errorf("%s has no permissions", d.Kind)
		}
	}
}

// No assistant is built in the groundwork; the first to be built changes
// this test.
func TestNoAssistantIsBuiltYet(t *testing.T) {
	for _, d := range Assistants {
		if d.Built {
			t.Errorf("%s is marked built", d.Kind)
		}
	}
}
