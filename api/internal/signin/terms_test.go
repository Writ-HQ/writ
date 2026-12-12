package signin

import (
	"context"
	"errors"
	"testing"
	"time"
)

type termsRecord struct {
	subject, name, language, version string
	at                               time.Time
}

type fakeTerms struct {
	records []termsRecord
	fail    bool
}

func (f *fakeTerms) Accepted(_ context.Context, subject, name, language, version string, at time.Time) error {
	if f.fail {
		return errors.New("the database is down")
	}
	f.records = append(f.records, termsRecord{subject, name, language, version, at})
	return nil
}

// An account made with a password keeps the terms its owner agreed to
// (decision 0074), once Zitadel has it and not before.
func TestTermsAreRecordedWithAPasswordAccount(t *testing.T) {
	ctx := context.Background()
	h, f := signUpHarness(t)
	terms := &fakeTerms{}
	h.s.terms = terms
	state := h.signUp(newcomer)
	state, _, err := h.s.SignUpCode(ctx, addr, state, f.last.Code)
	if err != nil {
		t.Fatal(err)
	}
	if len(terms.records) != 0 {
		t.Fatal("recorded before the account exists")
	}
	step, err := h.s.FinishSignUp(ctx, addr, state, pw)
	wantNext(t, step, err, NextSetupRequired)
	want := termsRecord{subject: h.z.users[newcomer].id, name: "Robin Example", language: "fr", version: testTerms, at: h.clock}
	if len(terms.records) != 1 || terms.records[0] != want {
		t.Fatalf("records = %+v, want %+v", terms.records, want)
	}
}

func TestTermsAreRecordedWithAProviderAccount(t *testing.T) {
	ctx := context.Background()

	t.Run("an address Google verified", func(t *testing.T) {
		h, _ := signUpHarness(t)
		terms := &fakeTerms{}
		h.s.terms = terms
		step, err := h.provider(Google, googleID)
		step = wantNext(t, step, err, NextProviderUnlinked)
		made, err := h.s.StartProviderSignUp(ctx, addr, step.State, "", account(gmail))
		wantNext(t, made, err, NextSetupRequired)
		if len(terms.records) != 1 || terms.records[0].subject != h.z.users[gmail].id || terms.records[0].version != testTerms {
			t.Fatalf("records = %+v", terms.records)
		}
	})

	t.Run("an address proved with a code", func(t *testing.T) {
		h, f := signUpHarness(t)
		terms := &fakeTerms{}
		h.s.terms = terms
		step, err := h.provider(Facebook, facebookID)
		step = wantNext(t, step, err, NextProviderUnlinked)
		step, err = h.s.StartProviderSignUp(ctx, addr, step.State, "", account(gmail))
		step = wantNext(t, step, err, NextEmailCode)
		if len(terms.records) != 0 {
			t.Fatal("recorded before the account exists")
		}
		made, err := h.s.ProviderSignUpCode(ctx, addr, step.State, f.last.Code)
		wantNext(t, made, err, NextSetupRequired)
		if len(terms.records) != 1 || terms.records[0].subject != h.z.users[gmail].id {
			t.Fatalf("records = %+v", terms.records)
		}
	})
}

// The account exists at Zitadel by then: a failure to record is logged,
// and its owner still finishes signing in.
func TestTermsFailureDoesNotStrandTheAccount(t *testing.T) {
	ctx := context.Background()
	h, f := signUpHarness(t)
	h.s.terms = &fakeTerms{fail: true}
	state := h.signUp(newcomer)
	state, _, err := h.s.SignUpCode(ctx, addr, state, f.last.Code)
	if err != nil {
		t.Fatal(err)
	}
	step, err := h.s.FinishSignUp(ctx, addr, state, pw)
	wantNext(t, step, err, NextSetupRequired)
}
