# Events

Status: built, 2026-12-12 (issue #194). See decisions/0071, which lists
where the build is simpler than this plan.

Town halls, fundraisers, volunteer nights and open houses: a page where
people say they are coming, a list of who is, and check-in at the door.
It reuses what shifts (0063) and petitions (0068) already do for public
pages, double opt-in and consent.

## Who gets it

Every kind of workspace, with no pack. An office holds town halls, a
charity holds fundraisers and a business holds open houses. Nothing
about an event is political or kind-specific.

| | Owner | Admin | Staff | Volunteer |
|---|---|---|---|---|
| See events and RSVPs (`event.read`) | yes | yes | yes | |
| Add and change events, add people, check in (`event.write`) | yes | yes | yes | |
| Delete events, remove an RSVP (`event.manage`) | yes | yes | | |

## Tables (migration 00085)

All are tenant-scoped with forced RLS, and each has cross-tenant tests.

- **`events`**:
  - titles in English, French or both (200 characters);
  - descriptions in each language (8,000);
  - a place (one line, 300), an online link (https only, 500), or both;
  - starts_at and ends_at (at most 7 days apart), shown on the
    workspace's clock;
  - capacity (1 to 100,000, or none for unlimited);
  - public or private, and a 12-character key for its page;
  - status draft, open or cancelled (cancelled keeps the page, which
    says so);
  - deleted_at.
- **`event_rsvps`**:
  - the person (null while pending);
  - status:
    - `pending`: asked on the page, not yet confirmed; holds no place;
    - `going`;
    - `waitlisted`;
    - `cancelled`;
    - `attended`;
    - `no_show`;
  - source page or staff, keep_informed, reminded_at, checked_in_at
    and by whom;
  - for pending rows only: what the person typed (name, email,
    language), cleared on confirming, as shifts do.
  - One live RSVP per person per event.

Lookups across workspaces go through `find_event` (by key) and
`find_event_rsvp` (by token hash), as shifts and petitions do.
`consent_events` gains the source `event`.

## Places and the waitlist

- Going, attended and no-show RSVPs take a place. Pending RSVPs take
  none: the place is decided when the link is confirmed, so a stranger
  cannot hold places with fake addresses.
- When the event is full, a confirmed RSVP is waitlisted and told so.
- When a place frees up (an RSVP is cancelled or removed, or capacity is
  raised), the earliest waitlisted RSVP becomes going in the same
  transaction. A job (`event.promoted`) then emails them their place.
- Staff adding someone to a full event get `409 event_full`, unless
  they choose to waitlist them.
- Attended and no-show can be set only once the event has started.
- Lowering the capacity below the places taken is refused (409).

## The public page

- `GET /v1/event?key=` returns a public, open event not yet over, with
  the places left (or "full: waitlist") and the workspace's time zone.
  It never returns the event's id. The online link is **not** on the
  page: it goes only in the emails to people who are going, so the
  page does not invite gatecrashers.
- `POST /v1/event/rsvp` (202) takes a name, email, language,
  keep_informed and a hidden honeypot field. It emails a link to
  confirm (job `event.link`, through linktoken). The same address for
  the same event within a day gets nothing more. Without MAIL_FROM it
  is 503.
- `GET /v1/event/confirm?token=` shows what the link is for and changes
  nothing, because mail scanners open links. `POST` confirms:
  - it finds or adds the person (`contacts.AddFromSignup`);
  - it records consent (source `event`) only with keep_informed;
  - the person becomes going or waitlisted;
  - someone already going keeps their RSVP.
  - The link stops working after 7 days, or when the event is cancelled,
    deleted or over.
- Web: `/[locale]/events/[key]`, its framable `/embed` and
  `/[locale]/events/confirm`.

## Emails (River jobs, worker)

All of these are sent in the person's language and hold nothing they
typed except their own address.

- `event.link`: confirm your RSVP.
- `event.confirmed`: you're going, or you're on the waitlist. It
  includes the online link and the place.
- `event.promoted`: a place opened up and you're going.
- `event.reminder`: an hourly scan sends it to everyone going with an
  email address, once each (reminded_at), when the event starts within
  the next 24 hours and has not started. A read-only workspace sends
  none (tenants.ReadOnlyNow).
- When an event is cancelled with "tell people" ticked, `event.cancelled`
  goes to those going and waitlisted.

These emails are about something the person asked for, so they do not
need consent to email. Opting out of email does not stop them, but a
bounced or complained address does. This goes to the lawyer's list.

## API (spec first)

- `/v1/tenants/{tenant_id}/events`:
  - GET lists events, `when=upcoming|past`, with a cursor.
  - POST adds an event.
- `/events/{event_id}`: GET, PATCH (with `clear`), DELETE (event.manage).
- `POST /events/{event_id}/cancel`, with `notify`.
- `/events/{event_id}/rsvps`:
  - GET lists RSVPs, filtered by status, with a cursor.
  - POST (staff) adds a person as going or waitlisted.
- `PATCH /events/{event_id}/rsvps/{rsvp_id}`: status, including check-in.
- `DELETE /events/{event_id}/rsvps/{rsvp_id}` (event.manage).
- `GET /people/{id}/events`: a person's RSVPs, for the person page and
  the access report.
- Error code `event_full`.
- Nothing is open to API keys or webhooks yet.

Each change is recorded in the audit log: `event.created`, `.updated`,
`.cancelled`, `.deleted`, `event_rsvp.created`, `.confirmed`,
`.status_changed`, `.removed` and `.promoted`. Each is worded in the
web app.

## People

- **Timeline**: source `events` (RSVP'd, attended, no-show).
- **Access report**: a section listing the person's RSVPs.
- **Merge**: RSVPs move with the person. Where both people have an RSVP
  for the same event, the one further along stays (attended, no-show,
  going, waitlisted) and the other is cancelled.
- **`purge erase`**: deletes the person's RSVPs.
- **`purge retention`**: deletes pending RSVPs older than 7 days, and
  events deleted 90 days ago along with their RSVPs.
- **Export**: no column; events are not a field of a person.

## Web

- `/app/events`:
  - the list (upcoming and past);
  - `/new`;
  - `/[id]` with the details, the share link and embed code, and the
    RSVP list with going, waitlist and cancelled tabs;
  - adding a person, cancelling the event;
  - a **check-in** view: a search box and one tap to mark attended,
    sized for a phone at the door.
- A sidebar section, Events, needs `event.read`.
- A Getting-started checklist item is not added.
- An Events card on the person page.
- Every string in English and French.

## Tests

- Database: cross-tenant reads and writes on both tables; the CHECK
  limits; the find functions.
- Service: places and the waitlist; promotion when a place frees;
  capacity changes; check-in timing; the closing of links; merge and
  purge.
- End-to-end: staff create, the public page, RSVP, confirm, full to
  waitlist, cancel and promote, check-in, permissions, a read-only
  workspace (no reminders; the public page still works).
- Web: the roles table, audit wording, en/fr keys, the event time and
  place formatting.

## Not in this change

- Paid tickets (payments could do it later).
- Guests (+1s).
- Recurring events.
- Calendar (.ics) files.
- Webhooks.
- API keys.
- Today counts.
