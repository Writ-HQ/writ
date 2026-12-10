package messaging

import (
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Writ-HQ/writ/api/internal/tenants"
)

func TestTrialNotice(t *testing.T) {
	m := Mailer{From: "mail@example.test", WebURL: "https://app.example.test"}
	toronto, err := time.LoadLocation("America/Toronto")
	if err != nil {
		t.Fatal(err)
	}
	// 03:00 UTC on the 24th is still the 23rd in Toronto.
	trial := tenants.Trial{TenantID: uuid.New(), EndsAt: time.Date(2026, 12, 24, 3, 0, 0, 0, time.UTC)}
	for notice, want := range map[tenants.TrialNotice][]string{
		tenants.NoticeDays7: {"Your Writ trial ends in 7 days · Votre essai de Writ se termine dans 7 jours",
			"The free trial of Example Office ends on December 23, 2026.", "L’essai gratuit de Example Office se termine le 23 décembre 2026."},
		tenants.NoticeDays2: {"Your Writ trial ends in 2 days · Votre essai de Writ se termine dans 2 jours",
			"ends on December 23, 2026.", "se termine le 23 décembre 2026."},
		tenants.NoticeEnded: {"Your Writ trial has ended · Votre essai de Writ est terminé",
			"ended on December 23, 2026. The workspace is now read-only.", "en lecture seule."},
	} {
		t.Run(string(notice), func(t *testing.T) {
			sendID := uuid.New()
			e := m.trialNotice(trial, notice, "Example Office", toronto, "owner@example.test", sendID)
			if e.To != "owner@example.test" || e.FromName != "Writ" || e.Unsubscribe != "" || e.Subject != want[0] {
				t.Errorf("notice = %+v", e)
			}
			for _, w := range append(want[1:],
				"https://app.example.test/en/app/settings/billing", "https://app.example.test/fr/app/settings/billing",
				"Sent by Writ to the owners of Example Office.", "Envoyé par Writ aux propriétaires de Example Office.",
			) {
				if !strings.Contains(e.Text, w) || !strings.Contains(e.HTML, w) {
					t.Errorf("the notice does not say %q", w)
				}
			}
			if e.Tags["tenant"] != trial.TenantID.String() || e.Tags["automatic"] != "trial" || e.Tags["recipient"] != sendID.String() {
				t.Errorf("tags = %v", e.Tags)
			}
		})
	}
}
