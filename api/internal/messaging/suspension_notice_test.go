package messaging

import (
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestSuspensionNotice(t *testing.T) {
	m := Mailer{From: "mail@example.test", WebURL: "https://app.example.test"}
	for _, c := range []struct {
		suspended bool
		subject   string
		says      []string
	}{
		{true, "Writ has suspended your workspace · Writ a suspendu votre espace de travail", []string{
			"Writ has suspended Example Food Bank.", "Writ a suspendu Example Food Bank.",
		}},
		{false, "Your workspace works again · Votre espace de travail fonctionne de nouveau", []string{
			"Writ has lifted the suspension of Example Food Bank.", "Writ a levé la suspension de Example Food Bank.",
		}},
	} {
		a := SuspensionNoticeArgs{TenantID: uuid.New(), Change: uuid.New(), Suspended: c.suspended}
		sendID := uuid.New()
		e := m.suspensionNotice(a, "Example Food Bank", "owner@example.test", sendID)
		if e.To != "owner@example.test" || e.FromName != "Writ" || e.Unsubscribe != "" || e.Subject != c.subject {
			t.Errorf("notice = %+v", e)
		}
		for _, w := range append(c.says,
			"https://app.example.test/en/app", "https://app.example.test/fr/app",
			"Sent by Writ to the owners of Example Food Bank.", "Envoyé par Writ aux propriétaires de Example Food Bank.",
		) {
			if !strings.Contains(e.Text, w) || !strings.Contains(e.HTML, w) {
				t.Errorf("suspended=%v: the notice does not say %q", c.suspended, w)
			}
		}
		if e.Tags["tenant"] != a.TenantID.String() || e.Tags["automatic"] != "suspension" || e.Tags["recipient"] != sendID.String() {
			t.Errorf("tags = %v", e.Tags)
		}
	}
}
