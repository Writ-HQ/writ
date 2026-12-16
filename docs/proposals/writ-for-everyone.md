# Proposal: Writ for every kind of organisation

Status: proposal, 2026-12-09. Not approved. Decision 0046 makes Writ a
CRM for any organisation; this proposal says how it gets there. Nothing
here is built unless it says so.

## Summary

Writ keeps one shared core (people, messages, forms, automation,
payments) and adds a **pack** of features for each kind of organisation:
political, nonprofit and business. A workspace's kind decides which
packs it sees. Constituency offices stay first; the next market is the
first decision to make (see "Decisions needed").

Writ cannot beat HubSpot, Salesforce or GoHighLevel on the number of
features. It can be the CRM that fits Canada: data kept in Canada,
English and French throughout, CASL and Quebec's Law 25 built in,
Canadian receipts (political and charitable), and simple enough for
people who are not technical.

## What competitors have that Writ lacks

From the vendors' own pages, read 2026-12-09: GoHighLevel (home and
pricing), Blackbaud (Raiser's Edge NXT, Luminate Online, ResearchPoint,
Blackbaud AI) and CiviCRM (feature pages and user docs). Marketing pages
describe features loosely; check details before building any of them.

What Writ already has is in CLAUDE.md: people and households, tags,
custom fields, consent, lists, duplicates, import and export, cases with
documents and email, bilingual mailings, signup forms, the Facebook and
Instagram inbox, and scheduled posts with approval.

| Gap | Who has it | Pack |
|---|---|---|
| Organisations as records, linked to people; relationships between people | Blackbaud, CiviCRM, GoHighLevel | Core |
| Automation: "when this happens, do that" | All three | Core |
| Email templates, scheduled sends, images, A/B tests | All three | Core |
| Two-way texting and broadcasts | GoHighLevel, CiviCRM (extension) | Core |
| Booking calendars with reminders | GoHighLevel | Core |
| Payments (Helcim; Stripe until decision 0087), one-off and recurring | All three | Core |
| Events: registration, tickets, check-in | Blackbaud, CiviCRM | Core |
| Activity timeline and tasks not tied to a case | CiviCRM, Blackbaud | Core |
| Reports and dashboards you build yourself | All three | Core |
| Public API, outgoing webhooks, Zapier | All three | Core |
| Political contribution receipts and limits, Elections Canada reporting | None of them | Political |
| Petitions, surveys, canvassing, get-out-the-vote | CiviCRM | Political |
| Riding and polling-division lookup, elector lists | None of them | Political |
| Donations with CRA charity receipts; pledges | Blackbaud, CiviCRM | Nonprofit |
| Memberships and renewals | Blackbaud, CiviCRM | Nonprofit |
| Volunteer shifts, skills, hours | CiviCRM (partly) | Nonprofit, Political |
| Peer-to-peer fundraising pages | Blackbaud, CiviCRM | Nonprofit |
| Sales pipelines: deals, stages, values | GoHighLevel | Business |
| Invoices, estimates, payment links | GoHighLevel | Business |
| Google reviews: ask, read, reply | GoHighLevel | Business |
| Phone: call tracking, missed-call text-back | GoHighLevel | Business |
| Websites, landing pages, funnels, chat widget | GoHighLevel, Blackbaud (forms) | Later |
| Agency mode: one agency runs many workspaces, white-label | GoHighLevel | Later |
| AI: suggested replies, summaries, drafts | Blackbaud, GoHighLevel | Later |

Even Blackbaud's Canadian charity receipting is patchy: its users
disagree, on Blackbaud's own forum, on whether Raiser's Edge NXT's
eReceipts meet CRA rules. Doing Canadian receipts properly is a real
opening.

### Still not planned

- **WhatsApp:** see decision 0046.
- **Robocalls and ringless voicemail:** CRTC rules, and they annoy
  people.
- **Wealth screening and scores that guess people's giving capacity or
  views:** Canadian privacy law, and the AI guardrail in the product
  plan.
- **Courses, communities, affiliates and an ad manager:** too far from
  what a CRM is for. Reconsider only if customers ask for them.

## Tenant kinds

Today a tenant is an `office`, a `campaign` or `advocacy` (decision
0008), and the kind never changes. Proposed:

| Kind | Who | Receipts |
|---|---|---|
| `office` | Constituency office of an elected member | None |
| `campaign` | Candidate, riding association, party | Political contribution receipts |
| `advocacy` | Advocacy group or nonprofit that is not a registered charity | None |
| `charity` | Registered charity | CRA official donation receipts |
| `business` | Any business | None (invoices instead) |

- The kind still never changes, and is still chosen at creation. An
  organisation that becomes a registered charity gets a new workspace,
  or an operator-only change with an audit event (to decide).
- Widening the CHECK constraint is a small migration. The existing
  trigger and audit metadata keep working.
- **Packs per kind** live in one Go table, like
  `api/internal/tenants/permissions.go`, pinned by a test, with the web
  app's sections pinned to it as `roles.ts` is today. A feature
  outside a tenant's packs is 404, like an unknown path.

### Moving data between kinds

Decision 0008's rule (nothing from an office into a campaign) stays.
New pairs to confirm with a lawyer before any copy, sync or import
across tenants is built:

- **Office to anything else.** House of Commons and provincial rules
  limit office resources to parliamentary work, so an office's
  constituents should probably not reach a business or a charity
  either.
- **Charity to campaign.** The CRA does not allow registered charities
  to take part in partisan political activity, so a charity's supporter
  list should not reach a campaign.

## Consent for businesses

CASL is stricter for businesses than for political organisations. A
commercial message needs express consent or implied consent, and implied
consent expires: two years after a purchase, six months after an
inquiry. Writ's consent history (decision 0013) records changes but not
the basis or an expiry. Proposed:

- A **basis** on each consent change (express, implied by purchase,
  implied by inquiry, and others CASL lists) and an **expiry** where
  the basis has one.
- Sending (decision 0022) treats expired implied consent as no consent
  for tenants whose kind needs it.
- Quebec's Law 25 applies to businesses too: a named person in charge of
  privacy, privacy impact assessments, and stricter consent. Check what
  the product must provide.

## Phases

Sizes are rough: S is under a week, M two or three weeks, L a month or
more, for the current team.

1. **Pilot (unchanged).** The 15-week roadmap, constituency offices
   first.
2. **Core everyone needs:**
   - organisations and relationships (M)
   - email templates and scheduled sends (M)
   - activity timeline and tasks (M)
   - automation switches, then a simple builder (L)
   - payments behind a Go interface (L; Stripe at first, Helcim since decisions 0087 to 0090)
   - public API keys and outgoing webhooks (M)
3. **The second market's pack** (decision 1 below):
   - Nonprofit: CRA receipts (L), recurring gifts and pledges (M),
     memberships (M), volunteer shifts (M)
   - Business: pipelines (M), invoices and estimates (M), reviews (M)
4. **The political pack** for campaigns: contribution receipts, limits
   and reporting (L), petitions and surveys (M), canvassing and
   get-out-the-vote (L), events (M), riding lookup (M, PostGIS)
5. **Texting, booking and phone,** once a provider that keeps data in
   Canada is found (M each)
6. **Later:** reports you build yourself, websites and funnels, agency
   mode, AI

Phases 3 and 4 can swap. That depends on whether campaigns or the
second market pay sooner.

## What this changes in the repo, if approved

- **Migration:** new tenant kinds; consent basis and expiry.
- **Go:** a pack table next to the permission table, checked by
  `httpserver.TenantContext` or by each module.
- **Web:** sections shown by pack; workspace creation offers the new
  kinds.
- **Landing page:** it names constituency offices, campaigns and
  advocacy groups. Change it only once a pack exists, since
  docs/before-launch.md requires its claims to be true.
- **CLAUDE.md:** the roadmap.

## Decisions needed

1. **The second market:** nonprofits and charities (closest to Writ's
   current features and to Blackbaud's and CiviCRM's customers) or
   businesses (larger, but more competitors)? We recommend nonprofits.
2. **The new kinds:** `charity` and `business` as above, or different
   names?
3. **Agency mode:** is selling through agencies, as GoHighLevel does,
   part of the plan?
4. **Pricing:** one price with packs included, or packs priced
   separately?
5. **Legal questions** for a lawyer:
   - moving data out of offices and out of charities
   - CASL consent bases
   - Law 25 duties
   - whether WhatsApp could ever be offered to business customers
