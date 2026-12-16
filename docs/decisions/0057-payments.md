# 0057: Payments through each workspace's own Stripe account

Date: 2026-12-10

Superseded in part by decision 0088: workspaces connect their own
Helcim accounts with an API token, and people pay once on Writ's own
pay page through Helcim's card form. Who may connect and ask, the
`payments` pack, linking payments to people and memberships, and Writ
never holding money or seeing a card still hold. Stripe Connect,
Checkout and its webhook are on their way out (issue #239, steps 3 and
4).

Issue #119. Advocacy groups, charities and businesses want to take
donations, dues and fees, once or monthly, and see them beside the
people who paid. Writ must never hold the money or see a card.

## The model: Stripe Connect, money straight to the workspace

- Each workspace connects **its own Stripe account** (Connect, with
  controller properties: Stripe Dashboard `full`, losses `stripe`, fees
  paid by the account; country CA). It is the merchant of record; Stripe
  pays out to its bank account. Writ takes no fee and is never in the
  flow of funds.
- An owner connects it (`payment.manage`) through Stripe's hosted
  onboarding (Account Links). Stripe sends them back to Settings →
  Payments (`/app/settings/payments?stripe=return|refresh`), which asks
  Stripe how the account stands. `account.updated` keeps it current;
  events older than what Writ knows change nothing (`state_at`).
- Owners, admins and staff **ask for a payment** (`payment.request`):
  an amount ($1 to $100,000 CAD), once or monthly, what it is for, and
  optionally the person it is for. Writ makes a Stripe Checkout session
  on the connected account (a direct charge, `Stripe-Account` header)
  that lasts 24 hours, and gives back its link to send however the team
  likes. People pay on Stripe's page; card data never reaches Writ.
- What Stripe reports comes by one Connect webhook
  (`POST /v1/webhooks/stripe`, public, `Stripe-Signature` checked with
  `STRIPE_WEBHOOK_SECRET`, five minutes' tolerance). The API checks the
  signature, finds the workspace by the event's account
  (`find_payment_account`, SECURITY DEFINER), stores the event once
  (`payment_events`, unique by Stripe's id) and enqueues
  `payments.event` in the same transaction. The worker applies it:
  checkout completed / async succeeded or failed / expired, `invoice.paid`
  for each later month, `charge.refunded`,
  `customer.subscription.deleted`, `account.updated` and
  `account.application.deauthorized`. A renewal that arrives before its
  first payment is retried, then let go after six tries.
- A payment for no one is matched on paying: the earliest live person
  with the payer's email, or a new person (`contacts.AddPayer`), with
  **no consent recorded**: paying is not asking for email.
- **Refunds and cancelling monthly payments are done in the workspace's
  Stripe Dashboard**, not in Writ. Writ records them from the webhook.
  This keeps money movements in the tool built for them, and keeps Writ
  out of every decision that moves money.

## Who takes payments: the `payments` pack

A new pack, for advocacy groups, charities and businesses (decision
0048). Offices never take payments (constituency offices must not raise
money). Campaigns wait for #122: contributions to candidates and parties
have limits, eligibility and reporting rules that this does not handle.
Charities' official tax receipts are separate (charity_receipts, #121).

## Data

Tables `payment_accounts`, `payment_subscriptions`, `payments` and
`payment_events` (migration 00055), all tenant-scoped under forced RLS,
no hard deletes from the app. Amounts are integer cents in CAD. The
payer's name and email are what they gave Stripe. Merging people moves
their payments and monthly payments. Erasing a person (and the
retention purge, for people deleted long ago) keeps the payment and its
amount but forgets who paid: `person_id`, name and email are cleared.
An event's payload is cleared once worked, and worked events are deleted
after 30 days.

Audit: `payment_account.connected` / `.disconnected`,
`payment.requested`, `payment.received`, `payment.refunded`,
`payment_subscription.cancelled`, with kind and amount only.

## Switched off until residency is answered

Stripe processes and stores payment data outside Canada. #123 asks
whether that is acceptable for each kind of workspace; until it is
answered, no deployed environment sets `STRIPE_SECRET_KEY` (see
before-launch.md). Development uses the stand-in (`PAYMENTS_DIR`), which
writes what it would send to files and says every account is ready.

## Settings

`STRIPE_SECRET_KEY` (a secret or restricted key) or `PAYMENTS_DIR`, not
both; either needs `STRIPE_WEBHOOK_SECRET` and `WEB_URL`. Without them,
asking for a payment is 503 `provider_not_configured`. The Stripe client
is stripe-go v87 behind `payments.Provider`. Setup is in
runbooks/stripe.md.
