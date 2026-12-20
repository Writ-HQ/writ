# 0096: The intake assistant

Date: 2026-12-21

Status: proposed (2026-12-21).

The second AI assistant (decision 0094; proposal section 4.1) and the
first agent: the model chooses which of Writ's tools to call, over
several steps, before it proposes anything. It works on email forwarded
to the case mailbox that waits to be filed (decision 0037).

## Decision

- **When it runs.** With the assistant turned on, each forwarded email
  that waits to be filed queues it, in the transaction that records the
  email (`cases.Receiver.OnUnfiled`, set by the worker to
  `assist.QueueIntake`, so cases does not import assist). Anyone with
  `case.write` can also ask for it on an email waiting to be filed (POST
  .../case-emails/{id}/intake, 202, audited as `assistant.asked`; 409
  `assistant_off` or `conflict` for a filed email). One reading per email
  waits at a time.
- **As whom.** The job (`assist.intake`, ids only) runs as the member who
  forwarded the email or asked, through the modules' own services
  (`tenants.Service.Resolve`, `contacts.Service.ListPeople`,
  `cases.Service.ListCases`, `ListTopics`, `GetEmail`), so it sees only
  what that member may. It ends quietly if the email was filed or
  deleted, the assistant was turned off, or the member may no longer work
  cases.
- **The agent.** The strong model (Sonnet 5.5), at most 8 steps and 4,096
  tokens a step, with four tools: `find_people` (search by address,
  phone or name; five at most), `person_cases` (a person's open cases),
  `case_topics`, and `propose`. The email is marked as untrusted. The
  tools only read; nothing changes until someone approves.
- **The proposal is checked by Writ.** `propose` accepts only a person
  `find_people` returned, a case `person_cases` returned for that person,
  a topic `case_topics` returned, a due day from today on, a summary of
  200 characters at most, an address that looks like one, and a reply in
  English or French. A mistake goes back to the model to fix (a tool
  error), so the agent cannot name a record it never saw. Not casework
  needs a one-line reason, in the workspace's language.
- **The result is a suggestion** (subject `case_email`, 14 days) with
  outcome `proposed`, `over_allowance` or `failed`, the person (existing,
  or new with what the email says), the case (an open one, or a new one
  with summary, topic, agency and due day) and a drafted reply in the
  writer's language. Never proposing is `failed`, not a failed job; a
  tool that breaks (the database) retries the job.
- **Approving** (POST .../suggestions/{id}/approve, `summary` to change a
  new case's): adds the person if new, opens the case if new, and files
  the email on it, each through its module as the person approving, with
  their permissions. The steps are in separate transactions: the
  suggestion is taken first (approved), and if a step is refused (422
  `validation_failed`) what was made is written into it and it waits
  again, so approving again carries on without making anything twice.
  Audited as `suggestion.approved`. A proposal that is not casework, or
  could not be made, is 409 `conflict`.
- **The reply is never sent by Writ.** The card shows it to copy and send
  from the member's own email. Sending it from Writ would need a
  sending identity per member and a consent check for one-to-one email;
  that is later work.
- **Kept 30 days**, like an email no one files, decided or not: a
  proposal holds what the email said and may name someone who is not a
  person in Writ. Erasing a person removes proposals about them (an
  approved one names them).
- **Web.** A card on the forwarded email's page: ask, wait (polling), then
  the proposal marked "Written by AI", with the summary editable, the
  reply to copy, and Approve or Dismiss.

## Not done

- The social inbox: messages there are conversations, not emails, and
  have their own flow (decision 0024). Same agent, other tools; later.
- Consent to act: the reply asks for it when the office will need it;
  recording it stays a person's step on the case.
- Not run against real Bedrock; the prompts will need tuning on real
  (consented, pilot) email before anyone relies on it.
