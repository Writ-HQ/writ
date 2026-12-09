# 0046: Writ is for any organisation

Date: 2026-12-09

## Decision

Writ is a CRM for any organisation in Canada, not only political ones:
constituency offices, campaigns, advocacy groups, nonprofits and
charities, and businesses. This widens CLAUDE.md's "What this is" and
the product plan's audience (docs/product-plan.md).

Constituency offices stay the first customer (decision 0007): the pilot
and its order do not change. How Writ grows to the other kinds of
organisation, and which features each needs, is a proposal, not yet
approved: docs/proposals/writ-for-everyone.md.

## What stays

- **Tenant isolation** is still the most important property. Tenants
  may be political opponents or business competitors.
- **Office and campaign data never mix** (decision 0008). The rule
  applies to political tenants whatever other kinds exist.
- **No WhatsApp, for any customer.** Meta's WhatsApp Business Messaging
  Policy bars companies offering political campaigning services, and
  Writ is one while it serves campaigns. A business customer does not
  change that. Revisit only with legal advice (the proposal lists the
  question).
- **Non-partisan** naming, copy, examples and colours.
- **Data stays in Canada**, bilingual everything, consent per channel.

## What changes

- CLAUDE.md describes Writ as a CRM for any organisation, with political
  customers first.
- The product plan's "Skip" items (pipelines, invoicing, agency mode and
  so on) are reconsidered in the proposal instead of ruled out.
- The tenant kinds (`office`, `campaign`, `advocacy`) cover political
  and advocacy organisations only. A business or a registered charity
  has no kind to choose yet. The proposal suggests new kinds; until it
  is approved, nothing in the schema changes. (Since built: the
  charity and business kinds and feature packs, decision 0048.)

## Still open

The decisions listed at the end of the proposal: the second market, the
new tenant kinds, agency mode, pricing, and the legal questions.
