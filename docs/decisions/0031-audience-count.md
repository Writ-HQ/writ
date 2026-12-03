# 0031: Counting a draft mailing's audience

Date: 2026-12-03

`GET /v1/tenants/{tenant_id}/mailings/{mailing_id}/audience` (added in
PR #65, decision 0027) returns how many people a draft would go to now,
and in which language. Decision 0001 says the API has no total counts,
because they are slow under row-level security and leak list sizes, and
decision 0017 says a list does not say how many people it has. This note
records the exception, which PR #65 made without saying so.

## Decision

- **The audience count is allowed, and is the only total count in the
  API.** Before pressing Send, an office needs to know whether a mailing
  will reach 3 people or 3,000, and whether it will reach anyone; "No one
  can be emailed" after pressing Send is too late. Lists, `/people` and
  every other list endpoint still have no counts.
- **Who may call it:** `mailing.write`: owners, admins and staff.
  Volunteers get `403`, as for every mailing endpoint. It is not audited:
  it reads nothing a staff member cannot already read.
- **It is the send, without the sending.** Counting and sending share one
  code path (`messaging.eachRecipient` over `contacts.EachEmailable`), so
  the rules cannot drift: on the list (or everyone), not deleted, with an
  email address (the first is used), not opted out of email, opted in
  when `require_opt_in` is on, and not at an address that has bounced or
  complained in this tenant. `contacts.EachEmailable` chooses people by
  the same walk as `contacts.EachPerson` (one `ListPeople` query, by the
  list's saved filter); an end-to-end test checks the two agree.
- **Only for drafts.** A mailing being sent or sent answers `409`; its
  `recipient_count` says how many it went to.

## What it can reveal

- **How many people a list matches.** Anyone who can call it (owners,
  admins, staff) can already page through any list's people and
  `/people`, so a count tells them nothing new. Volunteers, who see only
  lists assigned to them, cannot call it.
- **Whether one address is suppressed.** Staff can make a list that
  matches one person, turn `require_opt_in` off, and count: `0` for a
  person who has an address and has not opted out means their address
  bounced for good or complained. Suppressions are not otherwise shown
  per person (only as totals on a sent mailing). **We accept this:**
  staff already read every person's details and consent history, and a
  complaint also shows there as an opt-out (`spam_complaint`). Knowing
  an address bounced is useful (the address should be corrected) and is
  no more sensitive than what they can see now. If a role is added that
  may write mailings but not read people, revisit this.

## Cost and limits

- **Read lightly.** For each batch of 500 people, the count runs four
  queries: the `ListPeople` walk (keyset on the `people_list_order`
  index), each person's first address, their latest consent to email
  (on the `consent_events_latest` index), and the suppressed addresses
  among them. Sending uses the same queries; before this it loaded whole
  people (phones, tags, custom fields, households: up to eight queries a
  batch).
- **Bounded in time.** The whole count has ten seconds
  (`messaging.countTimeout`); past that the API stops it and answers
  `503 service_unavailable`. Sending has no such limit: it runs once, in
  the transaction that starts it.
- **Off the page's critical path.** The web app renders the draft first
  and asks for the count afterwards, from the browser through a server
  action, showing "Counting…" and, if it fails, a line saying so with a
  retry. It asks again only when a save changes who the draft goes to
  (list, opt-in, languages written), not on every save. Send stays
  disabled until the count is known and is above zero.
- **A count, not a promise.** People change between counting and
  sending; the send fixes the audience again (decision 0022).

## Not done

- No caching of the count. If tenants grow to where ten seconds is not
  enough, count with one aggregate query per list filter, or keep a
  count updated in the background.
