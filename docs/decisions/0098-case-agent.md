# 0098: The case agent (part A)

Date: 2026-12-21

Status: proposed (2026-12-21).

The fourth AI assistant (decision 0094; plan in
/docs/proposals/case-agent-plan.md): started on one case, it proposes
the next step, one at a time, and a person approves each before
anything happens. Part B (sending some steps without approval) waits for
the pilot.

## Decision

- **Agencies** (table `agencies`, cases module; /v1/tenants/{tenant_id}/agencies):
  the offices a workspace writes to for the people it helps, each a
  name, an address and the days it usually takes to answer (1-90,
  default 15); at most 200; names unique; deleted softly and purged after
  90 days. Staff read the list; owners and admins keep it
  (`topic.manage`, in Settings beside case topics). Audited as
  `agency.created`, `.updated` and `.deleted`. The agent writes only to
  these: the address comes from the list, never from the model.
- **Starting it** (table `case_agents`, one per case; GET and PUT
  .../cases/{case_id}/agent): staff with `case.write` start, pause or
  stop it, while the case agent is on in Settings -> AI assistants (409
  `assistant_off`) and AI is set up (503). A closed case cannot be
  started (422). Audited as `case_agent.started`, `.paused`, `.stopped`.
  It acts as the person who started it; if they can no longer work cases
  it pauses, and closing the case stops it.
- **When it runs** (River job `assist.case_agent`, unique per case): on
  starting, after each approved step, when the case changes (an edit, a
  note, an email filed by hand or by its subject) through
  `cases.Service.WithChangeHook` and the mail receiver's `OnFiled`, and
  at the day it chose to wait until (9 a.m. on the workspace's clock).
  It does nothing while a step waits for a decision, after five steps in
  a day, in a read-only workspace, or once the assistant is turned off.
- **What it reads**: the case, the person (name, language, addresses),
  notes, history, filed email (opened through a `read_email` tool),
  the agencies and its past steps, all marked untrusted. Sonnet 5.5
  (the strong model), at most four model calls and 4,096 tokens a run,
  metered against the monthly allowance.
- **What it may propose** (one `propose` call, checked by Writ, which
  sends a refusal back to the model to fix): update the person or ask
  them for something (to one of their own addresses), write to an
  agency or remind it (only with consent to act recorded; a reminder only
  to the agency already asked, once its days to answer have passed),
  record a reply (a note, optionally the status open or waiting and a
  due date), close the case (a closing summary), or wait until a day
  between tomorrow and 60 days ahead (no suggestion; shown on the card).
- **Approving** (POST .../suggestions/{id}/approve with `subject`,
  `text`, `note` edits; kept 14 days): emails go from the approver's own
  mailbox (decision 0086; 409 `mailbox_required` or
  `mailbox_needs_reconnect`), on the case, and to an agency through
  `mailboxes.Write.AgencyID`, which the send job checks again (failure
  `agency_gone` if the agency was removed or its address changed). At
  most three emails a case in seven days (422 past that). Consent to
  email and consent to act are checked again. Notes, status and due date
  go through the cases module; closing stops the agent. Audited as
  `suggestion.approved` with the step, never the text.

## Not done

- Part B: steps that go without approval, and quiet hours for them.
- Today does not count steps waiting for a decision.
- An email to an agency shows on the person's timeline as an email
  activity, like any email about their case.
- Not run against real Bedrock.
