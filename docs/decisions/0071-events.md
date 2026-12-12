# 0071: Events

Date: 2026-12-12

Issue #194. Built from docs/proposals/events.md, with the changes listed
under "Simpler than the proposal" below.

## Who gets them

Every kind of workspace. There is no pack: an office holds town halls,
a charity holds fundraisers and a business holds open houses.

| | Owner | Admin | Staff | Volunteer |
|---|---|---|---|---|
| See events and answers (`event.read`) | yes | yes | yes | |
| Add, change and cancel events, add people, check in (`event.write`) | yes | yes | yes | |
| Delete events (`event.manage`) | yes | yes | | |

Events are a sidebar section (`events`, after Signup forms) that a
workspace may hide. The setup's "signups" goal turns it on.

## What changed

- **Module `gatherings`** (the Go name; `events` is the webhook
  package). Tables `events` and `event_rsvps` (migration 00083), both
  under forced row-level security, with cross-tenant tests.
- **An event** has:
  - a title in English, French or both;
  - a description in each language;
  - a place, an online link (https only), or both;
  - a start and an end, at most 7 days apart, on the workspace's clock;
  - an optional number of places;
  - whether its page is open to the public, and a 12-character key.
  - An open page needs the workspace's mail settings, because
    answering there sends email (`409 mail_settings_required`).
  - Changing an event replaces it whole (PUT). Cancelling closes it for
    good; nothing about a cancelled or finished event can change.
- **Answers** (`event_rsvps`): going, waitlisted, cancelled, attended or
  no-show, plus pending for an answer from the page whose link has not
  been followed. Each person has at most one answer per event.
  - Going, attended and no-show take a place. A pending answer takes
    none, so a stranger cannot hold places with made-up addresses.
  - The team adds people as going. When the event is full, that is
    `409 event_full` unless they choose the waitlist.
  - When a place frees up (someone cancels or is moved to the
    waitlist, or places are added), the first on the waitlist gets it
    in the same transaction, and a job emails them.
  - Fewer places than are taken is refused (409).
  - Attended and no-show wait until the event has started.
- **The public page** (`GET /v1/event`, `POST /v1/event/rsvp`, `GET`
  and `POST /v1/event/confirm`; database functions `find_event` and
  `find_event_rsvp`) works as shifts and petitions do:
  - a name, an email address, a language, an optional "keep me
    informed" box and a hidden honeypot field;
  - an emailed link that works for 7 days, until the event starts;
  - opening the link changes nothing, and pressing the button confirms;
  - confirming finds or adds the person and records consent (source
    `event`) only with "keep me informed". They become going, or
    waitlisted when full.
  - Someone who had already answered keeps their answer: the new one is
    stored as cancelled and the page shows the earlier one.
  - The online link never shows on the page. It is only in the emails
    to people going.
  - Web pages: `/[locale]/events/[key]`, the framable `.../embed` (the
    only event path other sites may frame), and `/events/confirm`.
- **Emails** (River jobs, worker):
  - `event.link` asks the person to confirm.
  - `event.notice` says they are going (with the place and online
    link), on the waitlist, or have been given a place from it.
  - `event.cancelled` goes to those going and waitlisted when the team
    cancels with "tell people" ticked.
  - `event.reminder_scan` runs hourly and queues `event.reminders` for
    each event starting within 24 hours. That job sends one reminder to
    each person going and marks it sent first.
  - A read-only workspace (decision 0064) sends no reminders.
  - These emails are about something the person asked for, so they go
    even to someone who opted out of email. A bounced or complained
    address gets none (`messaging.Suppressed`).
  - Without the workspace's mail settings, nothing is sent.
- **People**:
  - The timeline gains the source `events` (item `event_rsvp`).
  - `GET .../people/{id}/events` lists a person's answers, for the
    Events card on the person page and the access report.
  - Merging keeps the answer further along (attended, no-show, going,
    waitlisted), cancels the other, and fills any place that frees.
  - `purge erase` deletes the person's answers.
  - `purge retention` deletes pending answers past their 7 days, and
    events deleted 90 days ago with their answers.
- **Audit log**: `event.created`, `.updated`, `.cancelled`,
  `.deleted`, and `event_rsvp.created`, `.confirmed`,
  `.status_changed` and `.promoted`, each worded in the web app.
- **Web**:
  - `/app/events` lists events coming up or over.
  - `/new` adds an event.
  - `/[id]` shows the details, links to the page and embed code,
    adding people, the answers with their buttons, cancelling and
    deleting.
  - `/[id]/check-in` is for the door. It opens once the event starts,
    with a search box and one button per person, sized for a phone.

## Simpler than the proposal

- **No draft status.** An event is live as soon as it is made, and its
  page opens only if it is public. A private event works as a draft.
- **No removing an answer.** The team cancels it instead (event.write),
  which keeps the history. `event.manage` only deletes events.
- **PUT, not PATCH with `clear`.** The form always sends the whole
  event.
- **The answers list is not paged or filtered.** An event's answers are
  bounded by its size, and the page sorts them: places, then the
  waitlist, then those who cancelled.
- **One notice job** (`event.notice`, with what it is about) instead of
  separate confirmed and promoted jobs.

## Not in this change

Paid tickets, guests (+1s), recurring events, calendar (.ics) files,
webhooks, API keys, Today counts and a Getting-started item.

## Before launch

A lawyer reads the event page's wording and confirms that event
emails may go to people who opted out of email (docs/before-launch.md).
