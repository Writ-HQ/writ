package assist

import (
	"testing"

	"github.com/Writ-HQ/writ/api/internal/oapi"
)

// The assistants Go knows are exactly the spec's AssistantKind values,
// in the same order.
func TestAssistantsMatchTheSpec(t *testing.T) {
	want := []oapi.AssistantKind{oapi.AssistantKindComplianceCheck, oapi.AssistantKindIntake, oapi.AssistantKindBriefing, oapi.AssistantKindCaseAgent, oapi.AssistantKindAsk}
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

// The assistants built so far; each new one changes this test.
func TestBuiltAssistants(t *testing.T) {
	var built []Kind
	for _, d := range Assistants {
		if d.Built {
			built = append(built, d.Kind)
		}
	}
	if len(built) != 5 || built[0] != ComplianceCheck || built[1] != Intake || built[2] != Briefing || built[3] != CaseAgentKind || built[4] != Ask {
		t.Errorf("built = %v", built)
	}
}
