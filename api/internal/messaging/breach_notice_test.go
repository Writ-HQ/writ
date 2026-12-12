package messaging

import (
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestBreachNotice(t *testing.T) {
	m := Mailer{From: "mail@example.test", WebURL: "https://app.example.test"}
	a := BreachNoticeArgs{TenantID: uuid.New(), BreachID: uuid.New()}
	sendID := uuid.New()
	e := m.breachNotice(a, "Example Food Bank", "owner@example.test", sendID)
	if e.To != "owner@example.test" || e.FromName != "Writ" || e.Unsubscribe != "" ||
		e.Subject != "A possible breach was reported in Writ · Une atteinte possible a été signalée dans Writ" {
		t.Errorf("notice = %+v", e)
	}
	for _, w := range []string{
		"Someone on the team reported a possible breach of personal information in Example Food Bank.",
		"Une personne de l’équipe a signalé une atteinte possible aux renseignements personnels dans Example Food Bank.",
		"https://app.example.test/en/app/settings/breaches/" + a.BreachID.String(),
		"https://app.example.test/fr/app/settings/breaches/" + a.BreachID.String(),
		"Sent by Writ to the owners of Example Food Bank.", "Envoyé par Writ aux propriétaires de Example Food Bank.",
	} {
		if !strings.Contains(e.Text, w) || !strings.Contains(e.HTML, w) {
			t.Errorf("the notice does not say %q", w)
		}
	}
	if e.Tags["tenant"] != a.TenantID.String() || e.Tags["automatic"] != "breach" || e.Tags["recipient"] != sendID.String() {
		t.Errorf("tags = %v", e.Tags)
	}
}
