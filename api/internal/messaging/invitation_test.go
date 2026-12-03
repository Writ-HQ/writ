package messaging

import (
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Writ-HQ/writ/api/internal/tenants"
)

func TestInvitationEmail(t *testing.T) {
	m := Mailer{From: "mail@example.test", WebURL: "https://app.example.test"}
	args := tenants.InvitationEmailArgs{TenantID: uuid.New(), InvitationID: uuid.New()}
	inv := tenants.InvitationEmail{
		ID: args.InvitationID, To: "sam@example.test", Role: tenants.RoleVolunteer, TenantName: "Bureau <Riverside>",
		Language: "fr", Token: "tok-123",
	}
	e := m.invitation(inv, args)

	if !strings.HasPrefix(e.Subject, "Rejoignez Bureau <Riverside> sur Writ · Join") {
		t.Errorf("subject = %q, want French first", e.Subject)
	}
	if strings.Index(e.Text, "/fr/invite#tok-123") > strings.Index(e.Text, "/en/invite#tok-123") {
		t.Error("the French link should come first")
	}
	// No inviter's name: the wording without one, in both languages.
	for _, want := range []string{
		"Vous recevez une invitation à rejoindre l’équipe de Bureau <Riverside> sur Writ, avec le rôle : Bénévole.",
		"You are invited to join the team of Bureau <Riverside> on Writ, with the role: Volunteer.",
	} {
		if !strings.Contains(e.Text, want) {
			t.Errorf("the text lacks %q", want)
		}
	}
	// The tenant's name is text, never markup.
	if strings.Contains(e.HTML, "<Riverside>") || !strings.Contains(e.HTML, "Bureau &lt;Riverside&gt;") {
		t.Error("the tenant's name is not escaped in the HTML")
	}
	if e.Tags["invitation"] != args.InvitationID.String() || e.Tags["tenant"] != args.TenantID.String() || len(e.Tags) != 2 {
		t.Errorf("tags = %v", e.Tags)
	}
	if _, err := e.Bytes(time.Now()); err != nil {
		t.Errorf("Bytes() = %v", err)
	}

	inv.Language, inv.InviterName = "en", "Robin Example"
	if e := m.invitation(inv, args); !strings.Contains(e.Text, "Robin Example invited you to join") ||
		!strings.Contains(e.Text, "Robin Example vous invite") || !strings.HasPrefix(e.Subject, "Join") {
		t.Errorf("with an inviter, in English first: %q", e.Subject)
	}
}
