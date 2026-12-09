# 0008: Tenant kinds

Date: 2026-11-30

## Decisions

- **Every tenant has a kind:** `office`, `campaign` or `advocacy`.
  - `office` is the constituency office of an elected member, at any
    level of government.
  - `campaign` is a candidate's campaign, a riding association or another
    partisan organisation.
  - `advocacy` is an advocacy group or a nonprofit.

  This is the tenant kind that decision 0007 and the product plan's first
  guardrail call for, so that office data and campaign data never mix.
- **The kind is chosen when the tenant is created.** `POST /v1/tenants`
  requires it, and the column has no default, so no tenant can be created
  without one. Tenants that existed before migration 00011 were made for
  the office pilot and became offices.
- **The kind never changes.** A trigger refuses any change from every
  role, including the table's owner and superusers, as `audit_log`
  refuses changes. Turning an office into a campaign would carry its
  people and cases across the line the kind exists to draw. An
  organisation that really changes kind gets a new tenant. `PATCH` does
  not accept the field; if a client sends it anyway, it is ignored.
- **The kind is recorded** in the `tenant.created` audit event's metadata.
- **Text with a CHECK constraint, not an enum type,** as for roles and
  statuses (0002).

## How "never mix" is enforced

- **Today, by row-level security.** Every query runs as one tenant (0002,
  0005), so there is no way at all to read one tenant's rows while acting
  in another, whatever their kinds. One person may belong to an office
  and a campaign; they act in each separately, with the role they hold
  there.
- **From now on, by a rule for new features.** Any feature that moves
  people, cases or lists from one tenant to another (copying, syncing,
  or exporting and importing) must refuse an office as the source and a
  campaign as the destination. The rule is in CLAUDE.md.

## Still open

- **Other pairs.** The guardrail names office to campaign only. Whether
  office to advocacy, or advocacy to campaign, also need limits (for
  example, around third-party election advertising) is for the election
  lawyer to advise on, with the House of Commons and provincial rules the
  guardrail already asks to confirm.

## Follow-ups

- **Exports and imports.** A spreadsheet exported from an office and
  imported into a campaign would get around the rule. When exports and
  CSV import are built (weeks 4–7), exports from office tenants carry a
  marker that imports into campaign tenants refuse. Tracked in
  `docs/before-launch.md`.
- **Features for one kind only,** such as the campaign suite (canvassing,
  phone banking), check the kind when they are built.
- **The web app** shows each tenant's kind when it lists them.
- **More kinds** for registered charities and businesses were proposed in
  docs/proposals/writ-for-everyone.md (decision 0046) and are built
  (decision 0048).
