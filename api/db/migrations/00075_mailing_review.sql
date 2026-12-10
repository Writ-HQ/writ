-- +goose Up

-- Email during a trial (decision 0067, issue #130 part 4).
--
-- A workspace's first mailing to more than 500 people during its trial
-- waits for Writ's review: status in_review, with who sent it and when.
-- A platform administrator approves it (it is then scheduled for now, as
-- the person who sent it, and the workspace's later mailings do not wait:
-- mail_settings.large_send_approved_at) or refuses it (back to draft, with
-- a note the team sees: review_refusal).
--
-- held_until is set while sending is paused by the trial's limit of 200
-- emails a day, and cleared when it carries on.
ALTER TABLE mailings
	ADD COLUMN review_requested_at timestamptz,
	ADD COLUMN review_requested_by uuid REFERENCES users (id),
	ADD COLUMN review_refusal text CHECK (length(review_refusal) BETWEEN 1 AND 500 AND review_refusal = btrim(review_refusal)),
	ADD COLUMN held_until timestamptz,
	ADD CONSTRAINT mailings_review_whole CHECK ((review_requested_at IS NULL) = (review_requested_by IS NULL)),
	ADD CONSTRAINT mailings_in_review_requested CHECK (status <> 'in_review' OR review_requested_at IS NOT NULL),
	ADD CONSTRAINT mailings_refusal_on_draft CHECK (review_refusal IS NULL OR status = 'draft'),
	ADD CONSTRAINT mailings_held_while_sending CHECK (held_until IS NULL OR status IN ('testing', 'sending'));

ALTER TABLE mailings DROP CONSTRAINT mailings_status_check;
ALTER TABLE mailings ADD CONSTRAINT mailings_status_check
	CHECK (status IN ('draft', 'scheduled', 'in_review', 'testing', 'sending', 'sent', 'cancelled'));
ALTER TABLE mailings DROP CONSTRAINT mailings_sent_has_sender;
ALTER TABLE mailings ADD CONSTRAINT mailings_sent_has_sender CHECK ((status IN ('draft', 'scheduled', 'in_review')) = (sent_by IS NULL));
ALTER TABLE mailings DROP CONSTRAINT mailings_scheduled_whole;
ALTER TABLE mailings ADD CONSTRAINT mailings_scheduled_whole CHECK (
	(status = 'scheduled' AND scheduled_at IS NOT NULL AND scheduled_by IS NOT NULL)
	OR (status IN ('draft', 'in_review') AND scheduled_at IS NULL AND scheduled_by IS NULL)
	OR status IN ('testing', 'sending', 'sent', 'cancelled'));

ALTER TABLE mail_settings ADD COLUMN large_send_approved_at timestamptz;

-- What a workspace sent today, for the trial's daily limit.
CREATE INDEX mailing_recipients_tenant_sent_idx ON mailing_recipients (tenant_id, sent_at) WHERE status = 'sent';

-- The email telling the person who sent a mailing what the review decided
-- is an automatic send of kind review, at most once per mailing and
-- outcome.
ALTER TABLE automatic_sends DROP CONSTRAINT automatic_sends_kind_check;
ALTER TABLE automatic_sends ADD CONSTRAINT automatic_sends_kind_check
	CHECK (kind IN ('welcome', 'birthday', 'case_quiet', 'membership_ending', 'trial', 'review'));

-- The list below reads across workspaces, as the trial scan does
-- (migration 00070): only inside the function, which sets
-- app.review_scan, and only for the role that owns it.
CREATE POLICY mailings_review_scan ON mailings
	FOR SELECT TO writ_owner USING (current_setting('app.review_scan', true) = 'on');
CREATE POLICY mail_settings_review_scan ON mail_settings
	FOR SELECT TO writ_owner USING (current_setting('app.review_scan', true) = 'on');
CREATE POLICY tenants_review_scan ON tenants
	FOR SELECT TO writ_owner USING (current_setting('app.review_scan', true) = 'on');

-- mailings_in_review lists every mailing waiting for review, for a
-- platform administrator whose account is not locked: who it is from, its
-- text and its audience's size, never who is in it. Oldest first.
-- +goose StatementBegin
CREATE FUNCTION mailings_in_review()
RETURNS TABLE (
	tenant_id uuid, tenant_name text, tenant_kind text, mailing_id uuid, from_name text, reply_to text,
	subject_en text, body_en text, subject_fr text, body_fr text, recipient_count integer, requested_at timestamptz
)
LANGUAGE plpgsql VOLATILE SECURITY DEFINER
SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
	caller uuid := public.current_user_id();
BEGIN
	IF caller IS NULL OR NOT EXISTS (
		SELECT 1 FROM public.users u WHERE u.id = caller AND u.platform_admin AND u.disabled_at IS NULL
	) THEN
		RAISE EXCEPTION 'only a platform administrator may review mailings' USING ERRCODE = 'insufficient_privilege';
	END IF;
	PERFORM set_config('app.review_scan', 'on', true);
	RETURN QUERY
	SELECT m.tenant_id, t.name, t.kind, m.id, s.from_name, s.reply_to,
		m.subject_en, m.body_en, m.subject_fr, m.body_fr, coalesce(m.recipient_count, 0), m.review_requested_at
	FROM public.mailings m
	JOIN public.tenants t ON t.id = m.tenant_id AND t.deleted_at IS NULL
	JOIN public.mail_settings s ON s.tenant_id = m.tenant_id
	WHERE m.status = 'in_review' AND m.deleted_at IS NULL
	ORDER BY m.review_requested_at, m.id;
	PERFORM set_config('app.review_scan', '', true);
END
$$;
-- +goose StatementEnd

-- review_mailing approves (p_approve) or refuses a mailing waiting for
-- review, for a platform administrator whose account is not locked, and
-- records it in the workspace's activity log. Approving schedules it for
-- now as the person who sent it, and spares the workspace's later
-- mailings; refusing returns it to draft with the note. It returns who
-- sent it and, when approved, the time it is scheduled for, so the caller
-- can enqueue the jobs in the same transaction; no row if it was not
-- waiting for review.
-- +goose StatementBegin
CREATE FUNCTION review_mailing(p_tenant uuid, p_mailing uuid, p_approve boolean, p_note text)
RETURNS TABLE (requested_by uuid, scheduled_at timestamptz)
LANGUAGE plpgsql VOLATILE SECURITY DEFINER
SET search_path = pg_catalog, pg_temp
AS $$
#variable_conflict use_column
DECLARE
	caller uuid := public.current_user_id();
	was    text := current_setting('app.tenant_id', true);
	sender uuid;
	at     timestamptz := date_trunc('milliseconds', now());
	note   text := nullif(btrim(coalesce(p_note, '')), '');
BEGIN
	IF caller IS NULL OR NOT EXISTS (
		SELECT 1 FROM public.users u WHERE u.id = caller AND u.platform_admin AND u.disabled_at IS NULL
	) THEN
		RAISE EXCEPTION 'only a platform administrator may review mailings' USING ERRCODE = 'insufficient_privilege';
	END IF;
	IF NOT p_approve AND (note IS NULL OR length(note) > 500) THEN
		RAISE EXCEPTION 'refusing needs a note of 1 to 500 characters' USING ERRCODE = 'check_violation';
	END IF;

	PERFORM set_config('app.tenant_id', p_tenant::text, true);
	IF p_approve THEN
		UPDATE public.mailings m
		SET status = 'scheduled', scheduled_at = at, scheduled_by = m.review_requested_by, schedule_failure = NULL
		WHERE m.id = p_mailing AND m.tenant_id = p_tenant AND m.status = 'in_review' AND m.deleted_at IS NULL
		RETURNING m.review_requested_by INTO sender;
		IF FOUND THEN
			UPDATE public.mail_settings s SET large_send_approved_at = now() WHERE s.tenant_id = p_tenant;
		END IF;
	ELSE
		SELECT m.review_requested_by INTO sender FROM public.mailings m
		WHERE m.id = p_mailing AND m.tenant_id = p_tenant AND m.status = 'in_review' AND m.deleted_at IS NULL
		FOR UPDATE;
		UPDATE public.mailings m
		SET status = 'draft', review_refusal = note, review_requested_at = NULL, review_requested_by = NULL
		WHERE m.id = p_mailing AND m.tenant_id = p_tenant AND m.status = 'in_review';
	END IF;
	IF sender IS NOT NULL THEN
		INSERT INTO public.audit_log (tenant_id, actor_user_id, action, entity_type, entity_id, metadata)
		VALUES (p_tenant, caller, CASE WHEN p_approve THEN 'mailing.review_approved' ELSE 'mailing.review_refused' END,
			'mailing', p_mailing, jsonb_build_object('sent_by', sender));
		requested_by := sender;
		scheduled_at := CASE WHEN p_approve THEN at END;
		RETURN NEXT;
	END IF;
	PERFORM set_config('app.tenant_id', coalesce(was, ''), true);
END
$$;
-- +goose StatementEnd

-- +goose Down
DROP FUNCTION review_mailing(uuid, uuid, boolean, text);
DROP FUNCTION mailings_in_review();
DROP POLICY tenants_review_scan ON tenants;
DROP POLICY mail_settings_review_scan ON mail_settings;
DROP POLICY mailings_review_scan ON mailings;
DELETE FROM automatic_sends WHERE kind = 'review';
ALTER TABLE automatic_sends DROP CONSTRAINT automatic_sends_kind_check;
ALTER TABLE automatic_sends ADD CONSTRAINT automatic_sends_kind_check
	CHECK (kind IN ('welcome', 'birthday', 'case_quiet', 'membership_ending', 'trial'));
DROP INDEX mailing_recipients_tenant_sent_idx;
ALTER TABLE mail_settings DROP COLUMN large_send_approved_at;
UPDATE mailings SET status = 'draft', review_requested_at = NULL, review_requested_by = NULL WHERE status = 'in_review';
ALTER TABLE mailings DROP CONSTRAINT mailings_scheduled_whole;
ALTER TABLE mailings ADD CONSTRAINT mailings_scheduled_whole CHECK (
	(status = 'scheduled' AND scheduled_at IS NOT NULL AND scheduled_by IS NOT NULL)
	OR (status = 'draft' AND scheduled_at IS NULL AND scheduled_by IS NULL)
	OR status IN ('testing', 'sending', 'sent', 'cancelled'));
ALTER TABLE mailings DROP CONSTRAINT mailings_sent_has_sender;
ALTER TABLE mailings ADD CONSTRAINT mailings_sent_has_sender CHECK ((status IN ('draft', 'scheduled')) = (sent_by IS NULL));
ALTER TABLE mailings DROP CONSTRAINT mailings_status_check;
ALTER TABLE mailings ADD CONSTRAINT mailings_status_check
	CHECK (status IN ('draft', 'scheduled', 'testing', 'sending', 'sent', 'cancelled'));
ALTER TABLE mailings
	DROP CONSTRAINT mailings_held_while_sending,
	DROP CONSTRAINT mailings_refusal_on_draft,
	DROP CONSTRAINT mailings_in_review_requested,
	DROP CONSTRAINT mailings_review_whole,
	DROP COLUMN held_until,
	DROP COLUMN review_refusal,
	DROP COLUMN review_requested_by,
	DROP COLUMN review_requested_at;
