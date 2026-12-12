package messaging

import (
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Writ-HQ/writ/api/internal/errtrack"
)

func TestErrorAlert(t *testing.T) {
	m := Mailer{From: "mail@example.test", WebURL: "https://app.example.test"}
	first := errtrack.Alert{Group: errtrack.Group{
		ID: uuid.New(), Service: errtrack.ServiceAPI, Type: "*pgconn.PgError", Summary: "SQLSTATE 23505",
		Route: "POST /v1/tenants/{tenant_id}/people", Occurrences: 1, LastSeen: time.Now(),
	}}
	back := errtrack.Alert{Group: errtrack.Group{
		ID: uuid.New(), Service: errtrack.ServiceWorker, Type: "*errors.errorString", JobKind: "export.write", Occurrences: 7,
	}, Reopened: true}

	e := m.errorAlert([]errtrack.Alert{first, back}, "admin@example.test")
	if e.To != "admin@example.test" || e.FromName != "Writ" || e.Unsubscribe != "" ||
		e.Subject != "Writ: errors to look at (2) · Writ : erreurs à examiner (2)" {
		t.Errorf("alert = %+v", e)
	}
	if _, ok := e.Tags["tenant"]; ok || e.Tags["alert"] != "errors" {
		t.Errorf("tags = %v, want no workspace", e.Tags)
	}
	for _, w := range []string{
		"New: *pgconn.PgError (SQLSTATE 23505) — API, POST /v1/tenants/{tenant_id}/people — once. https://app.example.test/en/app/admin/errors/" + first.ID.String(),
		"Back: *errors.errorString — background worker, export.write — 7 times. https://app.example.test/en/app/admin/errors/" + back.ID.String(),
		"Nouvelle : *pgconn.PgError (SQLSTATE 23505) — API, POST /v1/tenants/{tenant_id}/people — 1 fois. https://app.example.test/fr/app/admin/errors/" + first.ID.String(),
		"De retour : *errors.errorString — programme des tâches en arrière-plan, export.write — 7 fois.",
		"https://app.example.test/en/app/admin/errors", "https://app.example.test/fr/app/admin/errors",
		"Sent by Writ to its platform administrators.", "Envoyé par Writ à ses administrateurs de la plateforme.",
	} {
		if !strings.Contains(e.Text, w) {
			t.Errorf("the text does not say %q:\n%s", w, e.Text)
		}
	}
	if !strings.Contains(e.HTML, "SQLSTATE 23505") || !strings.Contains(e.HTML, "https://app.example.test/fr/app/admin/errors") {
		t.Error("the HTML lacks the errors or the link")
	}

	many := make([]errtrack.Alert, errorAlertShown+3)
	for i := range many {
		many[i] = errtrack.Alert{Group: errtrack.Group{ID: uuid.New(), Service: errtrack.ServiceWeb, Type: "TypeError", Occurrences: 2}}
	}
	e = m.errorAlert(many, "admin@example.test")
	if got := strings.Count(e.Text, "https://app.example.test/en/app/admin/errors/"); got != errorAlertShown {
		t.Errorf("%d errors listed in English, want %d", got, errorAlertShown)
	}
	if !strings.Contains(e.Text, "And 3 more.") || !strings.Contains(e.Text, "Et 3 autres.") {
		t.Errorf("the rest are not counted:\n%s", e.Text)
	}
}
