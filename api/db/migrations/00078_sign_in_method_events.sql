-- +goose Up

-- A person adds or removes a passkey, a security key or an authenticator
-- app in Settings (decision 0069, phase 2b). metadata says which kind.
ALTER TABLE security_events DROP CONSTRAINT security_events_event_type_check;
ALTER TABLE security_events ADD CONSTRAINT security_events_event_type_check
	CHECK (event_type IN (
		'user.provisioned',
		'profile.email_changed',
		'auth.mfa_required',
		'account.disabled',
		'account.enabled',
		'platform_admin.granted',
		'platform_admin.revoked',
		'sign_in_method.added',
		'sign_in_method.removed'
	));

-- +goose Down
-- Fails while sign_in_method events exist; they are append-only.
ALTER TABLE security_events DROP CONSTRAINT security_events_event_type_check;
ALTER TABLE security_events ADD CONSTRAINT security_events_event_type_check
	CHECK (event_type IN (
		'user.provisioned',
		'profile.email_changed',
		'auth.mfa_required',
		'account.disabled',
		'account.enabled',
		'platform_admin.granted',
		'platform_admin.revoked'
	));
