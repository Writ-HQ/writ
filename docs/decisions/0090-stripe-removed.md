# 0090: Stripe removed

Date: 2026-12-16

Step 4, the last, of issue #239. Decisions 0087, 0088 and 0089 moved
Writ's own billing, payments made once and monthly payments to Helcim.
This takes out what was left of Stripe.

## What went

- **The webhook.** `POST /v1/webhooks/stripe`, package `stripehook`, the
  `payments.event` job (`EventWorker`) and what it applied: Checkout
  Sessions, invoices, refunds and cancelled subscriptions reported by
  Stripe. The Stripe Go library left `go.mod`.
- **Settings.** `STRIPE_WEBHOOK_SECRET` joins `STRIPE_SECRET_KEY`: the API
  refuses to start with either set, naming it, so a setting left behind
  is taken out rather than thought to do something.
- **Docs.** runbooks/stripe.md, and Stripe's logo in the README's
  pictures (Helcim is shown by name: Writ has no Helcim logo file).

## Tables (migration 00098)

Payments never ran with Stripe in a deployed environment (they were off
until #123), so Stripe's rows could only be in development databases.
The migration deletes them, then:
- drops `payment_events` and `find_payment_account` (with its policy);
- drops `provider` from `payment_accounts`, `payment_subscriptions` and
  `payments`: everything is Helcim's;
- drops the Stripe-only columns: an account's `provider_account_id`,
  `details_submitted`, `charges_enabled` and `state_at`; a payment's
  `checkout_session_id`, `checkout_url` (a Helcim link is worked out
  from its token), `invoice_id` and `payment_intent_id`;
- rewrites the checks without `provider`: an account always has its
  token hint, and its sealed token while connected; a subscription keeps
  decision 0089's shape.

`writ_owner` is under the tables' policies (FORCE ROW LEVEL SECURITY), and
these deletes cross workspaces, so the migration lifts FORCE on the three
tables for its own deletes and puts it back in the same transaction.

The down migration brings the columns, table and function back for the
code before it; deleted rows stay gone. A membership term paid by a
deleted Stripe payment keeps its `payment_id`, which no longer finds a
payment (there is no foreign key); that can only happen in development.

## What stays

- `refunded_cents` and the `refunded` status, which only Stripe set:
  refunds are made in Helcim and Writ does not read them back yet
  (before-launch.md).
- `payment_subscriptions.provider_subscription_id`, now Helcim's id.
- Older decisions (0057, 0062, 0065) and the changelog describe Stripe as
  it was; they are history and are not rewritten.
- The `monthly_payments` field on a membership: it now says only whether
  Helcim takes monthly payments for it, and cancelling the membership
  stops them, so the web app no longer warns about a cancelled one.
