# 0063: Volunteer shifts

Date: 2026-12-10

Part three of issue #129, the nonprofit pack, covered the API, the
database and the job. Part four added the web screens (see "Web
screens" below).

## What changed

- **Skills** (module `shifts`, table `volunteer_skills`).
  - Each skill has a name in English, French or both, such as First
    aid or Driving (at most 100 characters).
  - A workspace has at most 50 skills not archived. A skill is
    archived, never deleted: it can no longer be given, and people and
    shifts that have it keep it.
- **Shifts** (table `shifts`).
  - A shift has:
    - a title in English, French or both (at most 200 characters);
    - a description in each language (at most 4,000);
    - a place (one line, at most 300);
    - a start and an end, at most 24 hours apart;
    - from 1 to 1,000 spots;
    - up to 20 skills wanted;
    - whether the public may sign up on its page.
  - Every shift has a key of 12 letters and digits for its page. The
    page shows only when the shift is public.
  - `taken` counts the places filled: everyone confirmed, attended or
    marked no-show, plus holds from the page still inside their 24
    hours. `spots` cannot be changed to fewer than that (409).
  - `GET /shifts?when=upcoming` (the default) lists shifts not yet
    over, soonest first. `when=past` lists those over, latest first.
    The cursor carries an id only.
  - Deleting is `deleted_at`. A deleted shift's page and its links stop
    working.
  - Changing a shift's times moves the hours from its attended places
    that are still as they were logged to the new length and day. Hours
    the team changed stay as they are. Once anyone on it has been marked
    attended or a no-show, a shift cannot be moved to start later than
    now (409).
- **Places on a shift** (table `shift_signups`).
  - Staff sign people up, and the place is confirmed at once. A person
    has one place on a shift (409 if they already have one).
  - When no place is left, the request gets `409 shift_full`, a new
    error code. A shift that is over takes no one (409).
  - A place's status is `confirmed`, `cancelled`, `attended` or
    `no_show`. `attended` and `no_show` can be set only once the shift
    has started.
  - A cancelled place taken up again, whatever its new status, needs a
    free spot (`409 shift_full`) and the person not to have been signed
    up again since (409).
  - Marking a place `attended` logs the shift's length as hours (at
    most 24) on the day it started, on the workspace's clock. This
    happens once per place, and staff may change the minutes after.
    Any other status deletes those hours.
- **A person's volunteering.** `GET` and `PUT
  /people/{id}/volunteering` (table `volunteer_profiles`).
  - The person's skills come from the workspace's list. An archived
    skill may stay only if the person already has it.
  - Availability is a set of slots: each day of the week (`mon` to
    `sun`) with `morning`, `afternoon` or `evening`.
  - The response also gives the minutes given in all and their
    confirmed places on shifts not yet over (at most 50).
- **Hours** (table `volunteer_hours`).
  - Staff log hours by hand: a day from 2000 to today, 1 to 1,440
    minutes, and a note of at most 500 characters. Notes may name
    people: they are never logged.
  - Staff can change and delete any hours, including those from an
    attended place.
  - `GET /people/{id}/volunteer-hours` lists them latest first, each
    with its shift's title if it has one.
- **The public page** (`/[locale]/volunteer/[key]` in part four).
  - `GET /v1/volunteer-shift?key=` returns a public shift that is not
    over. The workspace must have the pack and its mail settings set,
    so the page can say who is asking. The response gives the places
    left and the workspace's time zone, and never the shift's id.
  - Asking for a place (`POST /v1/volunteer-shift/signup`, `202`) holds
    it for 24 hours and sends a link to confirm in the person's
    language (job `shift.link`).
    - The email contains nothing the person typed, not even their name.
    - The same address asking for the same shift within a day gets
      nothing more.
    - A program that fills in the hidden `website` field gets the same
      answer, and nothing happens.
    - The request is refused once the shift has started (409), and
      when the shift is full (`409 shift_full`).
    - Without `MAIL_FROM` the answer is `503 provider_not_configured`.
  - `GET /v1/volunteer-shift/confirm?token=` shows what the link is for
    and changes nothing, because mail scanners open links. `POST`
    confirms the place.
    - Confirming finds the earliest person with that address or adds
      them, as signup forms do (`contacts.AddFromSignup`).
    - Consent to email is recorded only when they ticked
      `keep_informed`, with its own source, `volunteer_shift` (note
      "Volunteer shift: <title>"). Migration 00069 adds the source to
      `consent_events`' list.
    - Someone already on the shift keeps the place they had: the new
      request is marked cancelled.
    - What they typed is cleared from the row once confirmed.
    - The link stops working when the hold runs out, or the shift is
      deleted or over. A confirmed place's link keeps showing what it
      was for.
    - Confirming checks the workspace as the page does: it must have the
      nonprofit pack and its mail settings.
  - The key and the token are looked up across workspaces by two
    database functions, `find_volunteer_shift` and `find_shift_signup`.
    They follow the same pattern as signup forms (migration 00025).
  - The tokens in these links, the signup forms' and the unsubscribe
    links' are made and hashed by one package, `linktoken`, which the
    forms and messaging modules now use too.
  - **The contacts module is Aryadeep's.** `contacts.Signup` gains
    `WithoutConsent`, which makes `AddFromSignup` skip recording consent,
    and `Source`; `contacts.SourceVolunteerShift` is new, and migration
    00069 changes `consent_events`' list of sources. These need his
    review.
- **Who may do what.**
  - `shift.read` and `shift.write` (owners, admins and staff): see and
    add shifts, sign people up and mark them, set a person's skills and
    availability, and log, change and delete hours.
  - `shift.manage` (owners and admins): manage the list of skills, and
    delete shifts.
  - Volunteers see none of it for now.
  - Every tenant operation is in the nonprofit pack: offices, campaigns
    and businesses get 404.
  - No operation is open to API keys yet.
- **Audit.**
  - Skills: `volunteer_skill.created` and `volunteer_skill.updated`.
  - Shifts: `shift.created`, `shift.updated` and `shift.deleted`.
  - Places: `shift_signup.created`, `shift_signup.status_changed` and
    `shift_signup.confirmed` (from the page, with no actor).
  - Volunteering and hours: `volunteer_profile.updated`,
    `volunteer_hours.recorded`, `volunteer_hours.updated` and
    `volunteer_hours.deleted`.
  - A person added by confirming is also published as
    `person.created` to the workspace's webhooks.
- **Merging, erasing and retention.**
  - Merging two people moves the duplicate's places, hours, skills and
    availability.
    - Where both are on the same shift, the place further along stays:
      attended, then no-show, then confirmed, and the kept person's on
      a tie.
    - The other place is cancelled, and its hours deleted, so no shift
      counts twice.
  - `purge erase` deletes the person's places, hours and profile.
  - `purge retention` deletes:
    - the places, hours and profiles of the people it purges;
    - holds that ran out (what a stranger typed and never confirmed);
    - shifts deleted more than 90 days ago, with their places;
    - hours deleted more than 90 days ago.
  - Hours given on a shift that is purged stay, without the shift.
  - A hold is not linked to anyone, so `erase` cannot find it. It keeps
    what was typed until it runs out, then the next daily retention
    deletes it.

## Web screens

- **Shifts** is a sidebar section in the nonprofit pack (`/app/shifts`)
  for owners, admins and staff: shifts coming up, soonest first, or
  those over, latest first (`?when=past`), with a page of 25.
- **A new shift** (`/app/shifts/new`) and its edit dialog take a day, a
  start and an end on the workspace's clock. An end no later than the
  start is on the next day, so a night shift needs no second date. An
  end equal to the start is refused as a likely slip.
- **A shift's page** (`/app/shifts/[id]`) shows its details, the links
  to its public page in English and French when it is open, and
  everyone on it:
  - Staff find a person by search and confirm before signing them up
    (`?add=<person>` names them; nothing happens until the button).
  - Each place offers only what the API allows at that moment: cancel;
    came or didn't come once the shift has started; sign up again while
    it is not over; or clear the mark.
  - Deleting a shift is for owners and admins.
- **Skills** (`/app/shifts/skills`) are owners' and admins': named in
  English, French or both, archived rather than deleted.
- **The person page** has a Volunteering card: hours in all, skills,
  when they are usually free (a week of mornings, afternoons and
  evenings), the shifts they are on next, and their latest 20 hours.
  Staff log hours by hand (typed as 2, 1.5 or 1:30), and change any
  hours. They delete only hours logged by hand; hours from a shift go
  when the place is no longer marked as came. Older hours are on the
  person's hours page (`/app/contacts/[id]/volunteer-hours`, 50 to a
  page), which a place marked as came links to from the shift's page.
- **The public pages** call the API from the browser, as signup forms
  do (decision 0023):
  - `/[locale]/volunteer/[key]` shows the shift on the workspace's
    clock and how many places are left, and asks for a name and email.
    Once the shift has started it still shows the shift, but no form,
    since the API takes no more requests; a place already held can be
    confirmed until the shift is over.
    "Keep me informed" is unticked by default, and the honeypot field
    is hidden.
  - `/[locale]/volunteer/confirm` reads the link without changing
    anything. The place is taken only when the button is pressed, since
    mail scanners open links too.
  - Neither page may be framed, and search engines are asked to leave
    both out.

## How nothing is deleted

No row is deleted by the API (CLAUDE.md, Data rules). Shifts and hours
have `deleted_at`. The others end in the way that says what happened:
a skill is archived (`archived_at`), so the people and shifts that have
it keep it; a place is cancelled (status), so the shift keeps who was on
it; a person's skills and availability are changed, never removed. Only
the purge tool deletes rows.

## Not now

- Reminders before a shift, recurring shifts, and volunteers logging
  their own hours (the plan in #129 leaves these out).
- Shifts for API keys and webhooks.
- A waiting list when a shift is full.
- Volunteers seeing their own shifts in the app.

## Why

- Each shift has its own page rather than one page per workspace, so a
  workspace shares exactly the shifts it wants filled.
- A hold counts as a place taken, so two people cannot both get the
  last place by asking at the same time. The 24-hour limit keeps an
  unconfirmed request from blocking a place for long.
- Hours are their own rows rather than read from places, so hours given
  outside shifts count too, and the team can correct a shift's hours
  for one person.
- Consent comes only from ticking the box: offering to help at a shift
  is not agreeing to get the workspace's email.
