# 0067: Safeguards for self-service sign-up

Date: 2026-12-11

Part four of issue #130, following docs/proposals/onboarding.md
("Safeguards, since nobody is checked first"). Decisions 0064 to 0066
added the trial, paying for Writ and the setup screens. This adds the
limits that let anyone sign up without being checked first.

## What changed

- **Creating workspaces** (migration 00074, table `workspace_creations`):
  - A user-scoped, append-only record of each workspace a person
    created, under forced row-level security on `app.user_id`.
  - At most 3 a day per person (`tenants.MaxCreationsPerDay`, a rolling
    24 hours). The fourth is `429 workspace_limit` with
    `Retry-After: 86400`. Counting and creating hold a per-user advisory
    lock, so two requests at once cannot both pass.
  - **Only a person's first workspace gets a trial**, as the proposal's
    "one trial per organisation" can't be checked. Later ones start on
    a trial that has already ended: read-only until paid for. They are
    never comped, as a comped workspace has none of these limits.
  - **Campaigns are not self-service** (decision 0047 waits on the
    election lawyer). Only platform admins create them; anyone else
    gets 403.
  - **A verified email address is needed**: without one, creation is
    `403 email_not_verified`, as trial notices and review decisions go
    to the owner by email. Writ keeps an address only once Zitadel says
    it is verified (decision 0004), and a profile without one is asked
    for again after 5 minutes instead of a day, so verifying shows up
    quickly.
  - Platform admins have no limits.
  - `GET /v1/me` has `workspace_kinds` (what the caller may create) and
    `can_create_workspace` turns false once the day's limit is reached.
    The setup screens offer only those kinds, say that campaigns are
    set up with Writ, and say to come back tomorrow at the limit.
- **Email during a trial** (migration 00075; package messaging,
  review.go). Paid and comped workspaces have no limits.
  - **At most 200 emails a day** (`DailyTrialLimit`), counted from
    mailings only (not invitations or automatic emails), per day on the
    workspace's clock. The send job takes at most what is left, then
    sets `held_until` (the next midnight on that clock) and snoozes
    until then; a snooze is not an attempt. The mailing page says it is
    paused and when it goes on.
  - **A first mailing to more than 500 people waits for review**
    (`ReviewThreshold`): sending makes it `in_review` instead, audited
    as `mailing.review_requested`. Its sender can take it back to a
    draft (unschedule, `mailing.review_withdrawn`).
  - **Reviewing** is for platform admins, through
    `GET /v1/admin/mailing-reviews`, `POST .../approve` and
    `POST .../refuse` (with an optional note of up to 500 characters).
    A reviewer sees the workspace's name and kind, the sender details,
    the subject and text in each language and how many it would go to,
    never who.
  - The list reads across workspaces through `mailings_in_review()`,
    and the decision is `review_mailing()`: both SECURITY DEFINER
    database functions that check the caller is a platform admin and
    read through policies limited to `writ_owner` and an
    `app.review_scan` setting, as the trial scan does (decision 0064).
    The decision is recorded in the workspace's own audit log
    (`mailing.review_approved`, `mailing.review_refused`).
  - The web app's **Mailing reviews** page (`/app/reviews`, in the
    workspace menu for platform admins only; issue #167) lists them,
    with approve and refuse (and an optional note).
  - **Approving** schedules it for now, as whoever sent it (so the
    usual checks run again when it goes), and marks the workspace's
    mail settings `large_send_approved_at`: later mailings don't wait.
    **Refusing** returns it to draft with the note, shown on the draft
    until it is changed or sent again.
  - The sender gets an email either way, in English and French, as an
    automatic send of kind `review`.
- **Sign-up on the website.** `SIGNUP_OPEN=true` (web, read at build
  time, needs `AUTH_PAGES_ENABLED`) turns the landing page's "Join the
  waitlist" buttons into "Start free trial", going to `/signup`. It
  opens nothing by itself: the API's `TENANT_SELF_SERVE` and
  `TENANT_TRIALS` and Zitadel's "Register allowed" do. (Removed on
  2026-12-11, with the waitlist: the buttons always say Sign up. See
  decision 0006.)
- **Abuse reports.** `ABUSE_EMAIL` (web, build time) is shown on the
  contact page, every legal page and in the footer, and nowhere while
  it is empty, which it is until Writ has an address someone reads.
- **Zitadel.** The runbooks list what opening sign-up needs: Register
  allowed, Google and Microsoft as identity providers, passkeys, and
  Zitadel's own limits on registration.

## Not done

- No rate limit on registering itself beyond Zitadel's and the
  firewall's: Writ only sees a person after they sign in. (Writ's own
  sign-up pages have one: decision 0069, phase 4.)

## Why

- Counting per person, not per address or organisation: a person is
  what Writ can identify, verified by Zitadel.
- Limits only during a trial: a workspace that pays has given a card
  and a name to Stripe, and a comped one was set up by Writ.
- Holding the mailing whole rather than sending the first 500: a
  reviewer decides on what the workspace meant to send, and nobody gets
  half of a mailing that is then refused.
