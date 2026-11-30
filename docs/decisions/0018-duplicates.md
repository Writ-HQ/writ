# 0018: Duplicates and merging

Date: 2026-12-01

The PRD's "Duplicates" requirement (section 6.2): suggested matches on
import and on demand, and a person confirms each merge. This change does
"on demand"; CSV import will use the same matching. Built while the user
was away; review it.

## Decisions

- **Suggestions, never automatic merges.** `GET /people/{id}/duplicates`
  lists up to 20 people who share an email address (ignoring case) or a
  phone number with this one, or have the same first and last name
  (ignoring case, both given), and says which, plus whether they share a
  household. Nothing changes until someone confirms.
- **Merging keeps one record.** `POST /people/{id}/merge` with a
  `duplicate_id` keeps `id` and gives it what only the duplicate had:
  - email addresses and phone numbers, refused with `422` if that would
    make more than five of either (the person removes some first, rather
    than Writ dropping any);
  - tags, and custom field values where the kept person has none;
  - a first or last name or language where theirs is empty, and the
    duplicate's household if they have none;
  - the duplicate's whole consent history, copied (the history is
    append-only, so nothing is moved), so consent now is still the
    latest change by when it happened;
  - their cases, through a merge hook (below).
- **The duplicate is deleted for good.** `people.merged_into` records who
  they became; restoring them is `409`, so a merge cannot be half undone
  into two copies. Their rows stay, as every deleted row does.
- **Merge hooks.** Cases belong to the cases module, which imports
  contacts, so contacts cannot call it. Instead, the server registers
  `cases.MovePersonCases` with `contacts.Service.OnMerge`; every merge runs
  the hooks inside its own transaction, so a merge moves the cases or does
  nothing at all. Each moved case records the change in its history.
- **Permissions.** Suggestions take `person.read`; merging takes both
  `person.write` and `person.delete`, since it deletes a record: owners,
  admins and staff.
- **Audit:** `person.merged` on the person kept, with the duplicate's id.

## Follow-ups

- A tenant-wide queue of suggested duplicates, reviewed one pair at a
  time, if offices want to clean up an imported list.
- Suggestions during CSV import, with the same matching.
