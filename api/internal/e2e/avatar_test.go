package e2e

import (
	"net/http"
	"strings"
	"testing"

	"github.com/Writ-HQ/writ/api/internal/apierror"
	"github.com/Writ-HQ/writ/api/internal/auth"
)

// The face a person chooses on the profile page (decision 0073).
func TestAvatarChoice(t *testing.T) {
	api := newAPI(t, auth.Options{})
	sam := newPersonWithEmail(t, api, "sam.example@example.test")
	alex := newPersonWithEmail(t, api, "alex.example@example.test")

	if me := currentUser(t, api, sam); me.Avatar != nil {
		t.Fatalf("avatar before choosing = %q, want null", *me.Avatar)
	}

	rec := call(t, api, sam, http.MethodPut, "/v1/me/avatar", map[string]any{"avatar": "profiles/flower-bob"})
	requireStatus(t, rec, http.StatusNoContent)
	if me := currentUser(t, api, sam); me.Avatar == nil || *me.Avatar != "profiles/flower-bob" {
		t.Errorf("avatar after choosing = %v, want profiles/flower-bob", me.Avatar)
	}
	t.Run("is the chooser's own", func(t *testing.T) {
		if me := currentUser(t, api, alex); me.Avatar != nil {
			t.Errorf("another person's avatar = %q, want null", *me.Avatar)
		}
	})

	t.Run("refuses what is not a pack and a name", func(t *testing.T) {
		for _, bad := range []string{"", "flower-bob", "Profiles/flower-bob", "profiles/flower bob", "profiles/../x", "https://example.test/a.png", "profiles/" + strings.Repeat("a", 41)} {
			rec := call(t, api, sam, http.MethodPut, "/v1/me/avatar", map[string]any{"avatar": bad})
			requireError(t, rec, http.StatusUnprocessableEntity, apierror.ValidationFailed)
		}
		if me := currentUser(t, api, sam); me.Avatar == nil || *me.Avatar != "profiles/flower-bob" {
			t.Errorf("avatar after refusals = %v, want it unchanged", me.Avatar)
		}
	})

	t.Run("null goes back to the default", func(t *testing.T) {
		rec := call(t, api, sam, http.MethodPut, "/v1/me/avatar", map[string]any{"avatar": nil})
		requireStatus(t, rec, http.StatusNoContent)
		if me := currentUser(t, api, sam); me.Avatar != nil {
			t.Errorf("avatar after clearing = %q, want null", *me.Avatar)
		}
	})
}
