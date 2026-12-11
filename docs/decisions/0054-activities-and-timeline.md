# 0054: Activities and a timeline on each person

Date: 2026-12-10

Part one of issue #127. Tasks and their place on Today come in part two.

## What changed

- **Activities** (module `activities`, table `activities`): a call,
  meeting, visit, email, letter, note or other thing that happened with
  a person.
  - Each has a one-line summary (at most 200 characters), optional
    details (at most 10,000), when it happened (not in the future, by
    more than five minutes for clocks that disagree) and who logged it.
  - The summary and details are personal data and are never logged.
  - `POST /people/{person_id}/activities`, and `PATCH` and `DELETE
    /activities/{activity_id}`.
- **Who may do what.**
  - Logging one is `person.write` (owners, admins and staff).
  - Whoever logged an activity may change or delete it.
  - The new `activity.manage` (owners and admins) changes or deletes
    anyone's. Staff also hold `person.delete`, so it could not be reused.
  - Each activity says whether the caller may change it (`editable`).
  - Deleting sets `deleted_at` and is recorded in the audit log
    (`activity.deleted`), by id and kind only.
- **The timeline** (`GET /people/{person_id}/timeline`, package
  `timeline`, no tables).
  - It shows, newest first:
    - activities
    - when the person's cases were opened, closed and reopened (from
      the case history)
    - the mailings they were sent, with what the provider reported
    - consent changes, without their notes
    - conversations linked to them, by their latest message
  - It reads each module through that module's Go functions, in one
    transaction, as Today does.
  - Each kind is there only for a role that may see it elsewhere: cases
    need `case.read`, mailings `mailing.write` and conversations
    `inbox.read`. `show` keeps only some kinds.
- **Paging across five sources.**
  - Each source returns one more item than the page holds. The items
    are merged by time, then by source, then by id.
  - The cursor names the last item's source and id, never a time, as
    for every other cursor (decision 0012). The time is read from that
    source again.
  - A cursor whose item has gone since is `400 invalid_cursor`, and the
    web app starts again from the top.
- **Merging and erasing.**
  - Merging two people moves the duplicate's activities (an `OnMerge`
    hook).
  - `purge erase` deletes the person's activities.
  - `purge retention` deletes those of people it purges, and those
    deleted more than 90 days ago.
- **Web.** A Timeline card on the person page:
  - filters by kind
  - items grouped by day on the workspace's clock, each linked to its
    case, mailing or conversation
  - "Show more"
  - a dialog to log or change an activity, with the day and time typed
    on the workspace's clock

## Why one timeline and not a table of events

Copying every module's events into one table would let them drift from
their source and would need its own erasure. Reading the sources costs
five small queries a page, each on an index of the person.

## The access report

Added later: a person's access report (decision 0042) lists every
activity on them, newest first, with its kind, when, who logged it, the
summary and the details. The web app reads them from the timeline
(`show=activities`), which carries each activity whole; no new endpoint.

## Not done

- Tasks and overdue tasks on Today (part two of #127).
- Activities linked to a case or a mailing.
- A timeline for organisations.
