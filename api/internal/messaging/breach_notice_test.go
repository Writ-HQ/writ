package messaging

import (
	"testing"

	"github.com/google/uuid"
)

func TestBreachNotice(t *testing.T) {
	m := Mailer{From: "mail@example.test", WebURL: "https://app.example.test"}
	a := BreachNoticeArgs{TenantID: uuid.New(), BreachID: uuid.New()}
	sendID := uuid.New()
	e := m.breachNotice(a, "Example Food Bank", "en", "owner@example.test", sendID)
	if e.To != "owner@example.test" || e.FromName != "Writ" || e.Unsubscribe != "" ||
		e.Subject != "A possible breach was reported in Writ" {
		t.Errorf("notice = %+v", e)
	}
	saysOnly(t, e, []string{
		"Someone on the team reported a possible breach of personal information in Example Food Bank.",
		"https://app.example.test/en/app/settings/breaches/" + a.BreachID.String(),
		"Sent by Writ to the owners of Example Food Bank.",
	}, []string{"/fr/", "Envoyé par Writ"})
	fr := m.breachNotice(a, "Example Food Bank", "fr", "owner@example.test", sendID)
	if fr.Subject != "Une atteinte possible a été signalée dans Writ" {
		t.Errorf("subject = %q", fr.Subject)
	}
	saysOnly(t, fr, []string{
		"Une personne de l’équipe a signalé une atteinte possible aux renseignements personnels dans Example Food Bank.",
		"https://app.example.test/fr/app/settings/breaches/" + a.BreachID.String(),
		"Envoyé par Writ aux propriétaires de Example Food Bank.",
	}, []string{"/en/", "Sent by Writ"})
	if e.Tags["tenant"] != a.TenantID.String() || e.Tags["automatic"] != "breach" || e.Tags["recipient"] != sendID.String() {
		t.Errorf("tags = %v", e.Tags)
	}
}
