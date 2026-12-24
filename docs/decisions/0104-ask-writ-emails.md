# 0104: Ask Writ prepares emails, and a person sends them

Date: 2026-12-24

Status: accepted.

Part C of [the Ask Writ plan](../proposals/ask-writ-plan.md). Asked to,
Ask Writ writes one email a person. They show in the plan of
[0103](0103-ask-writ-plans.md), to read, change, leave out and approve,
and go from the approver's own mailbox
([0086](0086-own-mailbox-smtp.md)). Nothing is sent before that.

## Decision

- **The model writes a message once; Writ makes each person's email.** It
  gives who the message is for and the text in each language it needs,
  with `{first_name}`, `{case_number}` and `{my_name}`. Writ fills them in
  and takes the person's language from their record, so nobody gets
  another's name or case number by a slip of the model.
- **Who may not be emailed is left out by Writ, not by the model**: people
  who opted out of email, whose address bounced or reported spam, or who
  have no address. The plan names each one with the reason, and they
  cannot be ticked. It is asked again on approval.
- **People who were never asked are included.** It is one person writing
  about the office's work from their own mailbox, as the "Write an email"
  form allows. Whether 25 alike at once is still that is a question for a
  lawyer (before-launch.md).
- **At most 25 people.** More is a mailing: Ask Writ says so and offers to
  save the list.
- **Everyone who matches, and nobody else.** Asked for "everyone with an
  overdue case", Nova Lite once dropped one of eight and still said
  "everyone". Writ compares the plan with the last search and sends it
  back once when someone is missing or was added.
- **Approving queues; the job of 0086 sends**, at most once, inside the
  mailbox's 200 a day. The plan says "On its way", and an email that
  cannot go is shown on the person's page. Without a working mailbox
  nothing at all is approved, and the page says where to connect one.
- **A last look before sending**: the sentences with dates and amounts
  (as [0101](0101-consent-step-and-check-before-sending.md)), once for all
  the people whose emails say the same.
- **Never to an agency.** Emails go only to people in the records. Asked
  to write to an office, Ask Writ points to the case agent, which checks
  consent to act.
- **What Writ checks in the text**: no gap left to fill, no number that
  nobody gave, no other person's name or case, a greeting that is theirs.
  A date written out for "Monday" is accepted when the calendar agrees.
  Late in the year the model writes "January 4" with the year that is
  ending; Writ puts in the coming one.
- Audited as `assistant.plan_approved` with counts, and each email as any
  other from an own mailbox.

## Limits

- The checks catch names, numbers and gaps, not meaning. A model may add a
  pleasantry or a promise nobody asked for ("We will resume work on your
  case on January 4"). The person reading is the check.
- "Everyone" is compared with what the search found. A search for the
  wrong thing gives the wrong people: the plan shows each name.

## How well it does

The trial has 13 more questions, 66 in all. On Nova Lite the last three
runs had 59, 59 and 58 right, with 2, 0 and 1 of the 13 email questions
wrong. The latest: asked in French to tell someone about their hearing,
it wrote "rendez-vous" (appointment). Most other misses were plain
questions of part A, and differ from run to run. Nova Lite stays for
trying it locally; the trial must be run on Claude first
(before-launch.md).
