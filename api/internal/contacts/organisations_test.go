package contacts

import (
	"bytes"
	"errors"
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/Writ-HQ/writ/api/internal/oapi"
)

// Every role is stored so that reading it back from either side gives the
// role and its mirror, and the kinds that read the same both ways are
// stored smaller id first, as the database requires.
func TestRelationshipRolesRoundTrip(t *testing.T) {
	mirror := map[RelationshipRole]RelationshipRole{
		RoleParent: RoleChild, RoleChild: RoleParent, RoleCaregiver: RoleCaredFor, RoleCaredFor: RoleCaregiver,
		RolePartner: RolePartner, RoleSibling: RoleSibling, RoleRelative: RoleRelative, RoleFriend: RoleFriend, RoleColleague: RoleColleague,
	}
	if len(mirror) != len(RelationshipRoles) {
		t.Fatalf("this test covers %d roles, there are %d", len(mirror), len(RelationshipRoles))
	}
	for range 20 {
		self, other := uuid.New(), uuid.New()
		for _, role := range RelationshipRoles {
			row, ok := store(self, other, role)
			if !ok {
				t.Fatalf("store(%s) refused", role)
			}
			if got := roleFor(self, row); got != role {
				t.Errorf("%s: seen from self = %s", role, got)
			}
			if got := roleFor(other, row); got != mirror[role] {
				t.Errorf("%s: seen from other = %s, want %s", role, got, mirror[role])
			}
			if row.kind != "parent" && row.kind != "caregiver" && bytes.Compare(row.person[:], row.other[:]) >= 0 {
				t.Errorf("%s is stored larger id first", role)
			}
			// The mirror, entered from the other side, is the same row.
			if back, _ := store(other, self, mirror[role]); back != row {
				t.Errorf("%s and its mirror are stored differently: %+v, %+v", role, row, back)
			}
		}
	}
	if _, ok := store(uuid.New(), uuid.New(), "boss"); ok {
		t.Error("an unknown role was stored")
	}
}

func TestRelationshipRolesMatchTheContract(t *testing.T) {
	var got []string
	for _, r := range RelationshipRoles {
		got = append(got, string(r))
		if !oapi.RelationshipRole(r).Valid() {
			t.Errorf("%s is not in the contract", r)
		}
	}
	want := []string{"cared_for", "caregiver", "child", "colleague", "friend", "parent", "partner", "relative", "sibling"}
	slices.Sort(got)
	if !slices.Equal(got, want) {
		t.Errorf("roles = %v, want %v", got, want)
	}
}

func TestOrganisationValidation(t *testing.T) {
	good, err := validOrganisation(OrganisationInput{
		Name: " Example Co-op ", Email: " hello@example.ca ", Phone: "(613) 555-0142",
		Website: "https://example.ca/about", Notes: "Line one\nLine two",
	})
	if err != nil {
		t.Fatal(err)
	}
	if good.Name != "Example Co-op" || good.Email != "hello@example.ca" || good.Phone != "+16135550142" || good.Notes != "Line one\nLine two" {
		t.Errorf("cleaned = %+v", good)
	}
	for name, in := range map[string]OrganisationInput{
		"name":    {Name: ""},
		"email":   {Name: "X", Email: "a@b@c"},
		"phone":   {Name: "X", Phone: "555"},
		"website": {Name: "X", Website: "ftp://example.ca"},
		"notes":   {Name: "X", Notes: "bad\x00byte"},
	} {
		var invalidErr *InvalidError
		if _, err := validOrganisation(in); !errors.As(err, &invalidErr) || invalidErr.Field != name {
			t.Errorf("%s: err = %v", name, err)
		}
	}
	if _, err := validOrganisation(OrganisationInput{Name: "X", Website: "https://"}); err == nil {
		t.Error("a website with no host was accepted")
	}
}
