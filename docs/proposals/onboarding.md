# Proposal: Sign-up and setting up a workspace

Status: proposal, 2026-12-09. Built: the questions, starter sets and
sections (decision 0066), and sign-up's safeguards (decision 0067).
Sign-up itself waits on the steps in before-launch.md. Campaigns are
not self-service until the election lawyer agrees (decision 0047).

Decided (decision 0047): anyone can sign up and create a workspace on
their own, of every kind, and every new workspace gets a 14-day free
trial.

This builds on docs/proposals/writ-for-everyone.md (decision 0046).
Its kinds `charity` and `business` and its feature packs per kind are
built (decision 0048), so sign-up offers all five kinds: `office`,
`campaign`, `advocacy`, `charity` and `business`.

## Summary

A new customer signs up, answers four or five plain questions, sees
what Writ will set up for them, and lands on a Today screen with a short
checklist instead of an empty dashboard. The answers set up a starting
point (sections, tags, topics, templates), which the owner can change in
Settings at any time. Only one answer is permanent: the kind of
organisation, because it decides the legal rules.

## Today

- Sign-in goes through Zitadel's hosted login (decision 0011), with MFA
  forced. Creating an account is turned off in Zitadel while Writ takes
  waitlist signups.
- Only platform admins create workspaces
  (`web/src/app/[locale]/app/new-workspace/page.tsx`, decision 0005),
  with a name, a kind and a time zone. `TENANT_SELF_SERVE=true` lets
  anyone create one, but `GET /v1/me` cannot tell the web app that
  (0005, Follow-ups).
- A new workspace starts empty.

## The flow

### 1. Sign up

- Email and password, **Google or Microsoft**, or a **passkey**. All
  three are Zitadel settings, not Writ code.
- A passkey counts as a second factor, so MFA stops being a hurdle for
  people who find codes hard. Check that Zitadel's Force MFA accepts a
  passkey alone.
- The email address must be verified. Invitations already depend on
  that (decision 0010).
- Writ already gets the person's name, email and language from Zitadel,
  so it does not ask again.

### 2. The questions

One question per screen, large cards, a default selected, Back on every
screen, in English or French.

| # | Question | Answers | What it sets |
|---|---|---|---|
| 1 | What kind of organisation are you? | An elected official's office, an election campaign or riding association, a charity, a nonprofit or advocacy group, a business | The kind (permanent). One follow-up only where needed: "Are you a registered charity?"; "Federal, provincial or municipal?" for offices and campaigns |
| 2 | What is it called, and where are you? | Name; province or territory | Name; time zone (changeable); the jurisdiction whose rules apply later |
| 3 | Which languages do you work in? | English, French, both | Default language of templates, forms and mailings |
| 4 | What do you want to do first? (pick any) | Answer people's requests; send newsletters; manage Facebook and Instagram; collect sign-ups; organise volunteers; take donations or payments (when built) | Which sections show first, and the Today checklist |
| 5 | Who else works with you? (optional) | Email addresses and roles | Invitations (decision 0010) |

Question 1 is confirmed on its own screen in plain words, because it
cannot be changed: "You chose *An elected official's office*. Office
information can never be moved to a campaign. You cannot change this
later."

### 3. "Here's what we'll set up for you"

One screen lists everything the answers set up, each with a switch:
sections, starter tags, case topics, custom fields, a signup form,
email templates. Nothing is created until they press Start. Nothing is
hidden.

### 4. Today, with a checklist

The first screen is Today (decision 0016) with a getting-started
checklist built from the answers, for example:

- Import your contacts (offered first: it is where Writ starts to be
  useful)
- Invite your team
- Connect your Facebook Page
- Open your signup form
- Send your first newsletter

Each item is worked out from what exists (people, members, connected
accounts, forms, mailings), as Today's tasks already are, so it ticks
itself off. The owner can hide the checklist.

## Starter sets

A starter set is what a kind of organisation, and the answers to
question 4, start with. It is applied once, when the workspace is
created, and then belongs to the customer like anything they made
themselves.

Examples (the content needs the pilot office's help and, for campaigns
and charities, someone who has run one):

| Kind | Sections shown | Starter content |
|---|---|---|
| Office | Overview, Contacts, Casework, Email, Inbox, Posts | Case topics (immigration, housing, benefits, taxes, other), tags (newsletter, event), a newsletter signup form |
| Campaign | Overview, Contacts, Email, Forms, Volunteers, Posts | Tags (volunteer, sign request, donor), a volunteer signup form |
| Charity, nonprofit, advocacy | Overview, Contacts, Email, Forms, Volunteers | Tags (donor, volunteer, member), a supporter signup form |
| Business | Overview, Contacts, Email, Inbox, Posts | Tags (customer, lead), a contact form |

- Every name, template and form is in English and French.
- Starter sets are defined in Go, in one table like
  `api/internal/tenants/permissions.go`, pinned by a test. They are not
  stored in the web app (all business logic lives in Go).

## Safeguards, since nobody is checked first

| Risk | Safeguard |
|---|---|
| Fake accounts, bots | Verified email and MFA; rate limits on sign-up and on workspace creation (for example 3 a day per person); the existing per-address rate limiting |
| Someone posing as a politician's office | Connecting a Facebook Page proves they manage it; email sent from their own domain needs DNS records only its owner can add; an abuse report address; platform admins can lock accounts (already built) |
| Spam that harms Writ's email reputation with SES | During the trial: a daily sending limit, and a first mailing larger than a set size waits for a quick review by Writ's team |
| Harvested contact lists | Import limits stay (10,000 rows); CASL consent is recorded on import |

Elector lists from Elections Canada, when Writ handles them, must only
reach those entitled to them. That feature checks who a workspace is
before it turns on. Signing up does not.

## The 14-day trial

- **Starts** when the workspace is created; the owner sees the days left
  on Today and in Settings.
- **Includes** everything except the trial's sending limit.
- **Reminders** by email on day 7 and day 12, in the owner's language.
- **When it ends without a plan:** the workspace becomes read-only.
  Owners and admins can still export everything. Nothing is deleted at
  once; after a period a lawyer confirms (for example 90 days) the
  workspace is erased through `purge retention`, with emails warning the
  owner first.
- **One trial per organisation,** not per workspace a person creates.
- **Campaigns:** see decision 0047; not offered until the election
  lawyer agrees.
- **Billing** (plans, payment by card (Helcim since decision 0087), receipts,
  CAD with GST/HST/QST) is needed before the first trial ends. It is
  its own project, not part of this one.

## What changes in the repo

- **API:**
  - `POST /v1/tenants` takes the setup answers and applies the starter
    set in the same transaction, recorded in the audit log.
  - Tenants get `trial_ends_at` and a read-only check when it has
    passed.
  - `GET /v1/me` says whether the caller may create a workspace
    (0005, Follow-ups).
  - The chosen sections and the checklist's hidden state are stored per
    tenant.
- **Database:** a migration for those columns; any new tenant-scoped
  table gets row-level security and the cross-tenant test.
- **Web:** `/app/new-workspace` becomes the steps above; a sign-up
  button on the landing page; Today gets the checklist; Settings lets
  owners switch sections on and off. Sections shown = what the role
  allows (`web/src/lib/workspace/roles.ts`), within the kind's packs,
  within what the owner chose.
- **Zitadel:** Register allowed on; Google, Microsoft and passkeys
  set up; both runbooks updated.
- **Worker:** trial reminder emails and the end-of-trial change, as
  River jobs.

## Effort

At the team's current pace, roughly:

| Part | Time |
|---|---|
| The question screens and summary, in English and French | about a week |
| Starter sets, the API change and the migration | about a week |
| Today's checklist and section switches in Settings | a few days |
| Self-service: safeguards, rate limits, `GET /v1/me` | a few days |
| The trial: days left, reminders, read-only at the end | a few days |
| Zitadel: sign-up, Google, Microsoft, passkeys | mostly configuration |
| **Total** | **3–4 weeks**, not counting billing |

## Decisions needed

1. **The contents of each starter set,** with the pilot office.
2. **The trial's sending limit,** and the size of a first mailing that
   waits for review.
3. **What happens when a trial ends:** read-only for how long, then
   erased? (Lawyer to confirm the period.)
4. **Billing:** plans and prices, and when to build it.
5. **The election lawyer:** whether a free trial for campaigns is
   allowed.
