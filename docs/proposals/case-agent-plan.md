# Case agent: build plan

Status: plan for approval (2026-12-21). Builds section 4.7 of
[ai-assistants.html](ai-assistants.html) on the assistants already in
(decisions 0094 to 0097).

The intake assistant (0096) opens a case. The case agent then works that
case for weeks: it reads what happens on the case, and each time it
proposes **one next step** for a person to approve. Nothing goes out
without approval in this first version.

## Two parts, two pull requests

**Part A, now: every step approved.** The agent proposes and a person
approves, changes or dismisses each step.

**Part B, after the pilot: earned autonomy.** An owner lets the agent do
routine steps alone, with a daily digest. It waits for real approval
records and the lawyers' wording, so it is only planned here.

## Part A in detail

### Turning it on
- The assistant `case_agent` is switched on in Settings -> AI assistants,
  like the others (assist.manage, owners and admins).
- On a case, staff with case.write press **Let the agent work this
  case**, and can pause or stop it there. It runs only on cases it was
  started on, never on all cases.

### When it thinks
The agent runs (Sonnet 5.5, as intake) when something happens on the case:
- it was started;
- an email was filed to the case (the case mailbox, decision 0037);
- a note was added, or the status, due date or agency changed;
- a step it proposed was approved or dismissed;
- a check date it set has come (a River job scheduled for that time).

Each run reads the case through tools, never directly: details, notes,
history, the filed emails, document names, the person's language and
addresses, and the agency. It ends with one proposal, or "nothing to do
until a date".

### The steps it can propose

| Step | What approving does |
|---|---|
| Update to the person | Emails the person, in their language |
| Ask the person for a document | Emails the person, naming what is missing |
| First enquiry to the agency | Emails the agency, consent to act named in it |
| Reminder to the agency | Emails the agency on the same subject, once its usual response time has passed |
| Record what the agency said | Adds a note and changes the status or due date |
| Close the case | Closes it with a short summary, once the person has confirmed |
| Wait | Sets the next check date; nothing to approve |

It never drafts anything about threats or abuse, and never touches
consent. A first enquiry needs consent to act recorded on the case.

### Sending
- Emails go from the **approving person's own mailbox** (decision 0086),
  through the same path as "Email a person". They show on the timeline
  and in the case history as sent by that person, marked "drafted by the
  agent". Without a connected mailbox: 409 mailbox_required, as today.
- Agency emails carry `[Case #N]` in the subject, so a reply that staff
  forward to the case mailbox is filed to the case by itself.

### Agencies
A new list per workspace (cases module, owners and admins): name, email
address, and usual response time in days (for example Passport Program,
15). The case's agency field chooses one. The agent emails only
addresses on this list or the person's own.

### Limits
- One proposal waiting per case at a time.
- At most 5 runs per case a day, and 3 emails per case a week.
- No sending outside 8 a.m. to 8 p.m. on the workspace's clock.
- The monthly AI allowance, read-only workspaces, consent and suppressed
  addresses apply as for everything else.

### What staff see
- A **Case agent** card on the case page: on or paused, the step it
  proposes with the text editable, why it proposes it, and Approve or
  Dismiss.
- The case history shows each step and who approved it.
- Today counts cases with a step waiting.

### Records
- New tables, each under row-level security with a cross-tenant test:
  `case_agents` (assist module: which cases, who started it, state, next
  check date) and `agencies` (cases module).
- Proposals are suggestions (kind `case_agent`), as with intake.
- Audited: started, paused, stopped, each approval, agencies changed.
- Webhooks: none at first.

### Checks
Unit tests for each step's validation, e2e tests for start, propose,
approve, the limits and permissions, and a database test for the new
tables.

## Part B outline (later)
Levels per kind of step (approve each, or done by the agent) for the four
routine kinds only. Writ suggests raising one after 50 approvals in a row
without changes. A level drops back on any edit or undo. A daily digest
lists what the agent did alone. Every change of level is audited.

## Decisions for you
1. **Agency emails:** a list of agencies per workspace (recommended), or
   typing the address on each step.
2. **Agency replies:** staff forward them to the case mailbox for now
   (recommended). Reading staff mailboxes directly is a large separate
   piece of work.
3. **Sending:** from the approving person's own mailbox (recommended,
   matching decision 0086), or from Writ's address.
4. **Part B** waits for the pilot and the lawyers (recommended).

## Not in Part A
Agencies with their own portals or APIs; letters on paper; Facebook and
Instagram messages; acting alone.
