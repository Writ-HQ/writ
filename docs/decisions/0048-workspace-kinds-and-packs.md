# 0048: Charity and business workspaces, and feature packs

Date: 2026-12-09

Writ is to serve more than offices, campaigns and advocacy groups
(proposal `docs/proposals/writ-for-everyone.md`, decision 0046, both in
PR #115; issue #117). Every kind keeps a shared core, and some features
will belong only to some kinds: CRA receipts only to registered
charities, political receipts only to campaigns. This is the foundation
those features need. It adds no feature of its own.

## What it does

- **Two new kinds:** `charity` (a registered charity) and `business`.
  `advocacy` now means an advocacy group or a nonprofit that is not a
  registered charity. Migration 00046 widens the CHECK; the kind is
  still chosen at creation and never changes (the trigger from 00011
  stays, and a test shows a charity cannot become a campaign).
- **Packs:** `political`, `nonprofit`, `charity_receipts` and
  `business`. Which kind has which is one table in
  `api/internal/tenants/packs.go`, explicit like the permission table
  and pinned by a test:

  | Kind | Packs |
  |---|---|
  | office | none |
  | campaign | political |
  | advocacy | nonprofit |
  | charity | nonprofit, charity_receipts |
  | business | business |

  An office has no pack: the political pack is for campaigning, which an
  office must not do. Everything built so far is the shared core, which
  every kind keeps.
- **The API says what it gates.** An operation in a pack is marked
  `x-writ-pack: <pack>` in the spec and listed in `packOperations` in
  `httpserver`; a test fails if the two differ, as for public
  operations. `TenantContext` answers 404 with the unknown-path body
  when the tenant's kind lacks the pack, so a workspace cannot tell a
  feature it lacks from one that does not exist. No operation is in a
  pack yet; a test proves the check with a stand-in route.
- **Every tenant carries its `packs`**, so the web app takes them from
  the API rather than keeping a copy of the table. A section in
  `web/src/components/dashboard/sections.ts` can name a `pack`; the
  sidebar shows it only with both the permission and the pack.
- **Creating a workspace** offers the two new kinds, in English and
  French.

## Not changed

- **Moving data between kinds:** decision 0008's rule (nothing from an
  office into a campaign) stays as it is. Office to charity or business,
  and charity to campaign, wait for the lawyer's answers (issue #123).
  Today no feature moves data between workspaces except export then
  import, and imports still refuse an office's file only in a campaign.
- **CASL consent bases and expiry** for businesses: a later change.
- **The landing page** still names offices, campaigns and advocacy
  groups; it changes once a pack has a feature.

## Why packs follow the kind

A tenant's kind never changes, so neither do its packs, and there is
nothing to store or audit. If packs are ever sold separately (an open
pricing question in the proposal), the table becomes a column; the
check in `TenantContext` and the `packs` field stay.

## Later

2026-12-11: the landing page now speaks to every kind of organisation and
names only features that are built.
