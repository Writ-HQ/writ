# 0070: Breach response

Date: 2026-12-12

The plan is docs/proposals/breach-response.md. This note records what
was built and where it differs from the plan.

## Why

Canadian privacy laws expect an organisation whose data leaks to:

- decide whether the breach creates a real risk of significant harm;
- if it does, report it to the privacy commissioner and tell the people
  affected, as soon as feasible;
- keep a record of every breach, reported or not. PIPEDA asks for 24
  months.

Writ's customers hold their people's data in Writ, so Writ guides those
steps and keeps the record. It never decides which law applies: the
pages say so, and the wording waits for a lawyer (before-launch.md).

What Writ owes its customers when Writ itself is breached is a separate
operator runbook. It is not part of this decision.

## What changed

- **Module `breaches`**, for every kind of workspace (no pack). Tables
  `breaches` and `breach_events` (migration 00082) are both under forced
  row-level security on the tenant. writ_app gets no DELETE on either
  table and there is no `deleted_at`: a breach record is kept.
  `breach_events` takes no UPDATE either, so the history is append-only.
- **A breach** holds what PIPEDA's Breach of Security Safeguards
  Regulations ask a report and a record to hold:
  - a number per workspace and a one-line title;
  - what happened, when (a day, a period or unknown), and the day it
    was noticed;
  - what information was involved (from a fixed set) and how many
    people, with the export that leaked if one did;
  - the questions behind the assessment, and the owner's decision on a
    real risk;
  - what was done to reduce the harm;
  - which commissioner was told and when, when and how the people were
    told, and who answers questions.

  The database enforces these rules:
  - days fall between 2000 and 2999, and a period runs forward;
  - the decision and when it was made are set together;
  - a closed breach has a decision.
- **Permissions.** `breach.report` belongs to every role. `breach.manage`
  (see, change, close, reopen, the history) belongs to owners only, like
  the activity log: a breach is often a teammate's mistake, admins
  included. Anyone who reports gets back only what they wrote.
- **API** (`/v1/tenants/{tenant_id}/breaches`, not marked for API
  keys):
  - POST reports a breach.
  - GET lists breaches, open first, then by number, newest first;
    `status` filters.
  - GET and PATCH work on one breach, emptying fields through `clear`.
  - POST `.../close` and `.../reopen`.
  - GET `.../events` returns the history.

  How changes work:
  - Choosing an export fills in the number of people (exact) when none
    was written.
  - Changing a closed breach is 409 `breach_closed`.
  - Closing is 409 `breach_incomplete`, with a detail for each missing
    field, until the record has a decision. If the decision is a real
    risk, closing also needs a commissioner (or "none") with the day
    they were told, and the day people were told. The plan allowed a
    note in place of those days; the built version asks for the days,
    and "none" covers the case where no law requires a report.
  - These operations work in a read-only workspace (`readOnlyAllowed`):
    the duty does not end with the trial.
- **History and audit.** Each action is a `breach_events` row and an
  audit event, in the same transaction: `breach.reported`, `.assessed`,
  `.commissioner_reported`, `.people_notified`, `.closed` and
  `.reopened`. A change that is none of those is a `changed` event
  naming the parts it touched (details, affected, assessment, steps,
  notifying), recorded in history only.
- **Owner email.** Reporting enqueues `breach.reported_notice`
  (messaging.BreachNoticeWorker) with MAIL_FROM. The job emails each
  active owner once per breach (automatic send kind `breach`) in both
  languages. The email holds a link and says nothing about the breach.
- **Web** (under Settings):
  - Owners see Breaches; everyone else sees Report a breach.
  - `/app/settings/breaches/new` is the report form. An owner goes on
    to the record; anyone else is thanked.
  - `/app/settings/breaches` lists the breaches.
  - `/app/settings/breaches/[id]` has five step cards:
    1. What happened.
    2. Who's affected, with the export picked from the workspace's
       exports.
    3. Assess the risk. Writ suggests an answer from sensitivity and
       the likelihood of misuse (lib/breaches/breaches.ts), and the
       owner decides.
    4. Notify. The commissioner is suggested from the workspace's
       province: Quebec, Alberta, British Columbia, otherwise federal.
       Once the decision is a real risk, a notice to the people affected
       is drafted in both languages from the record, to copy or to start
       a mailing draft from. The draft has require_opt_in off and goes
       to the export's list. The page warns that a mailing skips people
       who opted out or have no address.
    5. Close, showing what is missing.

    The page also shows the history.
  - `/[id]/report` is a printable summary of every fact the federal
    commissioner's form asks for.
  - `/register` is the printable register.

## Not done

- Today does not count open breaches.
- Nothing reminds owners about a breach left open.
- `purge retention` keeps breach records: the law sets a minimum, not
  a maximum. Revisit with the lawyer.
- Free text may name people, though the forms ask for descriptions.
  `purge erase` cannot find a person there.
- A lawyer's review of the wording and the commissioners' names
  (before-launch.md).
