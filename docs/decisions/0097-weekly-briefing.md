# 0097: The weekly briefing

Date: 2026-12-21

Status: proposed (2026-12-21).

The third AI assistant (decision 0094; proposal section 4.6): a Monday
summary of the office's week for the person who leads it, read and
approved by the team before it goes.

## Decision

- **When.** Every Monday at 7 a.m. on the workspace's clock, while the
  briefing is on. An hourly River job (`assist.briefing_scan`) asks the
  database function `assistants_on('briefing')`, which says only which
  live workspaces have it on and their time zone, and queues
  `assist.briefing` for those whose clock reads Monday, 7 a.m. Owners and
  admins can also write this week's now (POST .../briefing, 202, audited
  as `assistant.asked`). The scan writes one per workspace and week; one
  asked for by hand always writes. Read-only workspaces get none.
- **What Writ counts itself** (`cases.WeekTx`, through the cases module):
  cases opened and closed in the last seven days against the seven
  before, open now, waiting, past their due date, and new cases by
  topic.
- **What the fast model writes** (Haiku 5.5, one call, 2,048 tokens),
  from the summaries of the week's opened and closed cases (at most 100
  each), marked as untrusted: a headline, up to five themes that two or
  more cases share (with a count Writ caps at the cases opened), and up
  to five solved cases worded so the member could mention them. It is told
  to leave out names and anything that identifies a person; the page
  repeats that to the person approving. Over the allowance, or when the
  answer cannot be read, the briefing carries Writ's counts alone.
- **A suggestion** (subject `week`, one id per workspace and week, kept 7
  days waiting). Owners and admins (`assist.manage`) read it in Settings
  -> AI assistants -> Weekly briefing, change the headline, take out
  themes, edit or take out solved items, and send it (POST
  .../suggestions/{id}/approve with `headline`, `themes`, `solved`), or
  dismiss it. Approving queues `assist.briefing_send` in the same
  transaction and is audited as `suggestion.approved` (the week, never
  the text); without MAIL_FROM it is 503 `provider_not_configured`.
- **Sent** to each active owner once (automatic send of kind `briefing`,
  occasion the suggestion), in the workspace's language, by
  `messaging.Mailer.SendBriefing`: Writ's counts worded by Writ, then
  what was approved, then a line saying the summaries were written by AI
  and checked by the team. A read-only workspace sends nothing.
- **Only owners** receive it: the elected member is expected to be an
  owner. Sending to someone outside Writ is later work.

## Not done

- The inbox and mailings in a sentence each (proposal 4.6): the counts
  come from cases only for now.
- Choosing the day and hour, or recipients other than owners.
- Not run against real Bedrock.
