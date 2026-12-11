# 0055: Tasks, and the caller's tasks on Today

Date: 2026-12-10

Part two of issue #127. Part one was activities and the timeline
(decision 0054).

## What changed

- **Tasks** (module `tasks`, table `tasks`): a to-do for the team.
  - Each has a one-line title (at most 200 characters) and optional
    notes (at most 5,000).
  - It may be about a person, and may be for a member.
  - It may have a due day, which is a day on the workspace's clock, not
    a time.
  - It is open or done. A done task keeps when it was done and by whom.
  - Titles and notes may name people. They are never logged, and the
    audit log records a deletion by id only (`task.deleted`).
- **API.**
  - `GET` and `POST /tasks`.
  - `GET`, `PATCH` and `DELETE /tasks/{task_id}`.
  - `PATCH` with `done` marks a task done or opens it again.
  - `clear` empties the person, the assignee or the due day.
- **Lists.**
  - Open tasks are listed soonest due first, with no date last. Done
    tasks are listed latest done first.
  - Filters:
    - `mine`, `assignee_id`, `unassigned` and `person_id`
    - for open tasks, `due=overdue` or `due=today`, on the workspace's
      clock
  - The cursor is a task's id, as for cases. The database finds where it
    sorts.
- **Who may do what.**
  - Tasks are one shared list, with no new permission:
    - `person.read` sees them.
    - `person.write` (owners, admins and staff) adds, changes, completes
      and deletes any of them.
  - Volunteers see none, as they see no people.
  - A task is for whoever adds it unless they name someone else. That
    must be an active member who works with people.
- **A task needs no person.** "Order stamps" is a task too.
- **Members who leave.** A member who leaves or is removed is taken off
  their open tasks (an `OnMemberRemoved` hook). Those tasks show as "for
  no one". Done tasks keep who did them.
- **Merging and erasing.**
  - Merging two people moves the duplicate's tasks (an `OnMerge` hook).
  - `purge erase` deletes the tasks about the person, because their
    titles may name them.
  - `purge retention` deletes the tasks about the people it purges, and
    tasks deleted more than 90 days ago.
  - A task about a person deleted but not yet purged stays, with the
    person shown as deleted.
- **Today.**
  - Two new kinds, `my_tasks_overdue` and `my_tasks_due_today`, between
    the caller's overdue cases and their quiet ones. Today still shows
    at most five lines.
  - Task lines need `person.read`; case lines and figures still need
    `case.read`.
- **Web.**
  - A Tasks section, after Casework:
    - views: mine, everyone's, for no one, and done
    - for open tasks, a filter by overdue or due today
    - tick a task to complete it
    - add, change and delete in a dialog
  - A Tasks card on the person page, whose new tasks are about that
    person.
  - Today's task lines lead to the Tasks section.

## Why tasks are not part of cases

A case is one person's request to the office, with its own history,
consent and documents. Most to-dos are smaller ("call back", "send the
form"), and some are about no one. Putting them in cases would have
meant opening a case for each one.

## The access report

Added later: a person's access report (decision 0042) lists the tasks
about them, open and done (`GET .../tasks?person_id=` for each status),
with the title, notes, due day and when each was added and done. Who a
task is assigned to is about the team and is left out, as the report's
footer says of the audit log.

## Not done

- Reminders by email when a task falls due.
- Tasks linked to a case, a mailing or a list.
- Repeating tasks.
