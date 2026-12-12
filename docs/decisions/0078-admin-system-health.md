# 0078: The admin panel, phase 4: system health

Date: 2026-12-12

## Why

Phase 1 (decision 0075) counted the background jobs that failed in the
last day, and nothing more. Writ's team could not see, from Writ itself:

- which jobs failed, or run one again;
- how each server is set up (SES or files, Meta or the stand-in);
- whether email bounces or complaints are nearing the limits at which
  Amazon SES pauses the whole account, for every workspace at once;
- whether the daily retention purge (decision 0021) still runs.

## Decision

- **The rule still holds:** counts, ids and words only. The panel never
  shows a job's arguments or errors (they can hold what a workspace
  wrote), never a key or a secret, never an address.
- **A System tab** (`/app/admin/system`, `GET /v1/admin/system`) shows:
  - **checks:** the database (the request reached it), Redis (pinged
    live, two seconds at most; `off` without `REDIS_URL`) and the worker
    (running when a worker holds River's leadership, which the API's
    insert-only client never does);
  - **providers:** each a word such as `ses`, `stand-in`, `s3` or `off`.
    The API reports its own (Meta, files, payments, billing, Redis,
    error reporting). The worker's environment is not the API's, so the
    worker records its own (email, Meta, malware scanning, inbound
    email, error reporting) at start-up in `worker_modes`, through
    `record_worker_modes`;
  - **jobs:** counts by state (every job still to finish; finished ones
    over 7 days, with the last 24 hours) and by kind;
  - **email:** mailings and automatic messages sent, bounced and
    complained about over 7 and 30 days, and the five workspaces nearest
    SES's limits (about 5% bounces, 0.1% complaints). Nearness is each
    rate as a share of its limit, the larger of the two, so a few
    complaints count as much as many bounces;
  - **the retention purge:** its latest ten runs, and a warning when
    none finished well in 36 hours (one missed daily run).
- **A Background jobs tab** (`/app/admin/jobs`, `GET /v1/admin/jobs`)
  lists failed and retrying jobs, or one state, newest first: kind,
  workspace (from the job's `tenant_id`), attempts and times.
  - **Run again** (`POST /v1/admin/jobs/{job_id}/retry`) a failed,
    cancelled or retrying job; **cancel**
    (`POST /v1/admin/jobs/{job_id}/cancel`) one still waiting. River's
    own client does both, under a lock the check took; anything else is
    `409 conflict`.
  - **No confirmation step:** each is one click, undone as easily, and
    recorded in the admin activity as `job.retried` or `job.cancelled`.
    A job's id is River's number, so these entries have
    `target_type: job`, no `target_id`, and the id in `metadata.job_id`.
- **Error text stays hidden** here; phase 5 (error tracking) shows what
  went wrong, scrubbed.
- **`purge_runs`** records each `purge retention` run: started, finished,
  outcome and a count per kind. Only the purge tool writes it (as
  `writ_owner`, inside `database.WithPurge`); a run is finished once and
  never deleted, and the purge never purges it. `worker_modes` and
  `purge_runs` are platform-scoped: platform admins read them directly
  under row-level security, as `platform_audit_log`. River's tables and
  workspaces' sends are read through SECURITY DEFINER functions that
  check `is_platform_admin()` first.

## Consequences

- The email counts scan every send of the last 30 days. Fine at pilot
  volumes; an index on `sent_at` or a daily rollup comes when the page
  slows.
- The worker's modes are what the last worker to start said. With
  several workers set up differently, the panel shows one of them.
- A purge stopped hard (killed, not cancelled) stays `running`. The
  overdue warning still shows, since only a run that finished well
  counts.
