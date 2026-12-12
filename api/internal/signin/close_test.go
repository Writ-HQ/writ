package signin

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
)

func TestCloseAccount(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t)
	who := h.account(withApp)
	u := h.z.users[withApp]
	u.links = []Link{{ProviderID: "9", ExternalID: "g-1", UserName: "robin@example.org", Kind: Google}}

	if err := h.s.CloseAccount(ctx, who.Subject, who.ID); err != nil {
		t.Fatal(err)
	}
	placeholder := "closed-" + who.ID.String()
	if !u.locked {
		t.Error("the account can still sign in")
	}
	if len(u.removed) != 1 || u.removed[0] != "provider:9/g-1" {
		t.Errorf("removed = %v", u.removed)
	}
	if len(u.updates) != 1 {
		t.Fatalf("updates = %+v", u.updates)
	}
	if up := u.updates[0]; up.GivenName != "Closed" || up.FamilyName != "account" || up.Email != placeholder+"@invalid" || up.Username != placeholder {
		t.Errorf("update = %+v", up)
	}
	if _, ok := h.z.users[withApp]; ok {
		t.Error("the old login name still finds the account")
	}

	// Closing again finishes; an account Zitadel does not know is closed.
	if err := h.s.CloseAccount(ctx, who.Subject, who.ID); err != nil {
		t.Fatalf("again: %v", err)
	}
	if err := h.s.CloseAccount(ctx, "nobody", uuid.New()); err != nil {
		t.Fatalf("unknown: %v", err)
	}
	if err := h.s.CloseAccount(ctx, "", who.ID); !errors.Is(err, ErrInvalid) {
		t.Fatalf("no subject: %v", err)
	}
	h.z.down = true
	if err := h.s.CloseAccount(ctx, who.Subject, who.ID); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("down: %v", err)
	}
}

func TestRESTDeactivateUser(t *testing.T) {
	s, z := newStub(t)
	ctx := context.Background()
	s.on("POST /v2/users/u-1/deactivate", 200, `{}`)
	if err := z.DeactivateUser(ctx, "u-1"); err != nil {
		t.Fatal(err)
	}
	// As v4.21.0 answers a user already inactive.
	s.on("POST /v2/users/u-2/deactivate", 400, `{"code":9,"message":"User already inactive (COMMAND-5gunjw0cd7)"}`)
	if err := z.DeactivateUser(ctx, "u-2"); err != nil {
		t.Fatalf("already inactive: %v", err)
	}
	s.on("POST /v2/users/u-3/deactivate", 404, `{"code":5,"message":"User not found"}`)
	if err := z.DeactivateUser(ctx, "u-3"); !errors.Is(err, ErrUnknownUser) {
		t.Fatalf("unknown: %v", err)
	}
	s.on("POST /v2/users/u-4/deactivate", 403, `{"code":7,"message":"No matching permissions found (AUTH-AWfge)"}`)
	if err := z.DeactivateUser(ctx, "u-4"); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("refused: %v", err)
	}
}
