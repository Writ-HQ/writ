package signin

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/riverqueue/river"

	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/messaging"
)

// notices records what ChangeAs was asked to record: only changes that
// were made, as the real one commits the event only with the change.
type notices struct {
	told []string
	err  error
}

func (n *notices) ChangeAs(_ context.Context, subject string, added bool, method string, change func() error) error {
	if n.err != nil {
		return n.err
	}
	if err := change(); err != nil {
		return err
	}
	verb := "removed"
	if added {
		verb = "added"
	}
	n.told = append(n.told, subject+" "+verb+" "+method)
	return nil
}

func (h *harness) withNotices() *notices {
	n := &notices{}
	h.s.notices = n
	return n
}

func told(t *testing.T, n *notices, want ...string) {
	t.Helper()
	if strings.Join(n.told, "; ") != strings.Join(want, "; ") {
		t.Fatalf("told = %q, want %q", n.told, want)
	}
}

// A second step added while signing in is recorded and told, once it is
// added (decision 0069).
func TestSetupIsTold(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t)
	n := h.withNotices()
	setup, err := h.s.StartSetup(ctx, addr, h.setupStep().State, MethodApp)
	if err != nil {
		t.Fatal(err)
	}
	_, err = h.s.FinishSetup(ctx, addr, setup.State, "000000", nil)
	wantErr(t, err, ErrCode)
	told(t, n)
	done, err := h.s.FinishSetup(ctx, addr, setup.State, "246810", nil)
	wantNext(t, done, err, NextDone)
	told(t, n, "u-1 added authenticator_app")

	h = newHarness(t)
	n = h.withNotices()
	setup, err = h.s.StartSetup(ctx, addr, h.setupStep().State, MethodPasskey)
	if err != nil {
		t.Fatal(err)
	}
	_, err = h.s.FinishSetup(ctx, addr, setup.State, "", map[string]any{"id": "other"})
	wantErr(t, err, ErrFailed)
	step, err := h.s.FinishSetup(ctx, addr, setup.State, "", map[string]any{"id": "cred-1"})
	wantNext(t, step, err, NextPasskey)
	told(t, n, "u-1 added passkey")
}

// A disabled account adds nothing: the sign-in is over.
func TestSetupOfADisabledAccount(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t)
	n := h.withNotices()
	n.err = auth.ErrAccountDisabled
	setup, err := h.s.StartSetup(ctx, addr, h.setupStep().State, MethodApp)
	if err != nil {
		t.Fatal(err)
	}
	_, err = h.s.FinishSetup(ctx, addr, setup.State, "246810", nil)
	wantErr(t, err, ErrExpired)
	if has(h.z.users[pwOnly].methods, methodTOTP) {
		t.Fatal("the app was added")
	}
}

// Connecting a Google account while signing in is told, naming Google.
func TestConnectIsTold(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t)
	n := h.withNotices()
	step, err := h.provider(Google, googleID)
	unlinked := wantNext(t, step, err, NextProviderUnlinked).State
	step, err = h.s.StartConnect(ctx, addr, unlinked, authReq, withApp)
	step = wantNext(t, step, err, NextPassword)
	step, err = h.password(step.State, pw)
	step = wantNext(t, step, err, NextCode)
	told(t, n)
	step, err = h.s.Code(ctx, addr, step.State, "123456")
	wantNext(t, step, err, NextDone)
	told(t, n, "u-2 added google")
}

// An account being created is not told of its own first second step,
// and without Notices nothing is recorded.
func TestAddedSkipsSignUps(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t)
	n := h.withNotices()
	made := 0
	change := func() error { made++; return nil }
	if err := h.s.added(ctx, state{UserID: "u-9", SignUp: uuid.NewString()}, string(MethodApp), change); err != nil {
		t.Fatal(err)
	}
	told(t, n)
	h.s.notices = nil
	if err := h.s.added(ctx, state{UserID: "u-9"}, string(MethodApp), change); err != nil || made != 2 {
		t.Fatalf("without notices: %v, made %d", err, made)
	}
}

type contacts map[uuid.UUID][2]string

func (c contacts) Contact(_ context.Context, id uuid.UUID) (string, string, error) {
	return c[id][0], c[id][1], nil
}

func TestMethodChangedWorker(t *testing.T) {
	ctx := context.Background()
	en, fr, none := uuid.New(), uuid.New(), uuid.New()
	box := &outbox{}
	w := &MethodChangedWorker{
		Users:  contacts{en: {pwOnly, "en"}, fr: {withApp, "fr-CA"}, none: {"", "en"}},
		Mailer: messaging.Mailer{Sender: box, From: "mail@example.org", WebURL: "https://app.example.org"},
	}
	work := func(id uuid.UUID, added bool, method string) {
		t.Helper()
		if err := w.Work(ctx, &river.Job[MethodChangedArgs]{Args: MethodChangedArgs{UserID: id, Added: added, Method: method}}); err != nil {
			t.Fatal(err)
		}
	}
	work(en, true, string(MethodPasskey))
	if e := box.sent[0]; e.To != pwOnly || !strings.HasPrefix(e.Subject, "A way to sign in was added") ||
		!strings.Contains(e.Text, "a passkey") || !strings.Contains(e.Text, "https://app.example.org/en/app/settings/sign-in") {
		t.Fatalf("email = %+v", e)
	}
	work(fr, false, string(Google))
	if e := box.sent[1]; e.To != withApp || !strings.HasPrefix(e.Subject, "Une façon de vous connecter a été retirée") ||
		!strings.Contains(e.Text, "un compte Google") || !strings.Contains(e.Text, "https://app.example.org/fr/app/settings/sign-in") {
		t.Fatalf("email = %+v", e)
	}
	// No address (or a disabled account): nothing to send.
	work(none, true, string(MethodApp))
	if len(box.sent) != 2 {
		t.Fatalf("sent %d", len(box.sent))
	}
	box.err = messaging.ErrRejected
	err := w.Work(ctx, &river.Job[MethodChangedArgs]{Args: MethodChangedArgs{UserID: en, Added: true, Method: "passkey"}})
	var cancel *river.JobCancelError
	if !errors.As(err, &cancel) {
		t.Fatalf("a rejected address: %v", err)
	}
}

// Every method is named in both languages; one Writ does not know yet
// is still a whole sentence.
func TestMethodChangedWords(t *testing.T) {
	methods := []string{string(MethodPasskey), string(MethodApp), string(MethodSecurityKey), string(MethodProvider), string(Google), string(Microsoft), string(Facebook)}
	for _, language := range []string{"en", "fr"} {
		for _, m := range methods {
			if _, ok := methodNames[language][m]; !ok {
				t.Errorf("%s has no %s name", m, language)
			}
		}
	}
	for _, added := range []bool{true, false} {
		words := methodChangedWords(added, "something_new")
		if !strings.Contains(words["en"].Paragraphs[1], ": a way to sign in.") || !strings.Contains(words["fr"].Paragraphs[1], " : une façon de vous connecter.") {
			t.Fatalf("unknown method: %q / %q", words["en"].Paragraphs[1], words["fr"].Paragraphs[1])
		}
		if words["en"].Subject == words["fr"].Subject || words["en"].Button == "" || words["fr"].Button == "" {
			t.Fatalf("words = %+v", words)
		}
	}
}
