# 0089: Monthly payments on Helcim

Date: 2026-12-16

Step 3 of issue #239. Decision 0088 moved payments made once to each
workspace's own Helcim account. This brings back monthly payment links,
on Helcim's Recurring API in the same account. Step 4 removes what is
left of Stripe.

## Choices

- **The first month is charged on the pay page, then Helcim subscribes.**
  The pay page charges the first month as it charges a payment made
  once, and HelcimPay.js keeps the card on a new Helcim customer. Writ
  then starts a Helcim subscription from the same day next month (in
  Helcim's Mountain time, the last day for a shorter month). The payer
  sees one form, and the first month is confirmed the way a one-off
  payment is.
- **Writ makes the payment plan.** The first time a monthly link is
  paid, Writ makes one monthly plan in the workspace's account ("Writ
  monthly payments": subscription, monthly, no end, recurring amount 0)
  and keeps its id on the account. Each subscription sets its own
  amount. A plan that is gone or no longer monthly is made again.
- **Writ and Helcim both stop them.** Owners, admins and staff
  (`payment.request`) stop them from any of their months
  (`POST .../payments/{payment_id}/stop`), and cancelling or deleting a
  membership stops those asked for it. One cancelled in Helcim's
  dashboard is cancelled in Writ at the next hourly read.
- **Payers contact the organisation to stop.** There is no self-serve
  link; the pay page says so.

## How it works

**Paying.** A monthly link's checkout sends Helcim a `customerRequest`
with the attempt's invoice number as the customer code and the payer's
name, and asks Helcim to keep the card. `finish` (or `payments.check`)
records the first month as paid, as for a payment made once, and in the
same transaction:
- adds a `payment_subscriptions` row (`provider` helcim, status
  `starting`, the customer code, `starts_on`), linked from the payment;
- queues `payments.subscribe`.

When Helcim's transaction carries no customer code, no card was kept:
the subscription is `failed` at once (audited with the reason
`no_card_kept`) and only the first month is paid.

**Subscribing.** `payments.subscribe` uses the account's plan (or makes
it), then creates the subscription with an idempotency key from the
subscription's id. Before creating, it asks Helcim for the customer's
subscriptions, so a retry never makes a second one. It sets the
subscription `active` with Helcim's id and audits
`payment_subscription.started`. It tries for about four hours; a token
Helcim refuses, a plan it cannot use, or no connected account fails it
(`payment_subscription.failed`, with the reason).

**Months.** Helcim sends no subscription events. Every hour
`payments.renewals_scan` queues `payments.renewals` per live workspace,
which reads each live subscription back:
- each approved month becomes a payment of its own (`subscription_payment`
  is Helcim's payment number, unique per subscription, so a month is
  recorded once), audited as `payment.received`, and a membership's
  gets a month through `OnPaid`;
- declined or failed months are not recorded;
- a subscription Helcim shows cancelled or ended is `cancelled` in Writ,
  audited as `payment_subscription.cancelled`.

**Stopping.** Stopping sets the subscription `cancelled` at once
(with who and when) and marks it `stop_pending`; `payments.stop` records
any month Helcim took meanwhile, cancels it in Helcim and clears the
mark. A subscription stopped while still `starting` is cancelled in
Helcim if the subscribe job made it, or never made. Stopping works in a
read-only workspace, so nobody is charged for a workspace that stopped
paying Writ. Audited as `payment_subscription.stopped`.

The API shows `subscription_status` on every month's payment and
`subscription_stoppable` (Helcim's, starting or active). Monthly
payments made through Stripe before stay as Stripe reports them, and
are cancelled in Stripe.

## Token access

Monthly payments need the workspace's token to make plans and
subscriptions: General **Read & Write** (Settings → Payments says so).
A token with General Read still takes payments made once; Helcim
should refuse its monthly subscriptions, which then fail with
`token_refused` after the first month (checked on the test account).

## Tables (migration 00096)

- `payment_accounts.plan_id`: the workspace's monthly plan in Helcim.
- `payment_subscriptions`: `provider` (stripe or helcim; checks keep
  each to its own shape), `customer_code` (unique per workspace),
  `starts_on`, `cancelled_by`, `stop_pending`; statuses `starting`,
  `active`, `cancelled`, `failed`.
- `payments.subscription_payment`: the month's number in Helcim, for
  Helcim monthly payments only.

## Not decided here

- Whether Helcim honours the customer code Writ sends, a future
  `dateActivated`, and what happens to a month already queued when a
  subscription is cancelled: checked on the test account
  (before-launch.md).
- Disconnecting the Helcim account leaves its subscriptions running in
  Helcim; Writ stops reading them until a token is connected again.
- Emails to payers before each month, and a page for payers to stop or
  change their card.
