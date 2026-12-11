package signin

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/riverqueue/river"

	"github.com/Writ-HQ/writ/api/internal/apierror"
	"github.com/Writ-HQ/writ/api/internal/messaging"
	"github.com/Writ-HQ/writ/api/internal/oapi"
	"github.com/Writ-HQ/writ/api/internal/ratelimit"
)

type sentLink struct {
	account         Found
	language, token string
}

// fakeResets keeps the links asked for and the resets that succeeded.
type fakeResets struct {
	links []sentLink
	reset []string
}

func (f *fakeResets) SendLink(_ context.Context, account Found, language, token string) error {
	f.links = append(f.links, sentLink{account, language, token})
	return nil
}

func (f *fakeResets) Reset(_ context.Context, subject, language string, change func() error) error {
	if err := change(); err != nil {
		return err
	}
	f.reset = append(f.reset, subject+" "+language)
	return nil
}

func resetHarness(t *testing.T) (*harness, *fakeResets) {
	h, r := newHarness(t), &fakeResets{}
	h.s.resets = r
	return h, r
}

// link asks for a link and returns its token.
func (h *harness) link(r *fakeResets, login string) string {
	h.t.Helper()
	before := len(r.links)
	if err := h.s.RequestReset(context.Background(), addr, login, "fr"); err != nil {
		h.t.Fatalf("request: %v", err)
	}
	if len(r.links) != before+1 {
		h.t.Fatalf("%d links, want one more than %d", len(r.links), before)
	}
	return r.links[before].token
}

func TestResetAPassword(t *testing.T) {
	ctx := context.Background()
	h, r := resetHarness(t)
	token := h.link(r, withApp)
	if l := r.links[0]; l.account.ID != "u-2" || l.account.Email != withApp || l.language != "fr" {
		t.Fatalf("link = %+v", l)
	}
	rules, err := h.s.CheckReset(ctx, addr, token)
	if err != nil || rules.MinLength != 8 || !rules.Symbol {
		t.Fatalf("rules = %+v, %v", rules, err)
	}
	// A password Zitadel refuses leaves the link good.
	wantErr(t, h.s.ResetPassword(ctx, addr, token, "short", "en"), ErrPasswordRules)
	if len(r.reset) != 0 {
		t.Fatal("recorded a reset that did not happen")
	}
	if err := h.s.ResetPassword(ctx, addr, token, "Another-pass-2!", "en"); err != nil {
		t.Fatal(err)
	}
	if h.z.users[withApp].password != "Another-pass-2!" || len(r.reset) != 1 || r.reset[0] != "u-2 en" {
		t.Fatalf("password %q, resets %v", h.z.users[withApp].password, r.reset)
	}
	// Once only.
	wantErr(t, h.s.ResetPassword(ctx, addr, token, "Another-pass-3!", "en"), ErrExpired)
	// It signed nobody in, and the second step is still asked for.
	if h.z.finished != 0 || len(h.z.sessions) != 0 {
		t.Fatal("a reset started a session")
	}
	step, err := h.password(h.start(withApp).State, "Another-pass-2!")
	wantNext(t, step, err, NextCode)
}

func TestResetLinksExpireAndAreReplaced(t *testing.T) {
	ctx := context.Background()
	h, r := resetHarness(t)
	first := h.link(r, pwOnly)
	second := h.link(r, pwOnly)
	wantErr(t, h.s.ResetPassword(ctx, addr, first, "Another-pass-2!", "en"), ErrExpired)
	h.clock = h.clock.Add(ResetLifetime)
	_, err := h.s.CheckReset(ctx, addr, second)
	wantErr(t, err, ErrExpired)
	wantErr(t, h.s.ResetPassword(ctx, addr, second, "Another-pass-2!", "en"), ErrExpired)
}

// The answer is the same for every address, and takes as long.
func TestResetSaysNothingOfAccounts(t *testing.T) {
	h, r := resetHarness(t)
	h.z.users["locked@example.org"] = &fakeUser{id: "u-6", locked: true, methods: []string{methodPassword}}
	h.z.users["unverified@example.org"] = &fakeUser{id: "u-7", unverified: true, methods: []string{methodPassword}}
	h.z.users["passkey@example.org"] = &fakeUser{id: "u-8", methods: []string{methodPasskey}}
	for _, login := range []string{"nobody@example.org", "locked@example.org", "unverified@example.org", "passkey@example.org", pwOnly} {
		h.slept = 0
		if err := h.s.RequestReset(context.Background(), addr, login, "en"); err != nil {
			t.Fatalf("%s: %v", login, err)
		}
		if h.slept < resetFloor-100*time.Millisecond {
			t.Errorf("%s: waited %v", login, h.slept)
		}
	}
	if len(r.links) != 1 || r.links[0].account.ID != "u-1" {
		t.Fatalf("links = %+v", r.links)
	}
}

func TestResetTokensAndStatesAreNotEachOther(t *testing.T) {
	ctx := context.Background()
	h, r := resetHarness(t)
	token := h.link(r, pwOnly)
	if _, err := h.password(token, pw); !errors.Is(err, ErrInvalid) {
		t.Fatalf("a link as a sign-in's state: %v", err)
	}
	state := h.start(pwOnly).State
	if err := h.s.ResetPassword(ctx, addr, state, "Another-pass-2!", "en"); !errors.Is(err, ErrExpired) {
		t.Fatalf("a sign-in's state as a link: %v", err)
	}
	// What a job holds is not a link.
	sealed, err := h.s.sealer.sealLink(token)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.s.CheckReset(ctx, addr, sealed); !errors.Is(err, ErrExpired) {
		t.Fatalf("a job's token as a link: %v", err)
	}
}

type limitScope struct {
	refuse string
	seen   []string
}

func (l *limitScope) Allow(_ context.Context, scope, _ string, _ ratelimit.Limit) (ratelimit.Decision, error) {
	l.seen = append(l.seen, scope)
	return ratelimit.Decision{Allowed: scope != l.refuse, RetryAfter: time.Minute}, nil
}

func TestResetIsLimited(t *testing.T) {
	h, r := resetHarness(t)
	h.s.limiter = &limitScope{refuse: "signin_reset"}
	var limited *LimitedError
	for _, login := range []string{pwOnly, "nobody@example.org"} {
		if err := h.s.RequestReset(context.Background(), addr, login, "en"); !errors.As(err, &limited) {
			t.Fatalf("%s: %v", login, err)
		}
	}
	if len(r.links) != 0 {
		t.Fatal("sent a link past the limit")
	}
}

func TestResetHandlers(t *testing.T) {
	ctx := context.Background()
	hs, r := resetHarness(t)
	h := NewHandler(hs.s, clientKey)
	ask := func(key, login string) oapi.RequestPasswordResetResponseObject {
		got, err := h.RequestPasswordReset(ctx, oapi.RequestPasswordResetRequestObject{
			Params: oapi.RequestPasswordResetParams{WritSignInKey: key},
			Body:   &oapi.PasswordResetRequest{LoginName: login, Language: "en"}})
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	if got, ok := ask("wrong", pwOnly).(oapi.RequestPasswordReset404JSONResponse); !ok || got.Code != apierror.NotFound {
		t.Fatalf("a wrong key = %#v", got)
	}
	for _, login := range []string{pwOnly, "nobody@example.org"} {
		if _, ok := ask(clientKey, login).(oapi.RequestPasswordReset204Response); !ok {
			t.Fatalf("%s was not accepted", login)
		}
	}
	set := func(token, password string) oapi.ResetPasswordResponseObject {
		got, err := h.ResetPassword(ctx, oapi.ResetPasswordRequestObject{
			Params: oapi.ResetPasswordParams{WritSignInKey: clientKey},
			Body:   &oapi.PasswordReset{Token: token, Password: password, Language: "en"}})
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	if got, ok := set(r.links[0].token, "short").(oapi.ResetPassword422JSONResponse); !ok || got.Code != apierror.PasswordNotAccepted {
		t.Fatalf("a short password = %#v", got)
	}
	if got, ok := set("not-a-link", "Another-pass-2!").(oapi.ResetPassword400JSONResponse); !ok || got.Code != apierror.SignInExpired {
		t.Fatalf("a wrong link = %#v", got)
	}
	if _, ok := set(r.links[0].token, "Another-pass-2!").(oapi.ResetPassword204Response); !ok {
		t.Fatal("the reset was refused")
	}
	// A server that sends no email says so.
	hs.s.resets = nil
	if got, ok := ask(clientKey, pwOnly).(oapi.RequestPasswordReset503JSONResponse); !ok || got.Code != apierror.ProviderNotConfigured {
		t.Fatalf("without email = %#v", got)
	}
}

type addresses map[uuid.UUID]string

func (a addresses) Address(_ context.Context, id uuid.UUID) (string, error) { return a[id], nil }

type outbox struct {
	sent []messaging.Email
	err  error
}

func (o *outbox) Send(_ context.Context, e messaging.Email) (string, error) {
	o.sent = append(o.sent, e)
	return "id", o.err
}

func TestResetLinkWorker(t *testing.T) {
	ctx := context.Background()
	h, r := resetHarness(t)
	token := h.link(r, pwOnly)
	sealed, err := h.s.sealer.sealLink(token)
	if err != nil {
		t.Fatal(err)
	}
	who, nobody := uuid.New(), uuid.New()
	box := &outbox{}
	w, err := NewResetLinkWorker(addresses{who: pwOnly}, messaging.Mailer{Sender: box, From: "mail@example.org", WebURL: "https://app.example.org"}, make([]byte, 32)) //nolint:gosec // a fictional key
	if err != nil {
		t.Fatal(err)
	}
	w.now = func() time.Time { return h.clock }
	work := func(id uuid.UUID, sealed string) error {
		return w.Work(ctx, &river.Job[ResetLinkArgs]{Args: ResetLinkArgs{UserID: id, Language: "fr", Sealed: sealed}})
	}
	if err := work(who, sealed); err != nil {
		t.Fatal(err)
	}
	// Both languages, French first, each with its own link, untracked.
	e := box.sent[0]
	fr, en := "https://app.example.org/fr/reset-password#"+token, "https://app.example.org/en/reset-password#"+token
	if e.To != pwOnly || !strings.HasPrefix(e.Subject, "Choisissez") || strings.Index(e.Text, fr) > strings.Index(e.Text, en) || !strings.Contains(e.Text, fr) {
		t.Fatalf("email = %q\n%s", e.Subject, e.Text)
	}
	if strings.Count(e.HTML, "<a ") != strings.Count(e.HTML, "<a ses:no-track ") || !strings.Contains(e.HTML, token) {
		t.Fatal("a link could be tracked, or is missing")
	}
	if err := work(nobody, sealed); err != nil || len(box.sent) != 1 {
		t.Fatalf("no address: %v, %d sent", err, len(box.sent))
	}
	// The link itself, unsealed, is refused: a job never holds one.
	if err := work(who, token); err == nil || len(box.sent) != 1 {
		t.Fatalf("an unsealed link: %v", err)
	}
	h.clock = h.clock.Add(ResetLifetime)
	if err := work(who, sealed); err != nil || len(box.sent) != 1 {
		t.Fatalf("too late: %v, %d sent", err, len(box.sent))
	}
	// Without the key, the job waits for a worker with it.
	keyless, err := NewResetLinkWorker(addresses{}, messaging.Mailer{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := keyless.Work(ctx, &river.Job[ResetLinkArgs]{}); err == nil {
		t.Fatal("worked without a key")
	}
}

func TestPasswordChangedWorker(t *testing.T) {
	who := uuid.New()
	box := &outbox{}
	w := &PasswordChangedWorker{Users: addresses{who: pwOnly}, Mailer: messaging.Mailer{Sender: box, From: "mail@example.org", WebURL: "https://app.example.org"}}
	if err := w.Work(context.Background(), &river.Job[PasswordChangedArgs]{Args: PasswordChangedArgs{UserID: who, Language: "en"}}); err != nil {
		t.Fatal(err)
	}
	if e := box.sent[0]; e.To != pwOnly || !strings.HasPrefix(e.Subject, "Your Writ password was changed") || !strings.Contains(e.Text, "https://app.example.org/en/forgot-password") {
		t.Fatalf("email = %+v", e)
	}
}

func TestParseStateKey(t *testing.T) {
	if k, err := ParseStateKey(""); k != nil || err != nil {
		t.Fatalf("unset = %v, %v", k, err)
	}
	if _, err := ParseStateKey("c2hvcnQ="); err == nil {
		t.Fatal("a short key was accepted")
	}
}
