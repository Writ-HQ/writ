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
		// 03:30 UTC on the 2nd is still the 1st in Toronto.
		ExpiresAt: time.Date(2026, time.December, 2, 3, 30, 0, 0, time.UTC), Location: toronto(t),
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
	// The day it expires, in the tenant's time zone, in each language:
	// invitations last 7 days from when they were made, not from the email.
	for _, want := range []string{
		"L’invitation expire le 1er décembre 2026.", "The invitation expires on December 1, 2026.",
	} {
		if !strings.Contains(e.Text, want) || !strings.Contains(e.HTML, want) {
			t.Errorf("the email lacks %q", want)
		}
	}
	if strings.Contains(e.Text, "7 days") || strings.Contains(e.Text, "7 jours") {
		t.Error("the email still counts days from when it was sent")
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

func toronto(t *testing.T) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation("America/Toronto")
	if err != nil {
		t.Fatal(err)
	}
	return loc
}

func TestExpiryDate(t *testing.T) {
	at := time.Date(2027, time.August, 11, 12, 0, 0, 0, time.UTC)
	for _, tt := range []struct {
		lang string
		loc  *time.Location
		want string
	}{
		{"en", time.UTC, "August 11, 2027"},
		{"fr", time.UTC, "11 août 2027"},
		{"en", nil, "August 11, 2027"},
	} {
		if got := expiryDate(tt.lang, at, tt.loc); got != tt.want {
			t.Errorf("expiryDate(%s) = %q, want %q", tt.lang, got, tt.want)
		}
	}
	if got := expiryDate("fr", time.Date(2027, time.January, 1, 12, 0, 0, 0, time.UTC), time.UTC); got != "1er janvier 2027" {
		t.Errorf("the first of the month = %q", got)
	}
}
