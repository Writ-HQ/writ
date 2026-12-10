# 0061: Subject tests

Date: 2026-12-10

Teams want to try two subject lines on a small part of a mailing's
audience, then send the better one to everyone else (issue #136, split
out of #126).

## Decision

- **A draft may carry a test of subject B** (`ab_test` on create and
  update; `clear: ["ab_test"]` removes it). Subject B is written in each
  language the mailing is written in, and in no other, and differs from
  subject A, the mailing's own. The test also has:
  - a share for each group: 10, 15, 20 or 25%;
  - a wait of 1 to 24 hours.

  Staff may set it up, like the rest of a draft. Only the subject is
  tested; the body, picture and audience are the same for everyone.
  Removing a language from the draft removes subject B in it (and the
  test, if no subject is left); adding a language needs subject B in it.
- **At least 1,000 people.** Sending or a scheduled send refuses a
  mailing with a test whose audience is smaller: `409
  audience_too_small`, or `schedule_failure: audience_too_small`.
  Smaller groups tell nothing. The audience count returns the size of
  each group (`test_group`).
- **Sending draws the groups.** The audience is fixed as before
  (decision 0022). Then `share` percent of it is drawn at random into
  each of groups A and B (`mailing_recipients.variant`), and everyone
  else is `held`. The mailing is `testing` until `test_ends_at`. A
  scheduled mailing starts its test at its time. A person is in one
  group only, and gets that group's subject in their language. The draw
  is across both languages together.
- **How the winner is chosen**, when the wait ends (job
  `mailing.test_decide`):
  - **Clicks counted** (`MAIL_TRACK_CLICKS`, decision 0044): the higher
    click rate among those sent wins. A tie, including no clicks at all,
    goes to A.
  - **Clicks not counted:** an owner or admin chooses
    (`POST .../mailings/{id}/winner`), from each group's results
    (`stats_by_variant`: delivered, bounces, complaints, unsubscribes).
    If no one has chosen 24 hours after the end, A goes.

  An owner or admin may also choose before the end, once both groups
  are sent. Opens are still never counted.
- **The rest get the winner**, at once, and the mailing is `sending`
  again. Each person is still sent at most once. `winner` records which
  subject won, how (`clicks`, `chosen` or `fallback`), who chose it and
  when. The access report shows each person the subject they got.
- **Two send jobs never overlap.**
  - The groups are sent by a `mailing.send` job marked `test`. It sends
    no one else and never finishes the mailing.
  - The rest are sent by an ordinary job, enqueued when the winner is
    chosen.
  - A winner can be chosen only once no one in the groups is waiting or
    being sent. A deciding job that finds them still going waits ten
    minutes and tries again.
  - If the groups' job gives up, on its last attempt (a provider down
    for longer than its retries), whoever in the groups was never tried
    is cancelled and whoever was mid-send is marked failed, so the test
    can still end and the rest can still be sent. This is recorded as
    `mailing.test_groups_failed`. A deciding job still waiting 48 hours
    after the end fails, and its failure is reported, since by then
    something else is wrong.

  A send job marks as failed anyone left "being sent" when it finds no
  one left to send to. Without this rule, a job finishing could fail
  people the other job was still sending to.
- **Cancelling** a testing mailing cancels the held rest; what was sent
  stays sent.
- **A test email** (`POST .../test`) sends each subject in each
  language.
- **Audited:** `mailing.sent` carries the test's share, wait and group
  size, and `mailing.winner_chosen` records the variant, how it was
  chosen and how many were waiting. An automatic choice has no actor.
- **The web app** (/app/email/[id]): a draft has a "Subject test"
  section (subject B in each language being written, the size of each
  group, the wait), and the send panel gives the size of the groups and
  refuses an audience under 1,000 (scheduling too, when the count is
  known; it is checked again at the time). While testing, the results show the
  test groups going out, then each group's subject and results side by
  side (click rates when clicks are counted), when the test ends and
  what happens then, and, for owners and admins once both groups are
  sent, a button to send each subject to the rest. The page reloads
  every few seconds while groups are sent and every minute while the
  test waits. Once chosen, the winner and how it was chosen are shown.
- **Whether clicks are counted** is `clicks_counted` on the mail
  settings, so the web app can say how the winner will be chosen. The
  API reads `MAIL_TRACK_CLICKS` for it, as the worker does, and reports
  true only with `MAIL_FROM` set too, as the worker counts clicks only
  when it sends. The API and the worker must be given the same value;
  Terraform passes both, and locally it is up to whoever runs them. Only
  the worker decides by it.

## Not now

- Testing anything but the subject (the body, the sending time).
- More than two subjects.
- Choosing the winner by something other than clicks when they are not
  counted, such as unsubscribes. There are too few of them to decide on.
- Telling the team when a test ends and is waiting for their choice. The
  mailing's page says so.
