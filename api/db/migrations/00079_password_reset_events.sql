-- +goose Up

-- Someone chose a new password with an emailed link (decision 0069, phase
-- 3). metadata is empty.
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
		'password.reset'
	));

-- +goose Down
-- Fails while password.reset events exist; they are append-only.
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
