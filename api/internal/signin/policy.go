package signin

import "time"

// Methods as Zitadel names them (GET /v2/users/{id}/authentication_methods).
const (
	methodPassword = "AUTHENTICATION_METHOD_TYPE_PASSWORD"
	methodPasskey  = "AUTHENTICATION_METHOD_TYPE_PASSKEY"
	methodTOTP     = "AUTHENTICATION_METHOD_TYPE_TOTP"
	methodU2F      = "AUTHENTICATION_METHOD_TYPE_U2F"
)

func has(methods []string, m string) bool {
	for _, x := range methods {
		if x == m {
			return true
		}
	}
	return false
}

// within reports whether a factor verified at t is still valid at now for
// lifetime. A factor never verified, or a lifetime of zero, is not.
func within(t time.Time, lifetime time.Duration, now time.Time) bool {
	return !t.IsZero() && lifetime > 0 && !now.After(t.Add(lifetime))
}

// complete decides whether a session may finish the sign-in (decision
// 0069). Zitadel's CreateCallback does not apply Force MFA itself
// (infra/zitadel/local/session-check.py), so this is where it is applied:
//
//   - a passkey that verified the user, within the multi-factor lifetime;
//   - or a password with an authenticator app or a security key, each
//     within its lifetime;
//   - or a password alone, only when the instance does not force MFA.
//
// Codes sent by email or text message never count: Writ does not offer
// them as a second step.
func complete(f Factors, s Settings, now time.Time) bool {
	if f.UserVerified && within(f.WebAuthn, s.MultiFactorCheck, now) {
		return true
	}
	if !within(f.Password, s.PasswordCheck, now) {
		return false
	}
	if within(f.TOTP, s.SecondFactorCheck, now) || within(f.WebAuthn, s.SecondFactorCheck, now) {
		return true
	}
	return !s.ForceMFA && !s.ForceMFALocalOnly
}
