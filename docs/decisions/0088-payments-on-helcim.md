# 0088: Workspace payments on Helcim

Date: 2026-12-16

Step 2 of issue #239. Decision 0087 moved Writ's own billing to Helcim
and answered #239's questions about Helcim. This moves the payments a
workspace takes from its own people (decision 0057) from Stripe Connect
to the workspace's own Helcim account, for payments made once. Monthly
payments follow in step 3; step 4 removes what is left of Stripe.

## What changed

**Connecting.** Helcim has no platform connection like Stripe Connect.
An owner (`payment.manage`) makes an API token in the workspace's own
Helcim account and pastes it in Settings → Payments
(`PUT /v1/tenants/{tenant_id}/payment-account`).
- Writ checks the token with Helcim's connection test before keeping it.
- The token is sealed with AES-GCM under `PAYMENTS_TOKEN_KEY`, bound to
  its workspace and account row, so the database alone cannot use it.
- Only its last four characters are ever shown again.
- Pasting another token replaces the account; disconnecting blanks the
  sealed token, so nothing that can be used is kept.
- Settings → Payments lists the token's access in Helcim: General Read,
  Settings none, Transaction Processing "Positive Transaction", and the
  site's address on the HelcimPay.js checkout list (without it, Helcim's
  form does not open). Whether reading transactions needs General Read
  is not documented by Helcim; it is checked with the test account
  (before-launch.md).

The money goes straight to the workspace's Helcim account. Writ never
holds it.

**Payment links.** A link is Writ's own pay page,
`<WEB_URL>/<language>/pay#<token>`, open for 24 hours, as with Stripe.
- The token is an HMAC (under a key derived from `PAYMENTS_TOKEN_KEY`)
  of the workspace and the payment. The link can be shown to staff
  again while it is open, and the database never holds the token.
- It sits after `#`, so it never reaches a server log. The page is
  never framed (`frame-ancestors 'none'`).
- Links are made once only: `kind` `monthly` is refused until step 3,
  for payments asked for by hand and for memberships.

**Paying.** The pay page calls three public endpoints, each with the
link's token in the body:
- `POST /v1/payment/preview`: the workspace's name, what the payment is
  for, the amount, and whether it is open, paid or expired.
- `POST /v1/payment/checkout`: starts a HelcimPay.js purchase with the
  workspace's token, and keeps the attempt in `payment_checkouts`.
  - Each attempt has its own Helcim invoice number (`WRIT-` and 12 hex
    digits), so the payment can be found in Helcim later. Helcim does
    not document which invoice numbers it takes; this one is checked
    with the test account.
  - The attempt keeps the account that started it
    (`payment_checkouts.account_id`): finishing and checking use that
    account's token, or the account connected now if that token was
    forgotten.
  - A link that is not for a person asks the payer's name and email,
    as Stripe's page did. Paying links them to a person (or adds one)
    with no consent recorded, as before.
- `POST /v1/payment/finish`: hands over the transaction id Helcim's form
  posted. Writ reads the transaction back from Helcim with the
  workspace's token, and records the payment as paid only if it is:
  - an approved purchase in CAD for the payment's amount;
  - for the attempt's invoice number, and made after the attempt
    started;
  - not already used by another payment (one transaction per payment,
    enforced by the database).

Card numbers never reach Writ. The payer's name comes from what they
typed, or else the name on the card. Finishing again with the same
transaction answers as the first time. A second transaction for a
payment already paid (two tabs) is not recorded; it is logged as a
warning, without personal data, for the workspace to refund in Helcim.

A workspace that is read-only because its trial ended still takes
payments: its people are paying it, not Writ. A suspended workspace's
links show as expired, and starting a checkout is 409 `payment_closed`.

**A payer who closes the tab.** Starting an attempt queues
`payments.check` in the same transaction, to run 10 minutes later. It
looks the attempt's invoice number up in Helcim. If it finds the
payment, it records it as `finish` would; if not, it waits again,
until the attempt is 75 minutes old (HelcimPay's tokens last an hour).
Then it closes the attempt and blanks the payer's name and email, so an
open attempt holds them for 75 minutes at most. No workspace has to set
up a webhook.

**Memberships.** A payment asked for a membership still adds its term
through `OnPaid`, now called by `finish` and by `payments.check`.

## Settings

- `PAYMENTS_TOKEN_KEY`: 32 bytes in base64. It turns payments on with
  Helcim, and the API and the worker both need it.
- `PAYMENTS_DIR`: the stand-in, with the key.
- `WEB_URL`: required with either, for the links.
- `STRIPE_SECRET_KEY` is gone. `STRIPE_WEBHOOK_SECRET`, the Stripe
  webhook, its event worker and `payment_events` stay until step 4,
  with nothing left to make them fire.

## Tables (migration 00095)

- `payment_accounts`:
  - `provider` (`stripe` or `helcim`), with the sealed token and its
    last four characters (a check keeps each provider's columns to its
    own rows);
  - `provider_account_id` may be null (Helcim has none);
  - a Stripe account no longer counts as connected.
- `payments`:
  - `provider`, with no default, so each insert says which;
  - `language` (of the pay page);
  - `transaction_id` (Helcim's, unique per workspace).
- `payment_checkouts`: new, tenant-scoped, under forced row-level
  security, no DELETE for `writ_app`. One row per attempt: the invoice
  number (unique per workspace), the payer's name and email until it
  ends, and how it ended (finished with a transaction, or closed).
- No database function finds a link: its token names the workspace,
  which the API checks before it sets `app.tenant_id`.

## Not decided here

- Refunds are made in Helcim's dashboard, and Writ does not see them
  yet. A refunded payment stays `paid` in Writ.
- Monthly payments (step 3): Helcim's Recurring API, with customers in
  the workspace's account.
- Helcim's acceptable use policy for workspaces taking payments through
  tokens they paste is asked before payments go on (before-launch.md).
