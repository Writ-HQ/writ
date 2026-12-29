# 0105: Inviting someone to Writ while sign-up is closed

Date: 2026-12-30

Status: accepted.

Sign-up is closed until billing and the legal texts are ready
([0067](0067-sign-up-safeguards.md), before-launch.md). Until now a new
person could only join a workspace that someone else had made
([0010](0010-invitations.md)). First testers should start as a real
customer would: a new account, then a workspace of their own.

## Decision

- **A platform administrator invites an address** in the admin panel
  (Invitations; `GET` and `POST /v1/admin/invitations`, `POST
  .../revoke`). Writ emails a link, in English or French, that works for
  14 days. Inviting again replaces the open invitation and its link.
- **The link lets only that address create an account.** The token is made
  by the job that sends the email, and only its hash is stored. The page
  is `/join#token`; the sign-up pages take the token as they take a
  team's (`tenants.Service.Invited`).
- **There is nothing to accept.** Once signed in, the person's verified
  address is what counts: `GET /v1/me` says they may create a workspace,
  and they get the usual setup screens
  ([0066](0066-workspace-setup.md)). Someone who already has an account
  can use an invitation too.
- **One invitation makes one workspace.** It is used up in the transaction
  that creates it, so two requests at once make one. Campaigns stay with
  platform administrators, as for self-service.
- **The new workspace is what the server gives any new one**: comped while
  `TENANT_TRIALS` is off, a trial once it is on.
- **Table `workspace_invitations`** belongs to no tenant. Row-level
  security shows it to platform administrators only; everyone else is
  answered yes or no by database functions, about their own address or a
  token they hold.
- **The activity log records who invited and took back**, never the
  address. `purge retention` removes an invitation 90 days after it was
  used, taken back or expired.

`TENANT_SELF_SERVE` and Zitadel's "Register allowed" stay off.

## Not done

- No link to copy instead of an email: a server without email answers
  `503`.
- No bulk invitations.
