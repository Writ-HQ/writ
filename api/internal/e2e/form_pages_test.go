package e2e

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/Writ-HQ/writ/api/internal/apierror"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/files"
	"github.com/Writ-HQ/writ/api/internal/oapi"
)

func putFormPicture(t *testing.T, api http.Handler, as person, path string, data []byte) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPut, path, bytes.NewReader(data))
	req.Header.Set("Content-Type", "application/octet-stream")
	req.Header.Set("Authorization", "Bearer "+as.token)
	req.Header.Set("X-Request-ID", "req-tenants")
	rec := httptest.NewRecorder()
	api.ServeHTTP(rec, req)
	return rec
}

func publicPicture(t *testing.T, api http.Handler, key string) *httptest.ResponseRecorder {
	t.Helper()
	return call(t, api, person{}, http.MethodGet, "/v1/signup-form/picture?"+url.Values{"key": {key}}.Encode(), nil)
}

// TestSignupFormPages: a form becomes a landing page with a longer
// introduction, a picture described in both languages and a thank-you
// message shown once someone confirms (decision 0045).
func TestSignupFormPages(t *testing.T) {
	api := newAPI(t, auth.Options{})
	box := startMailWorker(t)
	tm := newTeam(t, api)
	admin, staff := tm.people["admin"], tm.people["staff"]
	tenant := tm.tenant.Id
	putMailSettings(t, api, admin, tenant)

	long := strings.Repeat("Our riding’s spring clean-up. ", 250) // about 7,500 characters
	form := createSignupForm(t, api, admin, tenant, map[string]any{
		"name": "Clean-up",
		"en":   map[string]any{"title": "Spring clean-up", "intro": long, "thanks": "See you on Saturday!", "picture_alt": "Volunteers by a river"},
		"fr":   map[string]any{"title": "Grand ménage du printemps", "thanks": "À samedi!", "picture_alt": "Des bénévoles au bord d’une rivière"},
	})
	if form.Picture != nil || form.En.Thanks == nil || *form.En.Thanks != "See you on Saturday!" || form.Fr.PictureAlt == nil {
		t.Errorf("form = %+v", form)
	}
	for _, body := range []map[string]any{
		{"en": map[string]any{"title": "x", "intro": strings.Repeat("a", 8001)}},
		{"en": map[string]any{"title": "x", "thanks": strings.Repeat("a", 1001)}},
		{"fr": map[string]any{"title": "x", "picture_alt": "two\nlines"}},
	} {
		requireError(t, call(t, api, admin, http.MethodPatch, signupFormPath(tenant, form.Id), body), http.StatusUnprocessableEntity, apierror.ValidationFailed)
	}

	// No picture yet.
	requireError(t, publicPicture(t, api, form.Key), http.StatusNotFound, apierror.NotFound)

	// Owners and admins give it one; it is kept without its EXIF.
	picPath := signupFormPath(tenant, form.Id) + "/picture"
	requireError(t, putFormPicture(t, api, staff, picPath, picture(t, 160, 90)), http.StatusForbidden, apierror.PermissionDenied)
	requireError(t, putFormPicture(t, api, admin, picPath, []byte("not a picture")), http.StatusUnprocessableEntity, apierror.ValidationFailed)
	rec := putFormPicture(t, api, admin, picPath, picture(t, 160, 90))
	requireStatus(t, rec, http.StatusOK)
	withPic := decode[oapi.SignupForm](t, rec)
	if withPic.Picture == nil || withPic.Picture.Width != 160 || withPic.Picture.Height != 90 {
		t.Fatalf("picture = %+v", withPic.Picture)
	}
	firstKey := files.FormPictureKey(tenant, withPic.Picture.Id)
	kept, err := testFiles.Get(t.Context(), firstKey)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(kept, []byte{0xFF, 0xD8, 0xFF}) || bytes.Contains(kept, []byte(fictionalGPS)) {
		t.Error("the kept picture still holds its EXIF")
	}

	// The public page has the picture and its descriptions, not the
	// thank-you message; the picture itself is public through the API.
	rec = publicForm(t, api, form.Key)
	requireStatus(t, rec, http.StatusOK)
	page := decode[oapi.PublicSignupForm](t, rec)
	if page.Picture == nil || page.Picture.Id != withPic.Picture.Id || page.En.PictureAlt == nil || *page.En.PictureAlt != "Volunteers by a river" ||
		page.En.Intro == nil || *page.En.Intro != strings.TrimSpace(long) || page.En.Thanks != nil || page.Fr.Thanks != nil {
		t.Errorf("page = %+v", page)
	}
	rec = publicPicture(t, api, form.Key)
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

	// A new picture replaces the old, whose file goes.
	rec = putFormPicture(t, api, admin, picPath, picture(t, 90, 120))
	requireStatus(t, rec, http.StatusOK)
	if p := decode[oapi.SignupForm](t, rec).Picture; p == nil || p.Id == withPic.Picture.Id || p.Width != 90 {
		t.Errorf("second picture = %+v", p)
	}
	if _, err := testFiles.Get(t.Context(), firstKey); err == nil {
		t.Error("the first picture's file is still kept")
	}

	// Signing up and confirming shows the thank-you message, in the
	// person's language.
	requireStatus(t, signUp(t, api, form.Key, map[string]any{
		"first_name": "Léa", "email": "lea@example.test", "language": "fr", "consent": true,
	}), http.StatusAccepted)
	_, token := linkIn(t, waitForMail(t, box, "lea@example.test", 1)[0])
	rec = confirmSignup(t, api, http.MethodPost, token)
	requireStatus(t, rec, http.StatusOK)
	if c := decode[oapi.SignupConfirmation](t, rec); !c.Confirmed || c.Thanks != "À samedi!" {
		t.Errorf("confirmation = %+v", c)
	}

	// Taken away: none on the page, none to fetch. A closed form shows
	// none either.
	rec = call(t, api, admin, http.MethodDelete, picPath, nil)
	requireStatus(t, rec, http.StatusOK)
	if decode[oapi.SignupForm](t, rec).Picture != nil {
		t.Error("the picture is still there")
	}
	requireError(t, publicPicture(t, api, form.Key), http.StatusNotFound, apierror.NotFound)
	requireStatus(t, putFormPicture(t, api, admin, picPath, picture(t, 40, 40)), http.StatusOK)
	requireStatus(t, call(t, api, admin, http.MethodPatch, signupFormPath(tenant, form.Id), map[string]any{"status": "closed"}), http.StatusOK)
	requireError(t, publicPicture(t, api, form.Key), http.StatusNotFound, apierror.NotFound)

	// Another workspace cannot touch it.
	outsider := newPlatformAdmin(t, api)
	other := createTenant(t, api, outsider, "Example Campaign")
	requireError(t, putFormPicture(t, api, outsider, signupFormPath(other.Id, form.Id)+"/picture", picture(t, 40, 40)), http.StatusNotFound, apierror.NotFound)
	requireError(t, call(t, api, outsider, http.MethodDelete, signupFormPath(other.Id, form.Id)+"/picture", nil), http.StatusNotFound, apierror.NotFound)
}
