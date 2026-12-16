-- Signing out everywhere (decision 0069) is recorded as a security event,
-- sessions.ended, as the password reset that does the same is.

-- +goose Up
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
		'sign_in_method.removed',
		'password.reset',
		'account.closed',
		'sessions.ended'
	));

-- +goose Down
-- Fails while sessions.ended events exist; they are append-only.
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
		'sign_in_method.removed',
		'password.reset',
		'account.closed'
	));
