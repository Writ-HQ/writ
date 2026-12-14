package e2e

import (
	"net/http"
	"testing"

	"github.com/Writ-HQ/writ/api/internal/auth"
)

// The web app's welcome tour, shown once per person until they finish or
// skip it.
func TestWelcomeTour(t *testing.T) {
	api := newAPI(t, auth.Options{})
	sam := newPersonWithEmail(t, api, "sam.example@example.test")
	alex := newPersonWithEmail(t, api, "alex.example@example.test")

	if me := currentUser(t, api, sam); me.TourSeenAt != nil {
		t.Fatalf("tour_seen_at for someone new = %v, want null", *me.TourSeenAt)
	}

	rec := call(t, api, sam, http.MethodPost, "/v1/me/tour", nil)
	requireStatus(t, rec, http.StatusNoContent)
	first := currentUser(t, api, sam).TourSeenAt
	if first == nil {
		t.Fatal("tour_seen_at after finishing = null, want a time")
	}

	t.Run("is the person's own", func(t *testing.T) {
		if me := currentUser(t, api, alex); me.TourSeenAt != nil {
			t.Errorf("another person's tour_seen_at = %v, want null", *me.TourSeenAt)
		}
	})

	t.Run("keeps the first time", func(t *testing.T) {
		rec := call(t, api, sam, http.MethodPost, "/v1/me/tour", nil)
		requireStatus(t, rec, http.StatusNoContent)
		if again := currentUser(t, api, sam).TourSeenAt; again == nil || !again.Equal(*first) {
			t.Errorf("tour_seen_at after a second call = %v, want %v", again, *first)
		}
	})

	t.Run("needs sign-in", func(t *testing.T) {
		rec := call(t, api, person{}, http.MethodPost, "/v1/me/tour", nil)
		requireStatus(t, rec, http.StatusUnauthorized)
	})
}
