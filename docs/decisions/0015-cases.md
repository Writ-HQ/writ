# 0015: Cases

Date: 2026-12-01

The PRD's Cases section (6.3), the centre of the constituency office
pilot. It answers the PRD's open question of where Cases fit: right after
the core of People, before mailings and the social inbox. Built while
the user was away; review it.

## Decisions

- **A new module, `cases`,** which owns `case_topics`, `case_counters`,
  `cases`, `case_notes` and `case_events`. It reads people through
  `contacts.Names` and members' roles through `tenants.ActiveRoles`, two
  small functions added for it, never from those modules' tables.
- **A case is for one person** (required) and has a one-line summary, a
  status, an optional topic, assignee, due date, the agency involved, the
  contact there and the agency's reference, and the person's consent to
  act. If the person's record is deleted later, the case stays and shows
  the person as deleted, without their names.
- **Numbers.** Each tenant numbers its cases from 1, so a case can be
  named on the phone ("case 42"). The number comes from a per-tenant
  counter row, locked while it is taken, so two cases never share one.
- **Statuses:** `open`, `waiting` (on the agency or the person) and
  `closed`. Closing records `closed_at`; reopening clears it.
- **Consent to act** (the person's permission for the office to act for
  them): `none`, `verbal` or `written`, with the day it was given (today
  when not said; never in the future). Signing it in Writ is PRD phase 3.
- **The assignee** must be an active member whose role works on cases
  (owner, admin or staff).
- **Topics** are the tenant's own list, unique by name ignoring case.
  Staff may add one while filing a case; renaming or deleting changes it
  for every case, so that is owners and admins (`topic.manage`). A
  deleted topic can no longer be chosen, but cases filed under it keep
  showing it.
- **Notes** are oldest first and are not changed once written. Line
  breaks are allowed. A note counts as activity on the case.
- **History.** Every change is a row in `case_events`, append-only like
  `audit_log`: who did it, and for changes each field's value before and
  after (the PRD's "every change kept"). Notes appear there as
  `note_added` with the note's id, not its text.
- **Nothing goes quiet.** A case needs attention when it is not closed and
  is past its due date, or nothing has happened on it for 14 days
  (`QuietDays`). Every case says so (`needs_attention`), and
  `GET /cases?needs_attention=true` lists them. Dates are compared in UTC.
  The Today screen counts them (next change).
- **PATCH and empty values.** oapi-codegen cannot tell an absent field
  from `null`, so `PATCH /cases/{id}` takes `clear`, a list of the
  optional fields to empty. A field may not be both set and cleared.
- **Permissions:** `case.read` and `case.write` for owners, admins and
  staff; `case.delete` (delete and restore) and `topic.manage` for owners
  and admins only, since casework records matter more than a duplicate
  person. Volunteers get none.
- **Audit log:** `case.deleted`, `case.restored`, `topic.renamed` and
  `topic.deleted`. The case's own history records everything else.

## Not yet

- **Case from any request** (PRD 6.3, Must): one click turns an email,
  form or inbox message into a case. It needs mailings, forms and the
  inbox; today a case is opened from a person.
- **Retention:** closed cases kept for the office's retention period,
  then deleted, needs the privileged purge path in docs/before-launch.md.
- **Quiet days per tenant,** and the office's own time zone for due dates.
- **Correcting a note** (a new note is the way for now).
