# 0087: Paying for Writ through Helcim

Date: 2026-12-16

Status: accepted. Part 1 of issue #239: Writ's own billing. Workspace
payments (decision 0057) move in later parts.

Payments move from Stripe to Helcim, a Canadian processor (decided
2026-12-12, issue #239). This decision records what Helcim offers, as
its developer documentation said on 2026-12-16, and how Writ's own
billing (decision 0065) works on it. Where Helcim's documentation is
silent, this says so; those points are checked on a Helcim developer
test account before launch (docs/before-launch.md).

## What Helcim offers (the questions in #239)

- **A workspace's own account.** Helcim has no OAuth or platform
  connection like Stripe Connect. Each merchant makes an API token in
  its own dashboard. Helcim's partner programme only signs up new
  merchants. So a workspace will connect by pasting a token (a later
  part; the choice was made 2026-12-16).
- **Hosted card form.** HelcimPay.js: Writ's server starts a checkout
  (`POST /v2/helcim-pay/initialize`), the browser shows Helcim's card
  form in an iframe, and Helcim posts the result to the page. Card
  numbers never reach Writ. It needs a public HTTPS address on the
  token's list of allowed checkout addresses; localhost does not work.
  Helcim's developer test accounts skip that check.
- **Subscriptions.** Helcim's Recurring API has payment plans (monthly
  or yearly, in CAD) and subscriptions, which charge the customer's
  default card. A subscription can start on a future date. Helcim has
  no customer portal Writ can send an owner to, so Writ's billing page
  does that work itself.
- **Sales tax.** Helcim works tax out from the account's own tax table,
  by the plan's tax setting. Writ does not calculate tax (choice made
  2026-12-16).
- **Events.** Helcim sends one kind of webhook that matters here:
  `cardTransaction`, which carries only a transaction id. It is signed
  with HMAC-SHA256 over `id.timestamp.body`, keyed with the webhook's
  verifier token (Standard Webhooks style). Helcim sends no event when
  a subscription is cancelled or a renewal fails.
- **Where data is kept.** Helcim stores data in Canada and the United
  States and is PCI DSS Level 1. The subprocessors page changes when
  the Stripe code is removed (part 4).
- **Acceptable use.** Helcim restricts "payment facilitation and
  aggregation" and refuses unregistered charities. Writ billing its
  own customers is ordinary merchant use. Whether workspaces may take
  payments through tokens they paste is asked of Helcim before part 2.

## How billing works on Helcim

**Settings.**

- `BILLING_HELCIM_TOKEN`: Writ's own Helcim API token. It needs General
  read and write (customers, plans and subscriptions) and Transaction
  Processing at Auth or above (card checks). The web app's address
  must be on its list of checkout addresses.
- `BILLING_PLANS`: `monthly=<plan id>,yearly=<plan id>`, Helcim payment
  plan ids, either or both. At start-up the API checks that each plan
  exists, is active, is in CAD, is a `subscription` plan (billed from
  each subscription's own start date), and bills every month or every
  year as its name says. A wrong plan stops start-up; Helcim not
  answering only warns.
- `BILLING_WEBHOOK_VERIFIER`: the verifier token of the webhook on
  Writ's Helcim account. Optional: without it, the hourly check below
  still keeps every workspace right, only later.
- `BILLING_DIR`: the stand-in, for development and tests, instead of
  the token. Billing no longer needs `WEB_URL`: nothing redirects back
  from Helcim, the card form opens over Writ's own page.
- `BILLING_STRIPE_KEY`, `BILLING_PRICES` and `BILLING_WEBHOOK_SECRET`
  are gone, as are the Stripe billing webhook and `billing_events`.

**Subscribing.**

1. The owner picks a plan. The API makes the workspace's Helcim
   customer the first time, with the workspace's name only. No email
   address or other personal data is sent. Then it starts a HelcimPay
   card check (`verify`, no charge) for that customer, with the card
   saved as the customer's default. It keeps a checkout row
   (`billing_checkouts`, 60 minutes, as Helcim's tokens last) and
   returns the checkout's id and Helcim's checkout token.
2. The web page shows Helcim's form. On success the browser sends the
   transaction id to the API.
3. The API reads that transaction back from Helcim with Writ's own
   token. It must be approved, a `verify`, for this workspace's
   customer, made after the checkout started, and not used before.
   Helcim's response hash is optional in its documentation, and its
   exact encoding is not documented. Writ checks the transaction this
   way instead, which a browser cannot forge.
4. The API starts the Helcim subscription on the chosen plan. The
   idempotency key comes from the checkout's id. The start date is
   today, or the day after a trial ends (decision 0064), or the day a
   cancelled plan's paid time ends. The workspace is active from then
   on.

Each step is in the audit log: `billing.customer_created`,
`billing.checkout_started`, `billing.subscribed`.

**Keeping it right.** Helcim does not say when a renewal fails or a
subscription ends, so Writ asks:

- An hourly River job (`billing.sync`) reads every subscription on
  Writ's Helcim account. It finds each one's workspace by customer
  code (`find_billing_customer`), and sets the workspace's status
  through `set_tenant_subscription` as before:
  - active stays active;
  - a failed latest payment is past due, with 14 days' grace
    (decision 0065);
  - cancelled or expired is ended;
  - paused is ended, but still holds the place, so no second
    subscription starts.
  Subscriptions of customers no workspace has are ignored.
- The `cardTransaction` webhook (`POST /v1/webhooks/billing`,
  public, signed, at most five minutes old) only queues a check of
  that transaction's customer (`billing.transaction`), so a renewal
  shows within a minute.

**Managing it, on Writ's billing page (owners only).**

- **Change card:** another HelcimPay card check, saved as the new
  default. If the latest payment failed, Writ then asks Helcim to try
  it again on the new card. Audited as `billing.card_changed`.
- **Switch plan:** cancels the current subscription and starts one on
  the other plan, from the next billing date, on the card on file. No
  money changes hands until then, and nothing is prorated. Audited as
  `billing.plan_changed`.
- **Cancel:** cancels at Helcim, so nothing more is charged. The
  workspace stays active until the time paid for ends, then the hourly
  check ends it. Before that, the owner can subscribe again: the new
  subscription starts when the paid time ends. Audited as
  `billing.cancelled`.
- **Receipts and invoices** come from Helcim only if the customer has
  an email address there, which Writ does not send. Whether to add the
  owner's address, with their say, is open (before-launch.md).

All of these work in a read-only workspace, so a workspace can always
pay its way out.

## Tables (migration 00094)

- `billing_customers`: the customer code now has Helcim's shape. Each
  row also keeps the card's brand and last four digits, from the
  checked transaction, to show on the page. No other card details.
- `billing_subscriptions`: the subscription id now has Helcim's shape
  (digits). `current_period_end` is noon, Mountain time, on Helcim's
  next billing date. Helcim gives a date in its own time zone, and noon
  there falls on the same date across Canada.
- `billing_checkouts`: new, tenant-scoped, under forced row-level
  security, no DELETE for `writ_app`. It holds the plan, who started
  it, when it ends, and the transaction that finished it (unique per
  workspace, so a transaction finishes one checkout only). No token
  is stored.
- `billing_events`: dropped. Billing was never on in a deployed
  environment (#123).

## Not decided here

- Workspace payments on Helcim (parts 2 and 3), and removing the
  payments module's Stripe code (part 4).
- Tax by the customer's province needs the customer's address in
  Helcim, which Writ does not collect. Until that is decided, the
  plans' tax setting is the operator's (before-launch.md).
- What Helcim does with a payment already queued when a subscription
  is cancelled, and whether cancelling takes effect at once. Helcim's
  documentation does not say; the test account answers it.
