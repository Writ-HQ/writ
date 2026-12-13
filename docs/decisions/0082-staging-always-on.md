# 0082: Staging is always on

Date: 2026-12-14

## Why

Staging ran only on weekdays from 08:00 to 20:00 Toronto time (issue
#81): services scaled to zero and the databases stopped outside those
hours. The team works on staging in the evenings, at weekends and from
more than one time zone, and a stop at a fixed time kept getting in the
way: deploys failed at night, and sign-in and the API went away
mid-session.

## Decision

- **Staging's `office_hours` is null.** The API, worker, web app,
  Zitadel and both databases run all the time, as in production. The
  purge runs nightly at 03:30 Toronto time, and no alarm is muted.
- **The backup and maintenance windows go back to the module's
  defaults** (07:00-08:00 UTC daily, Sunday 08:30-09:30 UTC): night in
  Canada, now that the database runs then.
- **The schedule stays in the code** (`office_hours.tf`), to turn back
  on if staging's cost matters more than its hours. The runbook says
  how.

## Cost

The services and the two small databases run about 168 hours a week
instead of 60, roughly 2.8 times their compute cost: on the order of
30 to 40 USD a month more for staging. The budget alerts (20, 40 and 60
USD) stay as they are and will say if it is more.
