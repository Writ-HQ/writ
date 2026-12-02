package e2e

import (
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Writ-HQ/writ/api/internal/apierror"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/oapi"
)

func consentPath(tenantID, personID uuid.UUID) string {
	return personPath(tenantID, personID) + "/consent"
}

func recordConsent(t *testing.T, api http.Handler, as person, tenantID, personID uuid.UUID, body map[string]any) oapi.ConsentChange {
	t.Helper()
	rec := call(t, api, as, http.MethodPost, consentPath(tenantID, personID), body)
	requireStatus(t, rec, http.StatusCreated)
	return decode[oapi.ConsentChange](t, rec)
}

// consentHistory follows every page of a person's history.
func consentHistory(t *testing.T, api http.Handler, as person, tenantID, personID uuid.UUID, limit string) []oapi.ConsentChange {
	t.Helper()
	var out []oapi.ConsentChange
	query := url.Values{"limit": {limit}}
	for pages := 0; ; pages++ {
		if pages > 20 {
			t.Fatal("too many pages")
		}
		rec := call(t, api, as, http.MethodGet, consentPath(tenantID, personID)+"?"+query.Encode(), nil)
		requireStatus(t, rec, http.StatusOK)
		page := decode[oapi.ConsentChangeList](t, rec)
		out = append(out, page.Data...)
		if page.Page.NextCursor == nil {
			return out
		}
		query.Set("cursor", *page.Page.NextCursor)
	}
}

func TestConsent(t *testing.T) {
	api := newAPI(t, auth.Options{})
	tm := newTeam(t, api)
	staff := tm.people["staff"]
	tenant := tm.tenant.Id
	alex := addPerson(t, api, staff, tenant, map[string]any{"first_name": "Alex", "emails": []string{"alex@example.test"}})

	// A new person has been asked nothing.
	if c := alex.Consent; c.Email != oapi.NotAsked || c.Sms != oapi.NotAsked || c.Phone != oapi.NotAsked || c.Mail != oapi.NotAsked {
		t.Errorf("new person's consent = %+v", c)
	}

	lastWeek := time.Now().Add(-7 * 24 * time.Hour).UTC().Truncate(time.Second)
	in := recordConsent(t, api, staff, tenant, alex.Id, map[string]any{
		"channel": "email", "status": "opted_in", "source": "signup_form",
		"note": "Paper form from the open house", "occurred_at": lastWeek,
	})
	if in.Channel != oapi.ConsentChannelEmail || in.Status != oapi.OptedIn || in.Source != oapi.ConsentSourceSignupForm ||
		in.Note == nil || *in.Note != "Paper form from the open house" || !in.OccurredAt.Equal(lastWeek) ||
		in.RecordedBy == nil || in.RecordedBy.Id != staff.id || in.RecordedBy.DisplayName != "Example staff" {
		t.Errorf("recorded = %+v", in)
	}
	if c := getPerson(t, api, staff, tenant, alex.Id).Consent; c.Email != oapi.OptedIn || c.Sms != oapi.NotAsked {
		t.Errorf("after opting in = %+v", c)
	}

	// Opting out today, then typing in an older form: still opted out,
	// because the latest by when it happened wins.
	recordConsent(t, api, staff, tenant, alex.Id, map[string]any{"channel": "email", "status": "opted_out", "source": "phone_call"})
	recordConsent(t, api, staff, tenant, alex.Id, map[string]any{
		"channel": "email", "status": "opted_in", "source": "letter", "occurred_at": lastWeek.Add(time.Hour),
	})
	recordConsent(t, api, staff, tenant, alex.Id, map[string]any{"channel": "mail", "status": "opted_in", "source": "in_person"})
	got := getPerson(t, api, staff, tenant, alex.Id).Consent
	if got.Email != oapi.OptedOut || got.Mail != oapi.OptedIn || got.Phone != oapi.NotAsked {
		t.Errorf("consent = %+v, want email opted out and mail opted in", got)
	}

	t.Run("history, newest first by when it happened", func(t *testing.T) {
		for _, limit := range []string{"1", "100"} {
			history := consentHistory(t, api, staff, tenant, alex.Id, limit)
			if len(history) != 4 {
				t.Fatalf("limit %s: %d changes, want 4", limit, len(history))
			}
			for i := 1; i < len(history); i++ {
				if history[i].OccurredAt.After(history[i-1].OccurredAt) {
					t.Errorf("limit %s: change %d is newer than change %d", limit, i, i-1)
				}
			}
			oldest := history[len(history)-1]
			if oldest.Id != in.Id {
				t.Errorf("limit %s: the oldest is %+v, want the first form", limit, oldest)
			}
		}
	})

	t.Run("validation", func(t *testing.T) {
		tomorrow := time.Now().Add(24 * time.Hour)
		for _, body := range []map[string]any{
			{},
			{"channel": "fax", "status": "opted_in", "source": "other"},
			{"channel": "email", "status": "maybe", "source": "other"},
			{"channel": "email", "status": "opted_in"},
			{"channel": "email", "status": "opted_in", "source": "import"},
			{"channel": "email", "status": "opted_out", "source": "unsubscribe_link"},
			{"channel": "email", "status": "opted_in", "source": "other", "occurred_at": tomorrow},
		} {
			requireError(t, call(t, api, staff, http.MethodPost, consentPath(tenant, alex.Id), body),
				http.StatusUnprocessableEntity, apierror.ValidationFailed)
		}
		if n := len(consentHistory(t, api, staff, tenant, alex.Id, "100")); n != 4 {
			t.Errorf("refused changes were recorded: %d changes", n)
		}
	})

	t.Run("who may", func(t *testing.T) {
		volunteer := tm.people["volunteer"]
		requireError(t, call(t, api, volunteer, http.MethodGet, consentPath(tenant, alex.Id), nil), http.StatusForbidden, apierror.PermissionDenied)
		requireError(t, call(t, api, volunteer, http.MethodPost, consentPath(tenant, alex.Id), map[string]any{}),
			http.StatusForbidden, apierror.PermissionDenied)
		for _, role := range []string{"owner", "admin"} {
			recordConsent(t, api, tm.people[role], tenant, alex.Id, map[string]any{"channel": "sms", "status": "not_asked", "source": "other"})
		}
	})

	t.Run("someone unknown, deleted, or in another tenant", func(t *testing.T) {
		body := map[string]any{"channel": "email", "status": "opted_in", "source": "other"}
		requireError(t, call(t, api, staff, http.MethodPost, consentPath(tenant, uuid.New()), body), http.StatusNotFound, apierror.NotFound)
		requireError(t, call(t, api, staff, http.MethodGet, consentPath(tenant, uuid.New()), nil), http.StatusNotFound, apierror.NotFound)

		sam := addPerson(t, api, staff, tenant, map[string]any{"first_name": "Sam"})
		requireStatus(t, call(t, api, staff, http.MethodDelete, personPath(tenant, sam.Id), nil), http.StatusNoContent)
		requireError(t, call(t, api, staff, http.MethodPost, consentPath(tenant, sam.Id), body), http.StatusNotFound, apierror.NotFound)

		owner := tm.people["owner"]
		campaign := createTenant(t, api, owner, "Example Campaign")
		requireError(t, call(t, api, owner, http.MethodPost, consentPath(campaign.Id, alex.Id), body), http.StatusNotFound, apierror.NotFound)
		requireError(t, call(t, api, owner, http.MethodGet, consentPath(campaign.Id, alex.Id), nil), http.StatusNotFound, apierror.NotFound)
	})
}
