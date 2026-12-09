# 0058: Scheduled mailings

Date: 2026-12-10

Teams want a mailing to go out at a set time, such as a newsletter at
9 a.m. on a Tuesday, without someone pressing Send at that moment. This
is part 2 of issue #126.

## Decision

- **A new status, `scheduled`.** Owners and admins (`mailing.send`)
  schedule a draft for a time at least a minute and at most 365 days
  ahead (`POST .../mailings/{id}/schedule`). Scheduling it again moves
  it. `POST .../unschedule` returns it to draft. The web app picks the
  time on the workspace's clock (decision 0030).
- **Checked twice.** When scheduled, the mailing is checked as sending is:
  - the mail settings are set
  - it has text
  - its list still exists

  At the time, a River job (`mailing.scheduled_send`, enqueued with the
  schedule in the same transaction) checks again, including that the
  person who scheduled it is still an owner or admin and that someone
  would get it. If anything fails, the mailing returns to draft with
  `schedule_failure` (`not_allowed`, `no_settings`, `list_gone`,
  `no_recipients`), and the failure is recorded in the audit log with no
  actor. Nothing is sent.
- **The audience is fixed when it goes out**, not when scheduled, by the
  same `startSending` that Send uses. It is then sent as the person who
  scheduled it (`sent_by`).
- **Changing a scheduled mailing returns it to draft**, even when staff
  change it. What an owner or admin approved for sending is never sent
  changed. Deleting a scheduled mailing also stops it. Send on a
  scheduled mailing sends it now.
- **Stale jobs do nothing.** The job carries the time it was scheduled
  for and who scheduled it. If the mailing's time or scheduler has
  changed, or it is no longer scheduled, the job ends quietly. A mailing
  is therefore sent at most once whatever happens to old jobs.
- **Audited:** `mailing.scheduled`, `mailing.unscheduled` (reason
  `unscheduled`, `changed` or `deleted`), `mailing.schedule_failed`, and
  `mailing.sent` with `scheduled: true`.

## Not now

- Telling the scheduler by email or on the overview when a schedule fails;
  the mailing's page and the activity log say so for now.
- Sending at each person's own local time.
