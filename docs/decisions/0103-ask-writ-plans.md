# 0103: Ask Writ prepares work, and a person approves it

Date: 2026-12-24

Status: accepted.

Part B of [the Ask Writ plan](../proposals/ask-writ-plan.md). Asked to,
Ask Writ prepares tasks, notes on cases and saved lists. They show under
its answer, where whoever asked can change, leave out and approve them.
Nothing is saved before that.

## Decision

- **One tool more, `propose_plan`, which changes nothing.** Writ checks
  each item before it is kept: a person or case that a tool returned, a
  team member who may take tasks, a date from today on, no number that
  nobody gave, at most 25 items.
- **Offered only when asked for.** The tool is there only if the question
  asks to make a task, a note or a list, by its words (`asksFor`), and
  only for those kinds. With it always there, Nova Lite prepared notes and
  lists on half of the plain questions. A request worded in a way the
  list of words misses gets an answer that says it cannot; asking for "a
  task" or "a list" works.
- **Private, in its own table.** `ask_plan_items` is under row-level
  security by tenant and user, like the conversation, and goes with it (30
  days, or when someone in it is erased). The plan first said
  `assist_suggestions`, which the whole team can see.
- **Approved at once, not by a job.** Approving does the ticked items
  during the request (POST
  .../ask/{conversation_id}/messages/{message_id}/approve). The plan said
  a job, but these are at most 25 quick changes to Writ's own database,
  and the person sees each result straight away. Emails (part C) will
  need a job.
- **Never twice.** Each item is done by its own module (`tasks.CreateTx`,
  `cases.AddNoteTx`, `contacts.CreateListTx`) as the approver, with their
  permissions checked again, in the transaction that marks it done, under
  a lock. Approving again, or twice at once, repeats nothing.
- **One that fails does not stop the rest.** It says why (the record is
  gone, that person cannot take tasks, the list's name is taken, the text
  will not do) and can be changed and approved again.
- A plan can be approved for 7 days, also if the assistant has been turned
  off since. Audited as `assistant.plan_approved` with kinds and counts,
  never text.
- **An answer may not say that work is done** when it waits for approval,
  nor offer a plan there is none of, nor leave out what it could not
  prepare. Like part A's, these checks go by phrases: a net, not a proof.
  The plan on the page is what counts, and it says what is saved.

## Limits

- A list keeps people by what is on their own record. "The people whose
  cases are overdue" cannot be a list, and Ask Writ says so.
- A task has a person, not a case: Writ's tasks have no case. Its title
  names the case.

## How well it does

The trial (`api/internal/e2e/ask_trial_test.go`) has 12 more questions,
53 in all. On Nova Lite the last two runs had 50 of 53 right. One plain
question was wrong in both: which cases closed in the last 7 days, where it
named an old one. Nova Lite stays for trying it locally; the trial must be
run on Claude first (before-launch.md).
