package timeline

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Writ-HQ/writ/api/internal/tenants"
)

func TestSortIsNewestFirstThenBySourceThenID(t *testing.T) {
	at := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)
	low, high := uuid.MustParse("00000000-0000-7000-8000-000000000001"), uuid.MustParse("00000000-0000-7000-8000-000000000002")
	items := []Item{
		{Source: Consent, ID: low, At: at},
		{Source: Activities, ID: low, At: at},
		{Source: Activities, ID: high, At: at},
		{Source: Cases, ID: low, At: at.Add(time.Second)},
		{Source: Mailings, ID: high, At: at.Add(-time.Second)},
	}
	Sort(items)
	got := make([]string, len(items))
	for i, it := range items {
		got[i] = string(sourceNames[it.Source]) + ":" + it.ID.String()[35:]
	}
	want := []string{"cases:1", "activities:2", "activities:1", "consent:1", "mailings:2"}
	if !slices.Equal(got, want) {
		t.Errorf("order = %v, want %v", got, want)
	}
}

func TestCursor(t *testing.T) {
	id := uuid.New()
	pos, err := decodeCursor(encodeCursor(Conversations, id))
	if err != nil || pos.source != Conversations || pos.id != id {
		t.Errorf("round trip = %+v, %v", pos, err)
	}
	if pos, err := decodeCursor(""); pos != nil || err != nil {
		t.Errorf("no cursor = %+v, %v", pos, err)
	}
	for _, bad := range []string{"x", encodeCursor(0, id), encodeCursor(9, id), encodeCursor(10, id), encodeCursor(Activities, uuid.Nil), "AAAA"} {
		if _, err := decodeCursor(bad); !errors.Is(err, ErrInvalidCursor) {
			t.Errorf("%q: err = %v", bad, err)
		}
	}
}

func TestVisibleFollowsTheRole(t *testing.T) {
	charity := tenants.Tenant{Kind: tenants.KindCharity}
	for role, want := range map[tenants.Role][]Source{
		tenants.RoleOwner:     Sources,
		tenants.RoleStaff:     Sources,
		tenants.RoleVolunteer: nil,
	} {
		if got := Visible(tenants.Membership{Role: role, Tenant: charity}, nil); !slices.Equal(got, want) {
			t.Errorf("%s sees %v, want %v", role, got, want)
		}
	}
	// Memberships only in a workspace with the nonprofit pack.
	office := Visible(tenants.Membership{Role: tenants.RoleOwner, Tenant: tenants.Tenant{Kind: tenants.KindOffice}}, nil)
	if !slices.Equal(office, []Source{Activities, Cases, Mailings, Consent, Conversations, Events}) {
		t.Errorf("an office sees %v", office)
	}
	// Petitions only in a workspace with the petitions pack.
	campaign := Visible(tenants.Membership{Role: tenants.RoleOwner, Tenant: tenants.Tenant{Kind: tenants.KindCampaign}}, nil)
	if !slices.Equal(campaign, []Source{Activities, Cases, Mailings, Consent, Conversations, Petitions, Events}) {
		t.Errorf("a campaign sees %v", campaign)
	}
	if got := Visible(tenants.Membership{Role: tenants.RoleStaff}, []Source{Consent, Activities}); !slices.Equal(got, []Source{Activities, Consent}) {
		t.Errorf("asked for two = %v", got)
	}
}
