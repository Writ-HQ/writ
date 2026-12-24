# 0102: Ask Writ answers questions, and only reads

Date: 2026-12-24

Status: accepted.

Part A of [the Ask Writ plan](../proposals/ask-writ-plan.md). Staff ask
about their people, cases and tasks in their own words, in English or
French, and get an answer whose records are links. It is off until an
owner or admin turns it on, like every assistant (decision 0094).

## Decision

- **It only reads.** Its tools are find_people, find_cases, read_case,
  read_person, find_tasks and answer. None writes, so nothing planted in a
  note or an email can make it change or send anything. Preparing work is
  parts B and C, not built.
- **As the person who asked.** Each tool goes through its module's own
  service with that member's role, checked again when the job runs. Asking
  needs `case.read`: owners, admins and staff.
- **Writ counts, not the model.** Searches return totals by status, topic
  and assignee and the number of different people, and show at most 25
  records. An answer with a number that no tool or question gave is sent
  back to be fixed.
- **Records by ref.** The model names a record as `[case:12]`; one that no
  tool returned is refused. Writ turns a full name written out into its
  link when only one record has that name.
- **Answers that claim an action are refused** ("I will email them").
  This is a list of phrases, a net under the instructions, not a proof.
- **One more try.** A small model sometimes answers without looking
  anything up. That answer is dropped and the question asked once more;
  then it fails, and the page says so.
- **Private to whoever asked.** Conversations are under row-level security
  on the workspace and the person: an owner cannot read a teammate's. The
  audit log records that someone asked, not what.
- **Kept 30 days**, then purged. Erasing a person deletes the
  conversations whose searches showed them. The text of a question that
  failed before finding anyone may still name them; it goes within the 30
  days.
- **Limits**: 50 questions a person a day, 20 in a conversation, 12 steps
  an answer, within the workspace's monthly allowance.
- **In the sidebar only while on**, so a workspace without it sees nothing
  new.

The Settings switch also refused the case agent, whose kind the web app
did not know; it knows every kind now, and a test pins the list.

## How well it does

`api/internal/e2e/ask_trial_test.go` asks a real model 41 questions about
a made-up office whose answers are known: counts, filters, summaries,
French, a follow-up, things it must refuse and an instruction planted in a
note. It is run by hand and costs a little.

On Nova Lite, the last four runs had 37, 39, 39 and 39 of 41 right, most
in one to four seconds. Most misses leave out a link or do not say plainly that it cannot
send email. Some are wrong facts: a person who does not speak French in a
list of those who do, or "none" after a search that was too narrow. So the
page says that AI wrote the answer and to open the records. Nova Lite is
only for trying it locally (decision 0100); the trial must be run on Claude
before any workspace turns this on (before-launch.md).

## Not done

- Semantic search: a word that is in no field a search covers finds
  nothing.
- Mailings, forms, posts and events are not covered.
