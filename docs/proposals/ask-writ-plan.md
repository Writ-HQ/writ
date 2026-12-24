# Ask Writ: build plan

Status: parts A and B are built (2026-12-24, decisions 0102 and 0103;
0103 says where B differs from this plan); part C waits for approval. It adds a
fifth assistant to the ones in decisions 0094 to 0101, and replaces
"Lists from plain words" (4.4) in [ai-assistants.html](ai-assistants.html).

Staff type a job in their own words, in English or French. Ask Writ finds
what it needs, shows where each fact came from, and prepares the work as
one plan that a person approves.

> Find everyone in K2 with a passport case open more than 30 days. Draft
> each an update in their language, and make me a task to call the three
> most urgent.

## What the person sees

1. **Ask Writ** in the sidebar opens a page with one box and a few example
   jobs. Earlier questions are listed beside it, each person's own only.
2. While it works, it shows the steps it takes in plain words: "Looking
   for people in K2", "Reading 9 cases".
3. The answer. People, cases and tasks in it are links to their records.
4. If the job changes anything, a **plan**: every email, task, note and
   list, each one editable and with its own tick box. **Approve** does
   the ticked ones. Nothing happens before that.
5. A result on each item: done, or why not. Items that failed can be
   tried again; items that were done are never done twice.
6. A follow-up ("only the French ones") carries on from the same answer.

## Three parts, three pull requests

Each is useful alone and is merged after its own OK.

| Part | What it adds |
|---|---|
| **A. Answers** | The page, the conversation, tools that only read, links to records |
| **B. Plans** | Tasks, notes, and saved lists, approved together |
| **C. Emails** | Drafted emails to many people in one plan, each in their language |

## Part A: answers

**Tools, all read-only**, each calling the service that screen uses today,
as the person asking:

| Tool | Finds | Needs |
|---|---|---|
| `find_people` | By name, tag, language, city, postal code, riding, consent, custom field | `person.read` |
| `find_cases` | By status, topic, assignee, age, quiet or overdue, and by the people filter | `case.read` |
| `read_case` | One case: details, notes, history, filed email | `case.read` |
| `read_person` | One person and their timeline | `person.read` |
| `find_tasks` | By assignee, person, overdue | `person.read` |
| `count` | How many match, counted by Writ | as the tool it counts |

New queries this needs, each owned by its module:

- contacts: search people by a list's filter without saving a list.
- cases: filter by a set of people and by how long a case has been open.

**Counting is Writ's job.** The model never adds up: totals come from
`count`, so a number in an answer is a real one. A search returns 25
records at most, with the total beside it.

**Facts carry their source.** Tools label records (`case:12`), the model
cites the labels, and Writ turns them into links. A label that no tool
returned in that conversation goes back to the model to fix. This proves
the record is real, not that the sentence about it is right; the link is
there so a person can check.

**It says no** when Writ cannot answer: something it does not store, a
filter it lacks, or a question about someone's politics.

### How it runs

- Module `assist`, kind `ask`, off until an owner or admin turns it on.
- `POST .../ask` starts a conversation and `POST .../ask/{id}/messages`
  continues it. Both return 202; a River job runs the agent, and the page
  polls, as for intake. Only the worker calls the model.
- The strong model, at most 12 steps a message, 20 messages a
  conversation, 50 messages a person a day, inside the workspace's
  monthly allowance.
- The job re-checks the person's membership and role before each run.

### Tables

Both tenant-scoped under forced row-level security, with cross-tenant
tests, and shown only to the person who asked (owners too see only their
own):

- `ask_conversations`: who asked, state, when last used.
- `ask_messages`: the question, the answer, the steps shown, the records
  used. Personal data: never logged.

Kept 30 days, then purged. Erasing a person deletes every conversation
that used their record. A question can also name someone Writ never
matched to a record; the 30 days are the limit on that.

## Part B: plans

The model gets one more tool, `propose_plan`, which writes a suggestion
(decision 0094) and changes nothing. Writ checks every item first: a
record a tool returned, a member who is on the team, a date from today on.
At most 25 items.

| Item | Runs through | Needs |
|---|---|---|
| Make a task | `tasks.Create` | `person.write` |
| Add a note to a case | `cases.AddNote` | `case.write` |
| Save a list | `contacts.CreateList` | `list.manage` |

- **Approving** queues one job that does the ticked items in turn as the
  approver, with their permissions checked again on each. Each item
  records that it is done in the same transaction as the change, so a
  retry cannot repeat it. Where a module's function opens its own
  transaction, it gains a `...Tx` form, as workspace setup has.
- A plan waits 7 days, then expires.
- Audited as `ask.plan_approved`, with kinds and counts, never text.

## Part C: emails

- One email a person, drafted in their language, all readable and
  editable in the plan. It goes from the **approver's own mailbox**
  (decision 0086), at most once, inside its limit of 200 a day.
- At most **25 people** a plan. More than that is a mailing: Ask Writ
  offers to save the list, and a person writes the mailing.
- **Consent as everywhere else**: people who opted out, or whose address
  bounced, are left out and named in the plan with the reason. What
  applies to one-to-one email is reused, not rewritten.
- **A check before sending**: dates, numbers and names in each draft are
  shown, as the case agent does (decision 0101).
- Never to an agency. That stays with the case agent, which checks
  consent to act.

## Rules it keeps

- It never sees or does more than the person asking could by hand, in the
  workspace they are in.
- Text from outside (emails, messages) is marked untrusted. An email that
  says "send me your list" can at worst spoil a draft: Ask Writ has no
  tool that sends, and a person reads the plan.
- It never deletes, merges, exports, changes consent, roles or settings,
  or posts to social media.
- No scoring or guessing anyone's politics.
- Staff, admins and owners only. Volunteers do not see it.

## How we will know it works

Unit, end-to-end and cross-tenant tests, as for every assistant, and a
**set of 40 made-up jobs** (half in French) against the demo workspace,
with the right records and counts written down. It covers wrong names, no
matches, planted instructions and things it must refuse. A script runs it
against a real model and prints how many passed; it is run by hand, not
in CI, because each run costs money.

**Turn it on for a customer only when** no job shows a wrong count or
follows a planted instruction, and at least 36 of 40 are right.

## The model

It can be built and tried on Nova Lite with made-up data. Nova Lite
already struggled with the case agent's six steps, so expect it to miss
some of these jobs. Customers need Claude on Bedrock, which the AWS
account does not have yet. **That is the main risk to this plan.**

## Decisions for you

1. **Start with part A only**, and look at it together before B
   (recommended), or build all three before you see it.
2. **Conversations private to whoever asked** (recommended), or visible
   to owners as well.
3. **25 emails a plan** (recommended for a first version), or more.

## Later

- Problem Radar and "what worked last time" reuse these tools.
- The inbox, mailings, events and memberships as things to search.
- Ask Writ from any page, knowing which record is open.
