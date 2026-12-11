-- Signatures on petitions.

-- name: ListSignatures :many
-- Confirmed signatures, newest first, after after_id when given.
SELECT * FROM petition_signatures g
WHERE g.petition_id = sqlc.arg(petition_id) AND g.status = 'confirmed'
	AND (sqlc.narg(after_id)::uuid IS NULL OR (g.confirmed_at, g.id) < (
		SELECT a.confirmed_at, a.id FROM petition_signatures a WHERE a.id = sqlc.narg(after_id)::uuid))
ORDER BY g.confirmed_at DESC, g.id DESC
LIMIT sqlc.arg(page_size);

-- name: SignatureExists :one
-- Whether a cursor's signature is one of the petition's.
SELECT EXISTS (SELECT 1 FROM petition_signatures WHERE id = sqlc.arg(id) AND petition_id = sqlc.arg(petition_id));

-- name: RemoveSignature :execrows
UPDATE petition_signatures SET status = 'removed', postal_code = NULL, comment = NULL, removed_by = sqlc.narg(removed_by),
	removed_at = now()
WHERE id = sqlc.arg(id) AND petition_id = sqlc.arg(petition_id) AND status = 'confirmed';

-- name: RecentlySigned :one
-- Whether this address signed this petition in the last day and has not
-- confirmed.
SELECT EXISTS (
	SELECT 1 FROM petition_signatures
	WHERE petition_id = sqlc.arg(petition_id) AND status = 'pending' AND lower(email) = lower(sqlc.arg(email)::text)
		AND created_at > now() - interval '1 day'
);

-- name: CreatePending :one
INSERT INTO petition_signatures (tenant_id, petition_id, status, language, first_name, last_name, email, postal_code, comment,
	keep_informed, expires_at)
VALUES (current_tenant_id(), sqlc.arg(petition_id), 'pending', sqlc.arg(language), sqlc.arg(first_name), sqlc.arg(last_name),
	sqlc.arg(email), sqlc.narg(postal_code), sqlc.narg(comment), sqlc.arg(keep_informed), now() + interval '7 days')
RETURNING id;

-- name: GetAnySignatureForUpdate :one
SELECT * FROM petition_signatures WHERE id = sqlc.arg(id) FOR UPDATE;

-- name: SetPendingToken :execrows
-- A pending signature's link's token, made when the link is sent.
UPDATE petition_signatures SET token_hash = sqlc.arg(token_hash)
WHERE id = sqlc.arg(id) AND status = 'pending' AND link_sent_at IS NULL AND expires_at > now();

-- name: MarkLinkSent :exec
UPDATE petition_signatures SET link_sent_at = now() WHERE id = sqlc.arg(id) AND status = 'pending';

-- name: ConfirmPending :exec
-- The signature counts (status confirmed), or, for someone who had
-- already signed, is a duplicate. Either way, what was typed but the
-- postal code and comment is cleared.
UPDATE petition_signatures SET status = sqlc.arg(status), person_id = sqlc.arg(person_id), confirmed_at = now(),
	first_name = NULL, last_name = NULL, email = NULL
WHERE id = sqlc.arg(id) AND status = 'pending';

-- name: HasSigned :one
SELECT EXISTS (
	SELECT 1 FROM petition_signatures WHERE petition_id = sqlc.arg(petition_id) AND person_id = sqlc.arg(person_id) AND status = 'confirmed'
);

-- name: FindSignatureByToken :one
-- The signature a confirmation token was made for, in any tenant
-- (migration 00076). It runs with no tenant set.
SELECT f.tenant_id::uuid AS tenant_id, f.signature_id::uuid AS signature_id
FROM find_petition_signature(sqlc.arg(token_hash)::bytea) AS f;

-- name: SignaturesOfPersonForUpdate :many
SELECT * FROM petition_signatures WHERE person_id = sqlc.arg(person_id) ORDER BY id FOR UPDATE;

-- name: MoveSignature :exec
-- Merging: the signature goes to the person kept, as a duplicate if they
-- had signed the petition too.
UPDATE petition_signatures SET person_id = sqlc.arg(person_id),
	status = CASE WHEN sqlc.arg(duplicate)::boolean THEN 'duplicate' ELSE status END
WHERE id = sqlc.arg(id);

-- name: SignaturesOfPerson :many
-- Every signature linked to a person, newest first, after after_id when
-- given, with its petition even if deleted since (the access report).
SELECT g.id, g.petition_id, g.status, g.language, g.postal_code, g.comment, g.keep_informed, g.confirmed_at, g.removed_at,
	p.title_en, p.title_fr, (p.deleted_at IS NOT NULL)::boolean AS petition_deleted
FROM petition_signatures g
JOIN petitions p ON p.id = g.petition_id
WHERE g.person_id = sqlc.arg(person_id) AND g.status <> 'pending'
	AND (sqlc.narg(after_id)::uuid IS NULL OR (g.confirmed_at, g.id) < (
		SELECT a.confirmed_at, a.id FROM petition_signatures a WHERE a.id = sqlc.narg(after_id)::uuid))
ORDER BY g.confirmed_at DESC, g.id DESC
LIMIT sqlc.arg(page_size);

-- name: PersonSignatureExists :one
SELECT EXISTS (SELECT 1 FROM petition_signatures WHERE id = sqlc.arg(id) AND person_id = sqlc.arg(person_id) AND status <> 'pending');
