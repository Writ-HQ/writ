# 0027: The remaining screens

Date: 2026-12-03

Email, Signup forms, Volunteers, Inbox and Posts (pull requests 53 to 57),
built to the conventions in 0026. Every section in the sidebar now has a
real page: the placeholder for unbuilt sections is gone, and a test fails
if a section has no page. Auto-replies is out of the sidebar until there
is an API for it (pull request 52). None of these screens has run against
a real API yet; each has unit tests and a build.

## Decisions

- **Mail settings live on the Email page,** not Settings: staff need to
  see there whether anything can be sent. Owners and admins edit them;
  staff see them read-only.
- **A 503 from sending or a test means "email is not set up on this
  server".** The API also uses 503 for other outages, so this can be
  wrong; a distinct error code would fix it (gaps, below).
- **Signup forms open and close only through their buttons.** The editor
  never sends `status`, so a stale editor cannot undo an open or close.
  Forms give tags; new tags are made in Contacts. No embed snippet yet
  (0023 lists it as not done).
- **Volunteers.** Giving or taking a list re-reads the list and the team
  just before the change, then computes the whole assignee set (the PUT
  replaces it), dropping members no longer on the team. Only active
  volunteers can be given a list from this page.
- **Posts use Eastern time (America/Toronto)**, labelled on every time,
  because tenants have no time zone (gaps, below). A time skipped when
  daylight time starts is refused; a repeated hour is taken the first
  time. A post goes to one Facebook Page; Instagram waits for pictures
  (0025). One text per post: the form suggests writing both languages in
  it.
- **Connecting Facebook and Instagram** is configured in the web app,
  because the API has no app id or redirect URI:
  - `META_APP_ID` (server only) turns on Facebook Login.
  - Redirect URIs to register with Meta: `<APP_URL>/en/app/inbox/connect`
    and `<APP_URL>/fr/app/inbox/connect`.
  - Scopes asked for (`META_SCOPES` in web/src/lib/inbox/inbox.ts):
    `pages_show_list`, `pages_manage_metadata`, `pages_messaging`,
    `instagram_basic`, `instagram_manage_messages`, `business_management`.
    They must match what the real Graph API client needs, and pass App
    Review.
  - `META_STAND_IN=true` connects the API's stand-in without Meta, for
    testing; it is ignored in production.
  - Neither set: the page says "Not set up yet" and shows no button.
  - The state is a random value in an httpOnly cookie tied to the
    workspace, used once; Meta's code is sent to the API once, never
    retried.

## Gaps in the API found while building them

- **No screen makes a list.** Volunteers can only be given lists that
  exist, and the web app cannot create one yet.
- ~~**Tenants have no time zone.** Posts, due dates and Today use Eastern
  time; an office in another province has to convert.~~ Fixed 2026-12-03
  (decision 0030).
- ~~**No recipient count before sending** a mailing.~~ Fixed 2026-12-03:
  `GET .../mailings/{id}/audience` counts a draft's audience by the rules
  sending uses (one shared walk, `eachRecipient`), by version; the Email
  screen shows it and blocks Send at zero.
- ~~**`service_unavailable` is ambiguous** for mailings (not set up, or an
  outage).~~ Fixed 2026-12-03: `provider_not_configured` (503, not
  retried) for email and Meta.
- ~~**List assignees have no version,** so two people changing the same
  list at once can overwrite each other.~~ Fixed 2026-12-03:
  `assignees_version`, 409 on a stale one.
- ~~**A removed member keeps their list assignments,** and gets them back
  if invited again.~~ Fixed 2026-12-03: leaving or being removed takes
  them off every list.
- ~~**Posts are ordered by id only,** so "soonest first" holds within one
  page; who sent a post back, and when, is not recorded.~~ Fixed
  2026-12-03: `order=scheduled` lists the next to go out first across
  pages, and posts carry `sent_back_by` and `sent_back_at` (decision 0025).
- ~~**Conversations carry the account's id but not its name,** and there is
  no unread filter or count.~~ Fixed 2026-12-03: `account_name` on every
  conversation, `unread` on the list, and `GET .../inbox-summary` for the
  sidebar badge (decision 0024).
- **Signup forms add people to tags only,** not lists; the consent wording
  cannot be set per form.
