# 0095: The compliance check

Date: 2026-12-21

Status: proposed (2026-12-21).

The first AI assistant (decision 0094; proposal section 4.3). A second
pair of eyes on a mailing draft before it goes, built for Canadian
offices and organisations.

## Decision

- **Asked for, not automatic.** Someone with `mailing.write` presses
  "Check this draft" on a draft or scheduled mailing (POST
  .../mailings/{id}/compliance-check, 202; audited as
  `assistant.asked`). It needs the assistant turned on in the workspace
  (409 `assistant_off`). One check per mailing waits at a time.
- **A River job** (`assist.compliance_check`, ids only) reads the draft
  as whoever asked, in their transaction, through
  `messaging.MailingTx`. It ends quietly if the draft was sent or
  deleted, the assistant was turned off, or the person may no longer
  write mailings.
- **Writ's own rules first**, worded by the app: only one language
  (note), a picture without a description in a language that is
  written (warning), sending to everyone not opted out (note).
- **Then one call to the strong model** (Sonnet 5.5), the draft marked
  as untrusted, asking for three things rules cannot see:
  `language_match` (the English and French say different things:
  dates, times, places, numbers, links, missing sentences; only when
  both are written), `partisan` (asking for votes or donations,
  attacking or praising a party, slogans; only in an office) and
  `plain_language` (at most three hard sentences). Explanations and the
  summary are in the workspace's language (decision 0093).
- **The answer is checked, not trusted**: unknown checks, checks that do
  not apply (partisan outside an office, language_match with one
  language) and empty explanations are dropped; severities are set by
  Writ; an excerpt that is not in the draft is cleared; lengths are
  capped.
- **The result is a suggestion** (`compliance_check`, subject `mailing`,
  seven days) with `outcome`: `checked`, `over_allowance` (the monthly
  allowance is used: rules only) or `failed` (the model could not
  answer: rules only). A throttled model is retried up to four times.
- **It never blocks.** The panel on the draft says "Written by AI",
  shows when the draft has changed since the check, and can be
  dismissed. Writ's hard rules (consent, suppressed addresses) are
  unchanged.

## Not yet

- Posts (scheduled social posts) and election-period reminders: the
  rules for election periods wait for the election lawyer (PRD section
  11).
- Recording the check with the send, and measuring how often staff
  agree with it.
- Checking links (Writ does not fetch them).
