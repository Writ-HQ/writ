# Breach response

Status: built, 2026-12-12. See decisions/0070-breach-response.md, which
records where the built version differs.

## The problem

A workspace's data can leak: a laptop with an export on it is stolen, a
mailing goes to the wrong list, someone who left still had access.
Canadian privacy laws then expect the organisation to:

1. decide whether the breach creates a real risk of significant harm
   (PIPEDA; "risk of serious injury" in Quebec's Law 25),
2. if so, report it to the privacy commissioner and tell the people
   affected, as soon as feasible,
3. keep a record of every breach, reported or not (PIPEDA: 24 months
   from the day it decides a breach happened).

Which law applies depends on the organisation and the province
(businesses and many charities: PIPEDA or a provincial private-sector
law; MPs' offices and parties are covered differently or not at all).
Writ guides the steps and keeps the record. It never decides the law for
anyone, and every word that sounds legal is marked for a lawyer's
review (before-launch.md).

What Writ itself owes its customers when Writ is breached (the 72-hour
promise in the data processing addendum) is a separate operator runbook,
not this feature.

## What is built

Module `breaches`, for every kind of workspace (no pack).

### Who may do what

| | Owner | Admin | Staff | Volunteer |
|---|---|---|---|---|
| Report a possible breach (`breach.report`) | yes | yes | yes | yes |
| See and work breaches, print the register (`breach.manage`) | yes | | | |

Owners only, like the activity log: a breach is often someone on the
team's mistake, admins included, and the "who is affected" step reads
who exported what. Anyone who reports gets back what they wrote, and
nothing else.

Reporting works in a read-only workspace (readOnlyAllowed), because the
duty does not end with the trial.

### Tables (migration 00082)

`breaches`, tenant-scoped, forced RLS, no DELETE for writ_app and no
`deleted_at`: a breach record is never deleted through the API, because
it must be kept. Fields follow what PIPEDA's Breach of Security
Safeguards Regulations ask a report and a record to hold:

- `number`, per workspace (as cases are numbered), and `title` (one line)
- `status`: `open`, `closed`
- what happened: `circumstances` (what and how, the cause if known),
  `occurred_from` and `occurred_to` (a day or a period; may be unknown),
  `discovered_on`, `reported_by`
- who and what is affected: `information` (kinds, from a fixed set:
  names, contact details, addresses, dates of birth, case notes, health,
  financial, government ID, donations or payments, other) and
  `information_notes`, `people_count` (estimate) and `people_count_exact`,
  and optionally `export_id`, the export that leaked
- the assessment: `sensitivity` (low, medium, high), `misuse_likelihood`
  (low, medium, high), the answers that feed them (`encrypted`,
  `recovered`, `malicious`: yes, no, unknown), the decision
  `real_risk` (yes, no, or not yet), `assessment_notes`, `assessed_by`,
  `assessed_at`
- containment: `steps_taken` (what was done to reduce the harm)
- notifying: `commissioner` (federal, Quebec, Alberta, BC, other, none),
  `commissioner_reported_on`, `people_notified_on`, `notified_how`
  (email, mail, phone, public notice, in person; several),
  `contact_name` and `contact_email` (who answers questions)
- `closed_at`, `closed_by`, `created_at`, `updated_at`

`breach_events`, append-only: reported, changed (which step), assessed,
commissioner reported, people notified, closed, reopened, each with who
and when. It is the breach's history, shown on its page and printed in
the register.

Free text may name people. It is never logged; the audit log records
actions by id only. `purge erase` cannot find a person in free text, so
the decision says so and the form asks people not to name individuals
("describe the people, not their names").

`purge retention` does not delete breach records: the law sets a
minimum, not a maximum, and a record is small. Revisit with the lawyer.

### API (spec first; not marked for API keys)

- `POST /v1/tenants/{tenant_id}/breaches` (breach.report): title,
  circumstances, discovered_on, optional period. Returns the breach.
- `GET .../breaches` (breach.manage): open first, then closed; cursor
  pagination; filter by status.
- `GET`, `PATCH .../breaches/{breach_id}` (breach.manage): any field, with
  `clear`. Setting the assessment records `assessed_by/at`. A closed
  breach changes only by reopening it.
- `POST .../breaches/{breach_id}/close` and `/reopen` (breach.manage).
  Closing needs a decision on real risk; if it is yes, the commissioner
  report day and the day people were told (or a note why not).
- `GET .../breaches/{breach_id}/events` (breach.manage): the history.
- Error code `breach_closed` (409) for changing a closed breach;
  `breach_incomplete` (409, with details naming what is missing) for
  closing too early.

Audit: `breach.reported`, `breach.assessed`, `breach.commissioner_reported`,
`breach.people_notified`, `breach.closed`, `breach.reopened`, each worded
in the web app's activity log.

### Telling the owners

Reporting enqueues a job, `breach.reported_notice`, in the same
transaction. The worker emails every owner, in their language, "A
possible breach was reported in <workspace>. Open Writ to look at it",
with a link and nothing about the breach itself. Needs MAIL_FROM, like
every email; without it the breach is still recorded.

### Web

- Settings: owners get a **Breaches** button; everyone else gets
  **Report a breach**.
- `/app/settings/breaches/new`: a short form for anyone ("What happened?
  When did you notice? Describe the people, not their names").
  Afterwards: "Thank you, the workspace's owners have been told."
- `/app/settings/breaches` (owners): the list, open first, and **Print
  the register**.
- `/app/settings/breaches/[id]` (owners): one page in five steps, each a
  card that shows whether it is done:
  1. **What happened**: circumstances, period, discovered
  2. **Who's affected**: kinds of information, how many people; pick the
     export that leaked from the workspace's exports, which fills in the
     number of people and the list
  3. **Assess the risk**: the questions, then Writ's suggestion in plain
     words (high sensitivity or high likelihood suggests a real risk) and
     the owner's own decision with notes
  4. **Notify**: which commissioner (suggested from the workspace's
     province), the days reported and told, how, the contact person; a
     notice to the people, drafted in English and French from the record
     (what happened, when, what information, what was done, what they can
     do, whom to contact, how to complain to the commissioner), to copy,
     or to start a mailing draft from (with a warning that a mailing skips
     people who opted out, so they need another way)
  5. **Close**: what is still missing, then close
  - the history, from breach_events
- `/app/settings/breaches/[id]/report`: a printable summary with every
  fact the commissioner's form asks for.
- `/app/settings/breaches/register`: the printable register of every
  breach and its history.
- Every string in English and French.

### Tests

- Database: cross-tenant reads and writes fail on both tables; DELETE
  refused; breach_events refuses UPDATE; the CHECK limits.
- Service: permissions, closing rules, closed breaches refuse changes,
  numbering, audit events and the notice job in the same transaction.
- End-to-end: report as staff, read as staff is 403, work and close as
  owner, reporting in a read-only workspace.
- Web: roles pinned to permissions.go, audit wording test, en/fr keys,
  the notice drafts in both languages, the risk suggestion.

### Not in this change

- Today counting open breaches for owners.
- Writ's own breach runbook (operator side).
- Reminders when a breach stays open.
- A lawyer's review of the wording (added to before-launch.md).
