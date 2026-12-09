package e2e

import (
	"bytes"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Writ-HQ/writ/api/internal/apierror"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/files"
	"github.com/Writ-HQ/writ/api/internal/oapi"
)

func TestMailingPictures(t *testing.T) {
	api := newAPI(t, auth.Options{})
	tm := newTeam(t, api)
	admin, staff, volunteer := tm.people["admin"], tm.people["staff"], tm.people["volunteer"]
	tenant := tm.tenant.Id
	box := startMailWorker(t)
	putMailSettings(t, api, admin, tenant)
	addPerson(t, api, staff, tenant, map[string]any{"first_name": "Robin", "language": "fr", "emails": []string{"robin@example.test"}})
	m := createMailing(t, api, staff, tenant, map[string]any{
		"name": "Town hall", "require_opt_in": false,
		"en": map[string]any{"subject": "Town hall", "body": "Join us."}, "fr": map[string]any{"subject": "Assemblée", "body": "Joignez-vous à nous."},
	})
	if m.Picture != nil {
		t.Fatalf("a new mailing has a picture: %+v", m.Picture)
	}
	picPath := mailingPath(tenant, m.Id) + "/picture"
	requireError(t, call(t, api, staff, http.MethodGet, picPath, nil), http.StatusNotFound, apierror.NotFound)

	// Staff give it a picture, kept without its EXIF and made to fit.
	requireError(t, putFormPicture(t, api, volunteer, picPath, picture(t, 160, 90)), http.StatusForbidden, apierror.PermissionDenied)
	requireBadPictureField(t, putFormPicture(t, api, staff, picPath, []byte("not a picture")), "file")
	rec := putFormPicture(t, api, staff, picPath, picture(t, 2400, 1200))
	requireStatus(t, rec, http.StatusOK)
	first := decode[oapi.Mailing](t, rec).Picture
	if first == nil || first.Width != 1200 || first.Height != 600 || first.Alt.En != "" || first.Alt.Fr != "" {
		t.Fatalf("picture = %+v", first)
	}
	firstKey := files.MailingPictureKey(tenant, first.Id)
	kept, err := testFiles.Get(t.Context(), firstKey)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(kept, []byte{0xFF, 0xD8, 0xFF}) || bytes.Contains(kept, []byte(fictionalGPS)) {
		t.Error("the kept picture still holds its EXIF")
	}
	rec = call(t, api, staff, http.MethodGet, picPath, nil)
	switch rec.Code {
	case http.StatusOK:
		if !bytes.Equal(rec.Body.Bytes(), kept) || rec.Header().Get("Cache-Control") != "no-store" {
			t.Errorf("picture sent = %d bytes, cache %q", rec.Body.Len(), rec.Header().Get("Cache-Control"))
		}
	case http.StatusSeeOther:
		if rec.Header().Get("Location") == "" {
			t.Error("no link")
		}
	default:
		t.Fatalf("picture: %d %s", rec.Code, rec.Body.String())
	}

	// It is described in each language, one line of at most 300
	// characters; a language left out stays.
	patch := func(alt map[string]any) *httptestRecorder {
		return call(t, api, staff, http.MethodPatch, mailingPath(tenant, m.Id), map[string]any{"picture_alt": alt})
	}
	requireStatus(t, patch(map[string]any{"en": "  People at a town hall ", "fr": "Des gens à une assemblée"}), http.StatusOK)
	rec = patch(map[string]any{"en": "People at a town hall"})
	requireStatus(t, rec, http.StatusOK)
	if p := decode[oapi.Mailing](t, rec).Picture; p == nil || p.Alt.En != "People at a town hall" || p.Alt.Fr != "Des gens à une assemblée" {
		t.Errorf("described = %+v", p)
	}
	requireBadPictureField(t, patch(map[string]any{"en": strings.Repeat("a", 301)}), "picture_alt.en")
	requireBadPictureField(t, patch(map[string]any{"fr": "Une\nligne"}), "picture_alt.fr")

	// A new picture replaces the old, whose file goes.
	rec = putFormPicture(t, api, staff, picPath, picture(t, 300, 200))
	requireStatus(t, rec, http.StatusOK)
	second := decode[oapi.Mailing](t, rec).Picture
	if second == nil || second.Id == first.Id || second.Width != 300 || second.Alt.En != "People at a town hall" {
		t.Errorf("second picture = %+v", second)
	}
	if _, err := testFiles.Get(t.Context(), firstKey); !errors.Is(err, files.ErrNotFound) {
		t.Errorf("the old picture's file is still there: %v", err)
	}
	secondKept, err := testFiles.Get(t.Context(), files.MailingPictureKey(tenant, second.Id))
	if err != nil {
		t.Fatal(err)
	}

	// It goes inside each email, described in the reader's language.
	sendMailing(t, api, admin, tenant, m.Id)
	if got := waitForMailing(t, api, staff, tenant, m.Id); got.Status != oapi.MailingStatusSent || got.Picture == nil {
		t.Fatalf("sent = %+v", got)
	}
	e := box.only(t, "robin@example.test")
	if len(e.Inline) != 1 || e.Inline[0].ContentID != "picture@writ" || !bytes.Equal(e.Inline[0].Data, secondKept) {
		t.Errorf("inline = %d pictures", len(e.Inline))
	}
	if !strings.Contains(e.HTML, `src="cid:picture@writ" alt="Des gens à une assemblée" width="300" height="200"`) {
		t.Errorf("html = %s", e.HTML)
	}
	// Once sent it stays as sent, picture and all.
	requireError(t, putFormPicture(t, api, staff, picPath, picture(t, 90, 90)), http.StatusConflict, apierror.Conflict)
	requireError(t, call(t, api, staff, http.MethodDelete, picPath, nil), http.StatusConflict, apierror.Conflict)
	if _, err := testFiles.Get(t.Context(), files.MailingPictureKey(tenant, second.Id)); err != nil {
		t.Errorf("a sent mailing's picture went: %v", err)
	}

	// On a draft, taking the picture away keeps the descriptions for the
	// next, and deleting the draft removes its file.
	d := createMailing(t, api, staff, tenant, map[string]any{"name": "Draft"})
	dPath := mailingPath(tenant, d.Id) + "/picture"
	rec = putFormPicture(t, api, staff, dPath, picture(t, 100, 100))
	requireStatus(t, rec, http.StatusOK)
	dPic := decode[oapi.Mailing](t, rec).Picture
	requireStatus(t, call(t, api, staff, http.MethodPatch, mailingPath(tenant, d.Id), map[string]any{"picture_alt": map[string]any{"en": "A sign"}}), http.StatusOK)
	rec = call(t, api, staff, http.MethodDelete, dPath, nil)
	requireStatus(t, rec, http.StatusOK)
	if p := decode[oapi.Mailing](t, rec).Picture; p != nil {
		t.Errorf("picture after removing = %+v", p)
	}
	if _, err := testFiles.Get(t.Context(), files.MailingPictureKey(tenant, dPic.Id)); !errors.Is(err, files.ErrNotFound) {
		t.Errorf("a removed picture's file is still there: %v", err)
	}
	rec = putFormPicture(t, api, staff, dPath, picture(t, 100, 100))
	requireStatus(t, rec, http.StatusOK)
	dPic = decode[oapi.Mailing](t, rec).Picture
	if dPic.Alt.En != "A sign" {
		t.Errorf("the description went with the picture: %+v", dPic)
	}
	requireStatus(t, call(t, api, staff, http.MethodDelete, mailingPath(tenant, d.Id), nil), http.StatusNoContent)
	if _, err := testFiles.Get(t.Context(), files.MailingPictureKey(tenant, dPic.Id)); !errors.Is(err, files.ErrNotFound) {
		t.Errorf("a deleted draft's picture file is still there: %v", err)
	}
}

func TestMailingPicturesAreThisTenantsOnly(t *testing.T) {
	api := newAPI(t, auth.Options{})
	tm := newTeam(t, api)
	staff, tenant := tm.people["staff"], tm.tenant.Id
	m := createMailing(t, api, staff, tenant, townHall)
	requireStatus(t, putFormPicture(t, api, staff, mailingPath(tenant, m.Id)+"/picture", picture(t, 100, 100)), http.StatusOK)

	outsider := newPlatformAdmin(t, api)
	other := createTenant(t, api, outsider, "Example Campaign")
	for _, path := range []string{mailingPath(tenant, m.Id) + "/picture", mailingPath(other.Id, m.Id) + "/picture"} {
		requireError(t, call(t, api, outsider, http.MethodGet, path, nil), http.StatusNotFound, apierror.NotFound)
		requireError(t, putFormPicture(t, api, outsider, path, picture(t, 100, 100)), http.StatusNotFound, apierror.NotFound)
		requireError(t, call(t, api, outsider, http.MethodDelete, path, nil), http.StatusNotFound, apierror.NotFound)
	}
	if got := getMailing(t, api, staff, tenant, m.Id); got.Picture == nil {
		t.Error("the picture went")
	}
}

// requireBadPictureField checks a 422 that names one field.
func requireBadPictureField(t *testing.T, rec *httptestRecorder, field string) {
	t.Helper()
	body := requireError(t, rec, http.StatusUnprocessableEntity, apierror.ValidationFailed)
	if body.Details == nil || len(*body.Details) != 1 || (*body.Details)[0].Field == nil || *(*body.Details)[0].Field != field {
		t.Errorf("details = %+v, want %s", body.Details, field)
	}
}

type httptestRecorder = httptest.ResponseRecorder
