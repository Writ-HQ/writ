# 0009: Team management

Date: 2026-11-30

The first half of the PRD's "Invitations and team management"
requirement: seeing the team, changing roles, and removing people.
Invitations follow in their own change.

## Decisions

- **Three operations,** all under the tenant:
  - `GET /v1/tenants/{tenant_id}/members` lists the team.
  - `PATCH .../members/{member_id}` changes a member's role.
  - `DELETE .../members/{member_id}` removes a member. Removing yourself
    is how you leave.

  `member_id` is the membership's id, not the user's.
- **Who sees the team: owners, admins and staff** (`member.read`). Each
  entry carries the member's name and verified email address, so a
  volunteer, who is meant to see only what is assigned to them, does not
  get the whole team's addresses.
- **Who manages it: owners and admins** (`member.manage`). Owners may do
  anything. Admins may change and remove admins, staff and volunteers,
  but may not change or remove an owner or make anyone an owner. Leaving
  needs no permission.
- **A tenant always keeps an owner.** The last active owner can neither be
  given another role nor leave; that is `409` with the new error code
  `last_owner`. Owning another tenant does not count.
- **One change to a team at a time.** Every change locks the tenant's row
  (`SELECT ... FOR UPDATE`), then reads and locks the caller's membership
  and the one being changed, and decides with those roles rather than the
  ones read when the request began. Two owners demoting each other at the
  same moment therefore run one after the other, and the second is
  refused.
- **Team queries filter by the current tenant themselves.** This is the
  exception to 0002's rule that tenant queries leave the filtering to
  row-level security. `memberships_own_select` shows a user their own
  memberships in every tenant, so inside one tenant an unfiltered query
  also returns the caller's memberships elsewhere: a team list would
  include them, and the owner count would count the caller's other
  tenants. Tests cover both.
- **Names and addresses come from the auth module.** The tenants module
  calls `auth.People` inside its tenant transaction instead of reading
  `users`, which auth owns. Row-level security then shows only that
  tenant's members.
- **Only active members** are listed and can be changed. Suspended
  memberships, and the `invited` status, are not shown or changed here:
  no endpoint creates them, and invitations will use a table of their
  own.
- **Removal is a soft delete** (`deleted_at`). The membership is checked
  on every request (0005), so the removed member's next request is `404`.
- **Audit events** record ids and roles only, never names or addresses:
  - `member.role_changed` with `user_id`, `from` and `to`;
  - `member.removed` with `user_id`, `role`, and `left` (whether they
    removed themselves).

  Giving a member the role they already have writes nothing.
- **Permission is checked before validation,** as in 0005. One gap is
  inherited from the generated code, which decodes the JSON body before
  any handler runs: a member without the permission who sends malformed
  JSON gets `400`, not `403`.

## The platform admin hand-over

`docs/before-launch.md` asks that whoever onboards an office hands it
over and leaves. With this change the API can do the second half: make
the office's own person an owner, then leave. Getting that person onto
the team in the first place comes with invitations.

## Follow-ups

- **Invitations,** next.
- **Suspending a member** has no endpoint.
- **Telling people** when their role changes or they are removed, once
  email can be sent.
- **Reading the audit log** through the API, so owners can see who
  changed what.
