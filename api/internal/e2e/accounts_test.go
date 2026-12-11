package e2e

import (
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Writ-HQ/writ/api/internal/apierror"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/auth/authdb"
	"github.com/Writ-HQ/writ/api/internal/auth/authtest"
	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/oapi"
)

// newPersonWithEmail signs in a new user whose verified address is email.
func newPersonWithEmail(t *testing.T, api *testAPI, email string) person {
	t.Helper()
	return personFor(t, api, newSubject(), email)
}

// personFor is newPersonWithEmail for a subject the test chose.
func personFor(t *testing.T, api *testAPI, subject, email string) person {
	t.Helper()
	api.idp.SetProfile(subject, authtest.Profile{Email: email, EmailVerified: true, Name: "Alex Example"})
	token := api.idp.Sign(t, authtest.Token{Subject: subject})
	return person{id: me(t, api, token).Id, token: token}
}

// uniqueEmail is an address no other test uses.
func uniqueEmail(prefix string) string {
	return prefix + "-" + uuid.NewString()[:8] + "@example.test"
}

type accountEvent struct {
	Type     string
	Metadata map[string]string
}

// accountEvents returns the user's security events, oldest first, with
// their metadata.
func accountEvents(t *testing.T, userID uuid.UUID) []accountEvent {
	t.Helper()
	var out []accountEvent
	err := database.WithUser(t.Context(), db.App, userID, func(tx pgx.Tx) error {
		rows, err := authdb.New(tx).ListSecurityEventsForCurrentUser(t.Context(), 100)
		for _, row := range rows {
			e := accountEvent{Type: row.EventType}
			if err := json.Unmarshal(row.Metadata, &e.Metadata); err != nil {
				t.Errorf("metadata %s: %v", row.Metadata, err)
			}
			out = append(out, e)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	slices.Reverse(out)
	return out
}

func lockBody(email, reason string) map[string]string {
	return map[string]string{"email": email, "reason": reason}
}

func TestPlatformAdminLocksAndUnlocksAnAccount(t *testing.T) {
	api := newAPI(t, auth.Options{})
	admin := newPlatformAdmin(t, api)
	email := uniqueEmail("lock")
	target := newPersonWithEmail(t, api, email)

	// The address is matched without regard to case.
	rec := call(t, api, admin, http.MethodPost, "/v1/admin/accounts/lock", lockBody(strings.ToUpper(email), " Ticket 1042 "))
	requireStatus(t, rec, http.StatusOK)
	if got := decode[oapi.AccountLockResult](t, rec); got.UserId != target.id || !got.Locked {
		t.Errorf("lock = %+v", got)
	}
	// The locked account's token stops working at once.
	rec = getMe(t, api, target.token)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("GET /v1/me when locked = %d", rec.Code)
	}
	if body := decode[oapi.Error](t, rec); body.Code != apierror.AccountDisabled {
		t.Errorf("code = %s, want account_disabled", body.Code)
	}
	// Locking again changes nothing and records nothing.
	rec = call(t, api, admin, http.MethodPost, "/v1/admin/accounts/lock", lockBody(email, "Ticket 1042"))
	requireStatus(t, rec, http.StatusOK)

	rec = call(t, api, admin, http.MethodPost, "/v1/admin/accounts/unlock", lockBody(email, "Ticket 1043"))
	requireStatus(t, rec, http.StatusOK)
	if got := decode[oapi.AccountLockResult](t, rec); got.UserId != target.id || got.Locked {
		t.Errorf("unlock = %+v", got)
	}
	me(t, api, target.token)

	// Each change is the account's own security event, saying who and why.
	got := accountEvents(t, target.id)
	want := []accountEvent{
		{Type: "user.provisioned", Metadata: map[string]string{}},
		{Type: "account.disabled", Metadata: map[string]string{"by": admin.id.String(), "reason": "Ticket 1042"}},
		{Type: "account.enabled", Metadata: map[string]string{"by": admin.id.String(), "reason": "Ticket 1043"}},
	}
	if len(got) != len(want) {
		t.Fatalf("events = %+v", got)
	}
	for i := range want {
		if got[i].Type != want[i].Type || len(got[i].Metadata) != len(want[i].Metadata) {
			t.Errorf("event %d = %+v, want %+v", i, got[i], want[i])
			continue
		}
		for k, v := range want[i].Metadata {
			if got[i].Metadata[k] != v {
				t.Errorf("event %d %s = %q, want %q", i, k, got[i].Metadata[k], v)
			}
		}
	}
	// The administrator's own events are untouched.
	if got := events(t, admin.id); !slices.Equal(got, []string{"user.provisioned", "platform_admin.granted"}) {
		t.Errorf("admin events = %v", got)
	}
}

func TestOnlyPlatformAdminsLockAccounts(t *testing.T) {
	api := newAPI(t, auth.Options{})
	ordinary := newPerson(t, api)
	email := uniqueEmail("not-admin")
	target := newPersonWithEmail(t, api, email)

	for _, path := range []string{"/v1/admin/accounts/lock", "/v1/admin/accounts/unlock"} {
		rec := call(t, api, ordinary, http.MethodPost, path, lockBody(email, "Ticket 7"))
		requireStatus(t, rec, http.StatusForbidden)
		if body := decode[oapi.Error](t, rec); body.Code != apierror.PermissionDenied {
			t.Errorf("%s code = %s", path, body.Code)
		}
	}
	me(t, api, target.token)

	// The database refuses too, whatever the API does: an ordinary user,
	// and a platform administrator whose own account is locked.
	lockedAdmin := newPlatformAdmin(t, api)
	setDisabled(t, lockedAdmin.id, true)
	for name, caller := range map[string]uuid.UUID{"ordinary": ordinary.id, "locked admin": lockedAdmin.id} {
		err := database.WithUser(t.Context(), db.App, caller, func(tx pgx.Tx) error {
			_, err := authdb.New(tx).SetAccountDisabled(t.Context(), authdb.SetAccountDisabledParams{
				Email: email, Disabled: true, Reason: "Ticket 7",
			})
			return err
		})
		var pgErr *pgconn.PgError
		if !errors.As(err, &pgErr) || pgErr.Code != "42501" {
			t.Errorf("%s: err = %v, want insufficient_privilege", name, err)
		}
	}
	if got := events(t, target.id); !slices.Equal(got, []string{"user.provisioned"}) {
		t.Errorf("target events = %v", got)
	}
	// The API role still cannot set the column itself.
	err := database.WithUser(t.Context(), db.App, target.id, func(tx pgx.Tx) error {
		_, err := tx.Exec(t.Context(), "UPDATE users SET disabled_at = NULL WHERE id = $1", target.id)
		return err
	})
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "42501" {
		t.Errorf("direct update: err = %v, want insufficient_privilege", err)
	}
}

func TestLockAccountRefusals(t *testing.T) {
	api := newAPI(t, auth.Options{})
	adminEmail := uniqueEmail("admin")
	admin := makePlatformAdmin(t, newPersonWithEmail(t, api, adminEmail))
	shared := uniqueEmail("shared")
	first := newPersonWithEmail(t, api, shared)
	second := newPersonWithEmail(t, api, shared)

	tests := []struct {
		name   string
		body   any
		status int
		code   oapi.ErrorCode
	}{
		{"unknown address", lockBody(uniqueEmail("nobody"), "Ticket 1"), http.StatusNotFound, apierror.NotFound},
		{"own account", lockBody(adminEmail, "Ticket 1"), http.StatusConflict, apierror.Conflict},
		{"two accounts", lockBody(shared, "Ticket 1"), http.StatusConflict, apierror.Conflict},
		{"no reason", lockBody(shared, ""), http.StatusUnprocessableEntity, apierror.ValidationFailed},
		{"blank reason", lockBody(shared, "   "), http.StatusUnprocessableEntity, apierror.ValidationFailed},
		{"long reason", lockBody(shared, strings.Repeat("é", 201)), http.StatusUnprocessableEntity, apierror.ValidationFailed},
		{"not an address", lockBody("nobody", "Ticket 1"), http.StatusUnprocessableEntity, apierror.ValidationFailed},
		{"malformed body", "{", http.StatusBadRequest, apierror.BadRequest},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := call(t, api, admin, http.MethodPost, "/v1/admin/accounts/lock", tt.body)
			requireStatus(t, rec, tt.status)
			body := decode[oapi.Error](t, rec)
			if body.Code != tt.code {
				t.Errorf("code = %s, want %s", body.Code, tt.code)
			}
			// No error repeats the address.
			if strings.Contains(strings.ToLower(body.Message), "example.test") {
				t.Errorf("message repeats the address: %q", body.Message)
			}
		})
	}
	// Nothing changed for anyone.
	for _, p := range []person{admin, first, second} {
		me(t, api, p.token)
	}
}

// makePlatformAdmin makes p a platform admin, the way an operator does.
func makePlatformAdmin(t *testing.T, p person) person {
	t.Helper()
	err := database.WithUser(t.Context(), db.Owner, p.id, func(tx pgx.Tx) error {
		_, err := tx.Exec(t.Context(), "UPDATE users SET platform_admin = true WHERE id = $1", p.id)
		return err
	})
	if err != nil {
		t.Fatalf("granting platform admin: %v", err)
	}
	return p
}
