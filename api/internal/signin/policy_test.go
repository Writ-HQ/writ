package signin

import (
	"errors"
	"testing"
	"time"
)

func TestComplete(t *testing.T) {
	now := time.Date(2026, 12, 11, 15, 0, 0, 0, time.UTC)
	forced := Settings{ForceMFA: true, PasswordCheck: 240 * time.Hour, SecondFactorCheck: 18 * time.Hour, MultiFactorCheck: 12 * time.Hour,
		ProviderCheck: 240 * time.Hour}
	open := forced
	open.ForceMFA = false
	localOnly := open
	localOnly.ForceMFALocalOnly = true
	recent, old := now.Add(-time.Minute), now.Add(-13*time.Hour)

	for _, c := range []struct {
		name string
		f    Factors
		s    Settings
		want bool
	}{
		{"nothing", Factors{}, open, false},
		{"password, MFA not forced", Factors{Password: recent}, open, true},
		{"password, MFA forced", Factors{Password: recent}, forced, false},
		{"password and app", Factors{Password: recent, TOTP: recent}, forced, true},
		{"password and security key", Factors{Password: recent, WebAuthn: recent}, forced, true},
		{"app alone", Factors{TOTP: recent}, open, false},
		{"passkey that verified the user", Factors{WebAuthn: recent, UserVerified: true}, forced, true},
		{"passkey without verification", Factors{WebAuthn: recent}, forced, false},
		{"passkey past its lifetime", Factors{WebAuthn: old, UserVerified: true}, forced, false},
		{"password past its lifetime", Factors{Password: now.Add(-241 * time.Hour), TOTP: recent}, forced, false},
		{"emailed code", Factors{Password: recent, OTPEmail: recent}, forced, false},
		{"text message code", Factors{Password: recent, OTPSMS: recent}, forced, false},
		{"provider, MFA not forced", Factors{Intent: recent}, open, true},
		{"provider, MFA forced", Factors{Intent: recent}, forced, false},
		{"provider, MFA forced for local users", Factors{Intent: recent}, localOnly, false},
		{"provider and app", Factors{Intent: recent, TOTP: recent}, forced, true},
		{"provider and security key", Factors{Intent: recent, WebAuthn: recent}, forced, true},
		{"provider past its lifetime", Factors{Intent: now.Add(-241 * time.Hour), TOTP: recent}, forced, false},
		{"zero lifetime", Factors{Password: recent}, Settings{}, false},
	} {
		if got := complete(c.f, c.s, now); got != c.want {
			t.Errorf("%s: complete = %v, want %v", c.name, got, c.want)
		}
	}
}

func TestSealer(t *testing.T) {
	now := time.Date(2026, 12, 11, 15, 0, 0, 0, time.UTC)
	a, _ := newSealer(make([]byte, 32))
	other := make([]byte, 32)
	other[0] = 1
	b, _ := newSealer(other)
	sealed, err := a.seal(state{AuthRequest: "ar-1", Step: stepFirst, Expires: now.Add(Lifetime)})
	if err != nil {
		t.Fatal(err)
	}
	if st, err := a.open(sealed, now); err != nil || st.AuthRequest != "ar-1" {
		t.Fatalf("open = %+v, %v", st, err)
	}
	if _, err := b.open(sealed, now); !errors.Is(err, errState) {
		t.Fatalf("another key opened it: %v", err)
	}
	if _, err := a.open(sealed, now.Add(Lifetime)); !errors.Is(err, errState) {
		t.Fatalf("expired state opened: %v", err)
	}
	if _, err := newSealer(make([]byte, 16)); err == nil {
		t.Fatal("short key accepted")
	}
}
