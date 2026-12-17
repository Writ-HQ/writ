package messaging

import (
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
		{true, "Writ has suspended your workspace", []string{"Writ has suspended Example Food Bank."}},
		{false, "Your workspace works again", []string{"Writ has lifted the suspension of Example Food Bank."}},
	} {
		a := SuspensionNoticeArgs{TenantID: uuid.New(), Change: uuid.New(), Suspended: c.suspended}
		sendID := uuid.New()
		e := m.suspensionNotice(a, "Example Food Bank", "en", "owner@example.test", sendID)
		if e.To != "owner@example.test" || e.FromName != "Writ" || e.Unsubscribe != "" || e.Subject != c.subject {
			t.Errorf("notice = %+v", e)
		}
		saysOnly(t, e, append(c.says,
			"https://app.example.test/en/app", "Sent by Writ to the owners of Example Food Bank.",
		), []string{"/fr/", "Envoyé par Writ"})
		if e.Tags["tenant"] != a.TenantID.String() || e.Tags["automatic"] != "suspension" || e.Tags["recipient"] != sendID.String() {
			t.Errorf("tags = %v", e.Tags)
		}
	}
	a := SuspensionNoticeArgs{TenantID: uuid.New(), Change: uuid.New(), Suspended: true}
	fr := m.suspensionNotice(a, "Example Food Bank", "fr", "owner@example.test", uuid.New())
	if fr.Subject != "Writ a suspendu votre espace de travail" {
		t.Errorf("subject = %q", fr.Subject)
	}
	saysOnly(t, fr, []string{
		"Writ a suspendu Example Food Bank.", "https://app.example.test/fr/app",
		"Envoyé par Writ aux propriétaires de Example Food Bank.",
	}, []string{"/en/", "Sent by Writ"})
}
