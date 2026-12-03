# 0017: Lists that update themselves

Date: 2026-12-01

The PRD's "Lists that update themselves" (section 6.2): saved filters,
such as "French-speaking residents of Lakeview who wrote this month", and
the PRD's rule that volunteers see only the lists they are assigned.
Built while the user was away; review it.

## Decisions

- **A list is a name and a saved filter,** stored as JSON in `lists`.
  Its people are whoever the filter matches when the list is read, so it
  updates itself: someone added, tagged, moved or deleted shows up or
  drops out straight away.
- **What a filter can say,** every part optional and combined with AND:
  - tags: at least one of the tags named;
  - language (`en`, `fr`, `unknown`);
  - consent: a channel and a status, as the person's consent is now;
  - city, ignoring case, and postal prefix, such as `K1A`, of the
    person's household;
  - custom field values, each matched exactly as stored;
  - whether the person has an email address, and a phone number.

  "Who wrote this month" waits for the inbox, and "who has an open case"
  is a cross-module filter left for later.
- **One query.** The people list query takes every filter as an optional
  parameter (NULL for "any"), so `GET /people`, search and lists share one
  parameterised query. There is no SQL built from strings: field
  conditions are passed as a JSON array and unpacked in SQL.
- **The filter is checked when saved:** tags and fields must be the
  tenant's and live, and field values must suit their field. A tag or
  field deleted later simply matches nobody.
- **Volunteers.** `list.read` is every role; `list.manage` (make, change,
  delete, assign) is owners, admins and staff. A member without
  `list.manage` sees only the lists assigned to them, and gets `404` for
  any other, so they cannot learn which lists exist. Through an assigned
  list they read the people in it, with their details; they still cannot
  read `/people`, search, or anything else.
- **Assigning is audited.** Assigning a list grants access to the people
  in it, so `PUT /lists/{id}/assignees` records `list.assignees_changed`
  with the user ids added and removed. Deleting a list records
  `list.deleted`.
- **No counts.** A list does not say how many people it has; the API's
  rule is no total counts. A count can come if offices need it. (A
  draft mailing's audience is counted, list or not: see 0031.)

## Follow-ups

- Mailings send to a list, and only to people opted in to email.
- Volunteers may need less than a full person (no notes or fields) on a
  canvassing list; decide with the first campaign tenant.

## Update 2026-12-03

Follow-ups from the review of PR #63 (assignee versions; removed members
leave their lists):

- **Assigning holds the team.** `PUT /lists/{id}/assignees` checked that
  each assignee was an active member with a plain read, so a removal
  committing between that check and the assignment's commit left a live
  assignment for someone no longer on the team, and inviting them again
  gave the list back. `SetAssignees` now first takes the tenant row
  `FOR SHARE` (`tenants.HoldTeam`), before locking the list. Team changes
  take the same row exclusively first (`LockCurrentTenant`), so the two
  run one after the other: either the removal is already committed when
  the membership is read (`422`), or it waits and then takes the member
  off this list too. Both take the tenant row before any other lock, so
  they cannot deadlock.
- **`LockCurrentTenant` is `FOR NO KEY UPDATE`.** A removal now also
  updates `lists` (below). Under `FOR UPDATE`, a transaction holding a
  list row (changing or deleting the list) that then writes its audit
  event would wait on the tenant row for the foreign-key check, while the
  removal held the tenant row and waited for the list: a deadlock. The
  weaker lock still serialises team changes and conflicts with
  `FOR SHARE`, but not with foreign-key checks.
- **A removal moves `assignees_version` on** for every list the member
  was on, in the same transaction, so a set chosen before the removal is
  refused (`409`) and read again.
- **`UnassignUser` names the tenant** (`tenant_id = current_tenant_id()`)
  rather than rely on row-level security alone, as team queries do.
- **`version` must be at least 1.** A missing `version` decoded as 0 and
  came back as `409 conflict`; it is now `422 validation_failed` on
  `version`.
