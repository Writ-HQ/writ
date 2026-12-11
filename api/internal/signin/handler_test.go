package signin

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Writ-HQ/writ/api/internal/apierror"
	"github.com/Writ-HQ/writ/api/internal/oapi"
)

const clientKey = "a-fictional-client-key-of-32-chars-or-more"

func start(h *Handler, key, login string, address *string) oapi.StartSignInResponseObject {
	r, err := h.StartSignIn(context.Background(), oapi.StartSignInRequestObject{
		Params: oapi.StartSignInParams{WritSignInKey: key, WritClientAddress: address},
		Body:   &oapi.StartSignInJSONRequestBody{AuthRequestId: authReq, LoginName: login},
	})
	if err != nil {
		panic(err)
	}
	return r
}

func TestHandlerNeedsTheClientKey(t *testing.T) {
	h := NewHandler(newHarness(t).s, clientKey)
	for _, key := range []string{"", "wrong", clientKey + "x"} {
		r, ok := start(h, key, withApp, nil).(oapi.StartSignIn404JSONResponse)
		if !ok || r.Code != apierror.NotFound {
			t.Fatalf("key %q: %#v", key, r)
		}
	}
	if _, ok := start(h, clientKey, withApp, nil).(oapi.StartSignIn200JSONResponse); !ok {
		t.Fatal("the right key was refused")
	}
}

func TestHandlerWithoutService(t *testing.T) {
	for _, h := range []*Handler{nil, NewHandler(nil, "")} {
		r, ok := start(h, clientKey, withApp, nil).(oapi.StartSignIn503JSONResponse)
		if !ok || r.Code != apierror.ProviderNotConfigured {
			t.Fatalf("%#v", r)
		}
	}
}

func TestHandlerSteps(t *testing.T) {
	hs := newHarness(t)
	h := NewHandler(hs.s, clientKey)
	ctx := context.Background()
	params := oapi.CheckSignInPasswordParams{WritSignInKey: clientKey}

	first := start(h, clientKey, withApp, nil).(oapi.StartSignIn200JSONResponse)
	if first.Next != oapi.SignInNextPassword || first.State == nil || first.PasswordAllowed != nil {
		t.Fatalf("first = %+v", first)
	}
	wrong, _ := h.CheckSignInPassword(ctx, oapi.CheckSignInPasswordRequestObject{Params: params,
		Body: &oapi.CheckSignInPasswordJSONRequestBody{State: *first.State, Password: "wrong"}})
	if r, ok := wrong.(oapi.CheckSignInPassword400JSONResponse); !ok || r.Code != apierror.SignInFailed {
		t.Fatalf("wrong password = %#v", wrong)
	}
	ok, _ := h.CheckSignInPassword(ctx, oapi.CheckSignInPasswordRequestObject{Params: params,
		Body: &oapi.CheckSignInPasswordJSONRequestBody{State: *first.State, Password: pw}})
	code := ok.(oapi.CheckSignInPassword200JSONResponse)
	if code.Next != oapi.SignInNextCode {
		t.Fatalf("after the password = %+v", code)
	}
	cp := oapi.CheckSignInCodeParams{WritSignInKey: clientKey}
	bad, _ := h.CheckSignInCode(ctx, oapi.CheckSignInCodeRequestObject{Params: cp,
		Body: &oapi.CheckSignInCodeJSONRequestBody{State: *code.State, Code: "000000"}})
	if r, ok := bad.(oapi.CheckSignInCode400JSONResponse); !ok || r.Code != apierror.WrongCode {
		t.Fatalf("wrong code = %#v", bad)
	}
	done, _ := h.CheckSignInCode(ctx, oapi.CheckSignInCodeRequestObject{Params: cp,
		Body: &oapi.CheckSignInCodeJSONRequestBody{State: *code.State, Code: "123456"}})
	d := done.(oapi.CheckSignInCode200JSONResponse)
	if d.Next != oapi.SignInNextDone || d.CallbackUrl == nil || d.State != nil {
		t.Fatalf("done = %+v", d)
	}

	expired, _ := h.CheckSignInPassword(ctx, oapi.CheckSignInPasswordRequestObject{Params: params,
		Body: &oapi.CheckSignInPasswordJSONRequestBody{State: "nope", Password: pw}})
	if r, ok := expired.(oapi.CheckSignInPassword400JSONResponse); !ok || r.Code != apierror.SignInExpired {
		t.Fatalf("expired = %#v", expired)
	}

	hs.z.requests[authReq] = true // the first sign-in used it up
	passkey := start(h, clientKey, withPass, nil).(oapi.StartSignIn200JSONResponse)
	if passkey.Next != oapi.SignInNextPasskey || passkey.PasswordAllowed == nil || !*passkey.PasswordAllowed || passkey.WebauthnOptions == nil {
		t.Fatalf("passkey = %+v", passkey)
	}
}

func TestHandlerOutcomes(t *testing.T) {
	ctx := context.Background()
	h := NewHandler(newHarness(t).s, clientKey)
	addr := "203.0.113.9"
	for _, c := range []struct {
		err    error
		status int
		code   apierror.Code
	}{
		{ErrLockedOut, 403, apierror.SignInLocked},
		{ErrInvalid, 422, apierror.ValidationFailed},
		{ErrUnavailable, 503, apierror.ServiceUnavailable},
		{&LimitedError{RetryAfter: 1500 * time.Millisecond}, 429, apierror.RateLimited},
	} {
		r := h.run(ctx, clientKey, &addr, func(a string) (Step, error) {
			if a != addr {
				t.Fatalf("address = %q", a)
			}
			return Step{}, c.err
		})
		if r.status != c.status || r.body.Code != c.code {
			t.Errorf("%v: %d %s", c.err, r.status, r.body.Code)
		}
		if c.status == 429 && (r.retryAfter == nil || *r.retryAfter != 2) {
			t.Errorf("retry after = %v", r.retryAfter)
		}
	}
	boom := errors.New("boom")
	if r := h.run(ctx, clientKey, nil, func(string) (Step, error) { return Step{}, boom }); r.status != 500 || !errors.Is(r.err, boom) {
		t.Fatalf("unexpected error = %+v", r)
	}
	if _, err := h.StartSignIn(ctx, oapi.StartSignInRequestObject{Params: oapi.StartSignInParams{WritSignInKey: clientKey}}); err != nil {
		t.Fatal(err)
	}
}

func TestHandlerSetup(t *testing.T) {
	hs := newHarness(t)
	h := NewHandler(hs.s, clientKey)
	ctx := context.Background()
	state := hs.setupStep().State

	sp := oapi.StartSignInSetupParams{WritSignInKey: clientKey}
	r, _ := h.StartSignInSetup(ctx, oapi.StartSignInSetupRequestObject{Params: sp,
		Body: &oapi.StartSignInSetupJSONRequestBody{State: state, Method: oapi.SignInSetupMethodAuthenticatorApp}})
	app, ok := r.(oapi.StartSignInSetup200JSONResponse)
	if !ok || app.TotpUri == nil || app.TotpSecret == nil || app.WebauthnCreationOptions != nil || app.Method != oapi.SignInSetupMethodAuthenticatorApp {
		t.Fatalf("app = %#v", r)
	}
	r, _ = h.StartSignInSetup(ctx, oapi.StartSignInSetupRequestObject{Params: sp,
		Body: &oapi.StartSignInSetupJSONRequestBody{State: state, Method: oapi.SignInSetupMethodPasskey}})
	if key, ok := r.(oapi.StartSignInSetup200JSONResponse); !ok || key.WebauthnCreationOptions == nil || key.TotpUri != nil {
		t.Fatalf("passkey = %#v", r)
	}
	r, _ = h.StartSignInSetup(ctx, oapi.StartSignInSetupRequestObject{Params: oapi.StartSignInSetupParams{WritSignInKey: "wrong"},
		Body: &oapi.StartSignInSetupJSONRequestBody{State: state, Method: oapi.SignInSetupMethodPasskey}})
	if _, ok := r.(oapi.StartSignInSetup404JSONResponse); !ok {
		t.Fatalf("wrong key = %#v", r)
	}
	r, _ = h.StartSignInSetup(ctx, oapi.StartSignInSetupRequestObject{Params: sp})
	if _, ok := r.(oapi.StartSignInSetup400JSONResponse); !ok {
		t.Fatalf("no body = %#v", r)
	}

	fp := oapi.FinishSignInSetupParams{WritSignInKey: clientKey}
	wrong := "000000"
	f, _ := h.FinishSignInSetup(ctx, oapi.FinishSignInSetupRequestObject{Params: fp,
		Body: &oapi.FinishSignInSetupJSONRequestBody{State: app.State, Code: &wrong}})
	if e, ok := f.(oapi.FinishSignInSetup400JSONResponse); !ok || e.Code != apierror.WrongCode {
		t.Fatalf("wrong code = %#v", f)
	}
	code := "246810"
	f, _ = h.FinishSignInSetup(ctx, oapi.FinishSignInSetupRequestObject{Params: fp,
		Body: &oapi.FinishSignInSetupJSONRequestBody{State: app.State, Code: &code}})
	if d, ok := f.(oapi.FinishSignInSetup200JSONResponse); !ok || d.Next != oapi.SignInNextDone || d.CallbackUrl == nil {
		t.Fatalf("done = %#v", f)
	}
	f, _ = h.FinishSignInSetup(ctx, oapi.FinishSignInSetupRequestObject{Params: fp})
	if _, ok := f.(oapi.FinishSignInSetup400JSONResponse); !ok {
		t.Fatalf("no body = %#v", f)
	}
}

func TestVisitor(t *testing.T) {
	for in, want := range map[string]string{"203.0.113.7": "203.0.113.7", "2001:db8::1": "2001:db8::1", "not an address": "unknown", "": "unknown"} {
		if got := visitor(&in); got != want {
			t.Errorf("visitor(%q) = %q", in, got)
		}
	}
	if visitor(nil) != "unknown" {
		t.Error("nil address")
	}
}
