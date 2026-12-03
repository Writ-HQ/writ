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

- ~~**Invitation emails,** in both languages, once SES and the background
  worker exist.~~ Done 2026-12-04: see below.
- **The web app's invite page,** which reads the token after `#` and
  needs sign-in in the web app first.
- **Rate limiting** of preview and accept. Tokens are 256 bits, so this
  is about load, not guessing. It belongs with the rate limiting already
  in `docs/before-launch.md`.

## Later: invitations by email (2026-12-04)

- **Writ emails the link** when the server sends email (MAIL_FROM) and
  the inviter does not ask for a link instead (`send_email: false`).
  The job (`invitation.email`, args: tenant and invitation ids only) is
  queued in the invitation's own transaction. The invitation records
  `delivery` (`email` or `link`) and `emailed_at` (migration 00034).
- **The token is made by the job,** just before the email goes, as
  signup confirmations do (0023): the API stores the hash of a token
  nobody has, returns no token, and the job replaces the hash. The token
  is never stored, logged or put in a job's arguments. A send that fails
  and is tried again makes a new token, so a link that may not have gone
  never works; one the provider refuses for good stays unsent, and the
  Team page shows "Not emailed yet" so the inviter can send it again or
  ask for a link.
- **One email in both languages,** the tenant's default language first,
  each part with its own link to the web app in that language. It comes
  from "Writ" at MAIL_FROM on the tenant's behalf, with no Reply-To and
  no unsubscribe link: it is a one-off message someone on the team asked
  for, not a mailing. It names the tenant, the role and, when known, who
  invited them. The tenant's name and the inviter's name are text an
  owner or admin chose; they are escaped in the HTML, and the email says
  nobody joins without accepting.
- **The worker lives in the messaging module** (messaging.InvitationWorker),
  which sends email; it asks the tenants module for what to send through
  tenants.IssueInvitationEmail and tenants.MarkInvitationEmailed, so
  neither module reads the other's tables.
- **Sending again** is inviting the same address again, as before: the
  old link stops working and a new email goes. The Team page has a "Send
  again" button for emailed invitations. Each one is an email Writ sends
  to an address an owner or admin typed; the per-user rate limit and the
  100 pending invitations bound it. Watch it during the pilot.

## Update 2026-12-04: review follow-ups to invitation emails

- **At most once.** The job marks the invitation as being sent
  (`email_sending_at`, migration 00037) in the same transaction that
  gives it its token, before the email goes, as mailings do (0022). A
  job tried again after an attempt that may have gone (the provider took
  it but recording that failed, or the worker stopped) sends nothing: a
  missing email is better than a second one with another link. The mark
  is lifted only when the provider says the message did not go, so the
  retry makes a new token and the one that did not go never works. The
  Team page shows such an invitation as "Not emailed yet"; inviting
  again sends a fresh one.
- **Refused for good** is recorded (`email_rejected_at`, returned as
  `email_rejected_at` on every invitation), and the Team page then says
  so and offers no "Send again", which would be refused too.
- **Nothing goes for a deleted tenant,** and the job checks the inviter
  again under the team's shared lock: if they are no longer an active
  member who may invite to that role (only owners invite owners), the
  invitation is **revoked** (`invitation.revoked`, reason
  `inviter_not_allowed`, by the system) rather than left open, since
  nobody holds its token and it could only mislead the Team page.
- **Leaving the team takes your invitations with you.** Removing a
  member (or their leaving) revokes their pending invitations, links
  included; a new role that may no longer send some of them (an owner
  made admin: invitations to be an owner; anyone made staff or
  volunteer: all) revokes those. Each is audited as
  `invitation.revoked` with reason `inviter_removed` or
  `inviter_role_changed`. Nobody joins on the word of someone who could
  not invite them today; an owner can invite them again.
- **Sends are audited:** `invitation.emailed` and
  `invitation.email_rejected`, with the role and `invited_by`, in the
  transaction that records the result. If that transaction fails after
  the provider took the message, neither the mark nor the event is
  written; the job is not tried again for it (above).
- **The email gives the date the link expires,** in the tenant's time
  zone and in both languages, instead of "within 7 days": invitations
  last 7 days from when they were made, not from the email.
- **The job tries 8 times over about an hour and 20 minutes** (River's
  default backoff, attempt⁴ seconds), not "about a day" as its comment
  said.
- **The Team page** shows "Send again" and "Revoke" only where the actor
  may use them (admins never on invitations to be an owner), and each
  row has its own pending state.
