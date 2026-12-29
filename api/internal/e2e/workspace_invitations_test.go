package e2e

import (
	"errors"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"

	"github.com/Writ-HQ/writ/api/internal/apierror"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/messaging"
	"github.com/Writ-HQ/writ/api/internal/oapi"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

// Invitations to Writ itself (decision 0105).

const adminInvitationsPath = "/v1/admin/invitations"

func inviteToWrit(t *testing.T, api http.Handler, admin person, email, language string) oapi.AdminInvitation {
	t.Helper()
	rec := call(t, api, admin, http.MethodPost, adminInvitationsPath, map[string]any{"email": email, "language": language})
	requireStatus(t, rec, http.StatusCreated)
	return decode[oapi.AdminInvitation](t, rec)
}

// invitationToWrit is the invitation as the list shows it now.
func invitationToWrit(t *testing.T, api http.Handler, admin person, id uuid.UUID) oapi.AdminInvitation {
	t.Helper()
	rec := call(t, api, admin, http.MethodGet, adminInvitationsPath+"?limit=100", nil)
	requireStatus(t, rec, http.StatusOK)
	all := decode[oapi.AdminInvitationPage](t, rec).Data
	i := slices.IndexFunc(all, func(v oapi.AdminInvitation) bool { return v.Id == id })
	if i < 0 {
		t.Fatalf("invitation %s is not listed", id)
	}
	return all[i]
}

func createWorkspace(t *testing.T, api http.Handler, p person, kind string) int {
	t.Helper()
	return call(t, api, p, http.MethodPost, "/v1/tenants", map[string]any{"name": "Example Workspace", "kind": kind}).Code
}

func TestInvitationToWrit(t *testing.T) {
	ctx := t.Context()
	api := newAPI(t, auth.Options{}) // no self-service
	admin := newPlatformAdmin(t, api)
	box := startMailWorker(t)
	service := tenants.NewService(db.App, tenants.Options{})
	invited := func(token, email string) bool {
		t.Helper()
		is, err := service.Invited(ctx, token, email)
		if err != nil {
			t.Fatal(err)
		}
		return is
	}

	email := uniqueEmail("newcomer")
	inv := inviteToWrit(t, api, admin, email, "en")
	if inv.Status != oapi.AdminInvitationStatusOpen || inv.Email != email || inv.Workspace != nil {
		t.Errorf("invitation = %+v", inv)
	}
	mail := waitForMail(t, box, email, 1)[0]
	token := linkToken(t, mail.Text, "/en/join#")

	t.Run("the link lets only that address create an account", func(t *testing.T) {
		if !invited(token, strings.ToUpper(email)) {
			t.Error("the address invited may not create an account")
		}
		if invited(token, "other@example.test") || invited("nope", email) {
			t.Error("another address, or another token, may")
		}
	})

	newcomer := newNamedPerson(t, api, "Example Newcomer", email)
	stranger := newPersonWithEmail(t, api, uniqueEmail("stranger"))
	t.Run("they may create a workspace, and nobody else", func(t *testing.T) {
		me := currentUser(t, api, newcomer)
		if !me.CanCreateWorkspace || len(me.WorkspaceKinds) == 0 || slices.Contains(me.WorkspaceKinds, oapi.TenantKindCampaign) {
			t.Errorf("me = %v %v, want allowed, no campaigns", me.CanCreateWorkspace, me.WorkspaceKinds)
		}
		if me := currentUser(t, api, stranger); me.CanCreateWorkspace {
			t.Error("a stranger may create a workspace")
		}
		if got := createWorkspace(t, api, stranger, "office"); got != http.StatusForbidden {
			t.Errorf("a stranger's workspace = %d, want 403", got)
		}
		if got := createWorkspace(t, api, newcomer, "campaign"); got != http.StatusForbidden {
			t.Errorf("an invited person's campaign = %d, want 403", got)
		}
		preview := map[string]any{"kind": "office", "goals": []string{}, "languages": []string{"en"}}
		requireStatus(t, call(t, api, newcomer, http.MethodPost, "/v1/workspace-setup/preview", preview), http.StatusOK)
		requireStatus(t, call(t, api, stranger, http.MethodPost, "/v1/workspace-setup/preview", preview), http.StatusForbidden)
	})

	t.Run("one workspace, even with two requests at once", func(t *testing.T) {
		var wg sync.WaitGroup
		codes := make([]int, 2)
		for i := range codes {
			wg.Go(func() { codes[i] = createWorkspace(t, api, newcomer, "office") })
		}
		wg.Wait()
		slices.Sort(codes)
		if !slices.Equal(codes, []int{http.StatusCreated, http.StatusForbidden}) {
			t.Errorf("statuses = %v, want one 201 and one 403", codes)
		}
		if me := currentUser(t, api, newcomer); me.CanCreateWorkspace || len(me.WorkspaceKinds) != 0 {
			t.Errorf("me = %v %v, want no more", me.CanCreateWorkspace, me.WorkspaceKinds)
		}
		if invited(token, email) {
			t.Error("the link still works")
		}
		got := invitationToWrit(t, api, admin, inv.Id)
		if got.Status != oapi.AdminInvitationStatusUsed || got.EmailStatus != oapi.AdminInvitationEmailStatusSent ||
			got.Workspace == nil || got.Workspace.Name != "Example Workspace" {
			t.Errorf("invitation = %+v, want used, sent, with its workspace", got)
		}
		requireError(t, call(t, api, admin, http.MethodPost, adminInvitationsPath+"/"+inv.Id.String()+"/revoke", nil), http.StatusNotFound, apierror.NotFound)
	})
}

func TestInvitationToWritReplacedRevokedAndExpired(t *testing.T) {
	ctx := t.Context()
	api := newAPI(t, auth.Options{})
	admin := newPlatformAdmin(t, api)
	box := startMailWorker(t)
	service := tenants.NewService(db.App, tenants.Options{})
	email := uniqueEmail("again")
	person := newNamedPerson(t, api, "Example Again", email)

	first := inviteToWrit(t, api, admin, email, "en")
	old := linkToken(t, waitForMail(t, box, email, 1)[0].Text, "/en/join#")
	second := inviteToWrit(t, api, admin, strings.ToUpper(email), "fr")
	mail := waitForMail(t, box, strings.ToUpper(email), 1)[0]
	if !strings.Contains(mail.Subject, "Votre invitation") {
		t.Errorf("subject = %q, want French", mail.Subject)
	}
	fresh := linkToken(t, mail.Text, "/fr/join#")
	if is, err := service.Invited(ctx, old, email); err != nil || is {
		t.Errorf("the replaced link: %v, %v", is, err)
	}
	if is, err := service.Invited(ctx, fresh, email); err != nil || !is {
		t.Errorf("the new link: %v, %v", is, err)
	}
	if got := invitationToWrit(t, api, admin, first.Id); got.Status != oapi.AdminInvitationStatusRevoked {
		t.Errorf("the first = %s, want revoked", got.Status)
	}

	if _, err := db.Superuser.Exec(ctx, "UPDATE workspace_invitations SET expires_at = now() - interval '1 minute' WHERE id = $1", second.Id); err != nil {
		t.Fatal(err)
	}
	if currentUser(t, api, person).CanCreateWorkspace || invitationToWrit(t, api, admin, second.Id).Status != oapi.AdminInvitationStatusExpired {
		t.Error("an expired invitation still works")
	}

	third := inviteToWrit(t, api, admin, email, "en")
	if !currentUser(t, api, person).CanCreateWorkspace {
		t.Error("inviting after one expired does not work")
	}
	requireStatus(t, call(t, api, admin, http.MethodPost, adminInvitationsPath+"/"+third.Id.String()+"/revoke", nil), http.StatusNoContent)
	if currentUser(t, api, person).CanCreateWorkspace || createWorkspace(t, api, person, "office") != http.StatusForbidden {
		t.Error("a revoked invitation still works")
	}

	rec := call(t, api, admin, http.MethodGet, "/v1/admin/activity?limit=100", nil)
	requireStatus(t, rec, http.StatusOK)
	var actions []string
	for _, a := range decode[oapi.AdminActivityPage](t, rec).Data {
		if a.TargetId != nil && *a.TargetId == third.Id {
			actions = append(actions, a.Action)
		}
	}
	if !slices.Equal(actions, []string{"invitation.revoked", "invitation.created"}) {
		t.Errorf("activity = %v", actions)
	}
	if strings.Contains(rec.Body.String(), email) {
		t.Error("the activity holds the address invited")
	}
}

func TestInvitationsToWritAreForPlatformAdministrators(t *testing.T) {
	api := newAPI(t, auth.Options{})
	admin := newPlatformAdmin(t, api)
	someone := newPersonWithEmail(t, api, uniqueEmail("someone"))
	body := map[string]any{"email": "x@example.test", "language": "en"}
	requireError(t, call(t, api, someone, http.MethodGet, adminInvitationsPath, nil), http.StatusForbidden, apierror.PermissionDenied)
	requireError(t, call(t, api, someone, http.MethodPost, adminInvitationsPath, body), http.StatusForbidden, apierror.PermissionDenied)
	requireError(t, call(t, api, someone, http.MethodPost, adminInvitationsPath+"/"+uuid.NewString()+"/revoke", nil), http.StatusForbidden, apierror.PermissionDenied)
	requireError(t, call(t, api, admin, http.MethodPost, adminInvitationsPath, map[string]any{"email": "not an address", "language": "en"}),
		http.StatusUnprocessableEntity, apierror.ValidationFailed)
	requireError(t, call(t, api, admin, http.MethodPost, adminInvitationsPath, map[string]any{"email": "x@example.test", "language": "de"}),
		http.StatusUnprocessableEntity, apierror.ValidationFailed)
	requireError(t, call(t, api, admin, http.MethodGet, adminInvitationsPath+"?cursor=nope", nil), http.StatusBadRequest, apierror.InvalidCursor)
}

// The email goes at most once, except when the provider says it did not.
func TestInvitationToWritEmailTries(t *testing.T) {
	ctx := t.Context()
	api := newAPI(t, auth.Options{})
	admin := newPlatformAdmin(t, api)
	// Made without the API, so that no other test's worker takes the job.
	add := func(t *testing.T) uuid.UUID {
		t.Helper()
		var id uuid.UUID
		err := database.WithUser(ctx, db.App, admin.id, func(tx pgx.Tx) error {
			return tx.QueryRow(ctx, `INSERT INTO workspace_invitations (email, language, token_hash, invited_by, expires_at)
				VALUES ($1, 'en', sha256($1::text::bytea), $2, now() + interval '1 day') RETURNING id`, uniqueEmail("tries"), admin.id).Scan(&id)
		})
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	work := func(sender messaging.Sender, id uuid.UUID) error {
		w := &messaging.WorkspaceInvitationWorker{DB: db.App, Mailer: messaging.Mailer{Sender: sender, From: "mail@example.test", WebURL: "https://app.example.test"}}
		return w.Work(ctx, &river.Job[tenants.WorkspaceInvitationEmailArgs]{Args: tenants.WorkspaceInvitationEmailArgs{InvitationID: id}})
	}

	id := add(t)
	s := &scriptedSender{errs: []error{errors.New("try later")}}
	if err := work(s, id); err == nil {
		t.Error("a message that did not go is not tried again")
	}
	for range 2 {
		if err := work(s, id); err != nil {
			t.Error(err)
		}
	}
	if s.count() != 2 {
		t.Errorf("tried %d times, want 2: once refused for now, once taken", s.count())
	}

	id = add(t)
	s = &scriptedSender{errs: []error{messaging.ErrRejected}}
	if err := work(s, id); err != nil {
		t.Error(err)
	}
	if got := invitationToWrit(t, api, admin, id); got.EmailStatus != oapi.AdminInvitationEmailStatusRejected {
		t.Errorf("email = %s, want rejected", got.EmailStatus)
	}
}

func TestPurgeInvitationsToWrit(t *testing.T) {
	ctx := t.Context()
	api := newAPI(t, auth.Options{})
	admin := newPlatformAdmin(t, api)
	ids := map[string]uuid.UUID{}
	for name, expires := range map[string]time.Duration{"old": -100 * 24 * time.Hour, "recent": -time.Hour, "open": time.Hour} {
		var id uuid.UUID
		if err := db.Superuser.QueryRow(ctx, `INSERT INTO workspace_invitations (email, language, token_hash, invited_by, expires_at)
			VALUES ($1, 'en', sha256($1::text::bytea), $2, $3) RETURNING id`, uniqueEmail(name), admin.id, time.Now().Add(expires)).Scan(&id); err != nil {
			t.Fatal(err)
		}
		ids[name] = id
	}
	err := database.WithPurge(ctx, db.Owner, uuid.Nil, func(tx pgx.Tx) error {
		_, err := tenants.PurgeWorkspaceInvitations(ctx, tx, time.Now().Add(-90*24*time.Hour))
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	for name, id := range ids {
		var there bool
		if err := db.Superuser.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM workspace_invitations WHERE id = $1)", id).Scan(&there); err != nil {
			t.Fatal(err)
		}
		if there != (name != "old") {
			t.Errorf("%s: still there = %v", name, there)
		}
	}
}
