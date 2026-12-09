# 0016: Today

Date: 2026-12-01

The API behind the PRD's Today screen and "How you're doing" cards
(section 6.6), from the work that exists so far: cases. Built while the
user was away; review it.

## Decisions

- **`GET /v1/tenants/{tenant_id}/today`** returns at most five tasks, most
  pressing first, and case figures. Any member may ask; what they see
  depends on what their role may read.
- **Tasks are kinds and counts,** not sentences. The web app turns
  `my_cases_overdue` with 2 into "2 of your cases are past their due
  date" in English or French, so the API holds no user-facing text.
  Kinds with nothing to do are left out, and clients skip kinds they do
  not know, so messages and mailings can add theirs later.
- **Today's kinds:** the caller's own overdue cases, the caller's own
  quiet cases (14 days with nothing done), and cases nobody is assigned
  to, which every member who works on cases can pick up.
- **How you're doing** compares cases opened and closed in the last 7
  days with the 7 days before, in plain numbers. Deleted cases are left
  out.
- **A package of its own, `today`, with no tables.** It asks the cases
  module through two methods and will ask the messaging module the same
  way.
- **Volunteers** get no tasks and no figures, since they may not read
  cases.

The getting-started checklist was added to Today later: decision 0053.

## Not yet

- Tasks from messages ("Reply to 4 messages") and mailings ("Your
  newsletter is ready to send"), when those exist.
- Messages answered and mailing results in "How you're doing".
