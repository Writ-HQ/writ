# 0010: Invitations

Date: 2026-11-30

The second half of the PRD's "Invitations and team management"
requirement, after team management (0009).

## Decisions

- **An invitation is a link with a secret token,** sent to an email
  address with a role. The API returns the token once, when the
  invitation is created; only its SHA-256 hash is stored, so the database
  cannot be used to accept anything. Until Writ can send email, the
  person who invites copies the link and sends it themselves.
- **The token stays out of logs.** The link carries it after `#`
  (`https://<app>/<locale>/invite#<token>`), which browsers never send to
  a server. The web app sends it to the API in a request body
  (`POST /v1/invitations/preview` and `/accept`), never in a URL.
- **Only the invited address can accept.** The person must be signed in,
  and the identity provider must have verified that the address is
  theirs (`users.email` holds only verified addresses; 0004). Addresses
  are compared without regard to case. A token that is unknown, expired,
  revoked or used, an invitation for someone else, and a caller with no
  verified address all get the same `404`, byte for byte.
- **Row-level security does the matching.** A new policy,
  `invitations_invitee_select`, shows a signed-in user the pending
  invitations to their own verified address, read only. A second one,
  `tenants_invitee_select`, shows them the name of each tenant that
  invited them, which closes the gap 0002 noted. The invitee's query
  repeats both conditions, using the address the API already holds, so
  neither layer rests on the other. No new SECURITY DEFINER function was
  needed. Policies still read in one direction only: tenants read
  invitations, invitations read users, users read memberships, and
  memberships read nothing.
- **Inside a tenant, invitation queries filter by the tenant
  themselves,** for the same reason as team queries (0009): the invitee
  policy also shows the caller invitations that other tenants sent to
  their address.
- **Accepting** happens in two steps:
  - The invitation is found as the user, under the invitee policy.
  - Then, acting as the tenant, the invitation is read again under the
    tenant's lock, the membership is written, and the invitation is
    marked accepted.

  The invitation is the check that `database.WithTenant` relies on its
  caller to make (0002), in place of a membership. Someone removed
  earlier comes back on their old membership with the new role. Someone
  already on the team, active or suspended, gets `409 already_member`,
  and the invitation stays pending.
- **Who may invite** follows 0009. It takes `member.manage`, so owners
  and admins. Only an owner may invite an owner, or revoke or replace an
  invitation to be one. Every invitation change takes the tenant's lock
  and decides with the caller's role re-read under it.
- **Inviting an address again replaces** its open invitation, and the
  old token stops working. That is how a link is resent. At most one
  invitation per address is open in each tenant, which a unique index
  enforces. Inviting someone already on the team is `409
  already_member`. The check sees only this team, so it never reveals
  whether an address is anywhere else in Writ.
- **Limits.** An invitation lasts 7 days. A tenant may have at most 100
  pending invitations (`409 too_many_invitations`). Addresses are at
  most 320 characters, with one `@`. The real check on an address is
  that the identity provider verifies it.
- **Never deleted.** An invitation's states are accepted, revoked or
  expired, and rows stay as the record.
- **Audit events,** with ids and roles only, never addresses:
  - `member.invited`, with `role`, and `replaced` when it replaced
    another invitation;
  - `invitation.revoked`, with `role`;
  - `member.joined`, with `user_id`, `role`, `invitation_id`, and
    `rejoined` when a removed member came back.

## The platform admin hand-over

The API can now do the whole hand-over that `docs/before-launch.md`
asks for: create the office, invite its own person as owner, and leave
once they have joined. A test runs it end to end.

## Follow-ups

- **Invitation emails,** in both languages, once SES and the background
  worker exist. Creating an invitation will queue the email in the same
  transaction. Tracked in `docs/before-launch.md`.
- **The web app's invite page,** which reads the token after `#` and
  needs sign-in in the web app first.
- **Rate limiting** of preview and accept. Tokens are 256 bits, so this
  is about load, not guessing. It belongs with the rate limiting already
  in `docs/before-launch.md`.
