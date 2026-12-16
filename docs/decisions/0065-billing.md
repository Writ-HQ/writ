# 0065: Paying for Writ through Stripe Billing

Date: 2026-12-11

Superseded in part by decision 0087: Writ's own billing runs on Helcim,
not Stripe Billing. The trial, grace and read-only rules below still
hold; the Stripe parts (Checkout, the customer portal, the billing
webhook and `billing_events`) are gone.

Part two of issue #130. Decision 0064 added the trial and read-only
workspaces; this adds the way to pay, so a workspace can stay on after
its trial.

## What changed

- **A new module, `billing`**, apart from `payments` (decision 0057):
  - `payments` takes money for a workspace from its own people, on the
    workspace's own Stripe account (Connect).
  - `billing` takes money for Writ from the workspace, on Writ's own
    Stripe account.
  - The two share only package `stripehook`: the webhook signature
    check, reading an event, and the raw-body context. It was in
    `payments`; both endpoints now use it.
  - `billing` owns three tables (migration 00072; what changes on
    `tenants` is migration 00071, the tenants module's):
    - `billing_customers`: one per workspace, made the first time an
      owner subscribes.
    - `billing_subscriptions`: each subscription as Stripe last said it
      was.
    - `billing_events`: Stripe's events, stored once.
- **One plan per workspace, monthly or yearly.**
  - The prices are Stripe's, named in `BILLING_PRICES`
    (`monthly=price_…,yearly=price_…`, either or both).
  - The amounts live only in Stripe, in Canadian dollars, and Checkout
    shows them. Writ's own pages do not repeat them, so a price change
    needs no deploy.
- **Owners subscribe through Stripe Checkout**:
  - It runs in subscription mode with Stripe Tax on.
  - The billing address is required, so Stripe can work out GST, HST
    or QST.
  - Businesses may give a tax number.
  - The workspace's id goes on the customer, the subscription and the
    session.
  - Writ sends Stripe the workspace's name and the owner's verified email
    address, for receipts, the first time an owner subscribes. That is
    recorded as `billing.customer_created`, without either. The card and
    address stay with Stripe.
  - At start-up the API checks each price is active, in Canadian dollars,
    and recurs once a month or once a year as its plan says, and refuses
    to start if not (`CheckPrices`). If Stripe does not answer it only
    warns, so an outage at Stripe cannot keep Writ down.
- **Subscribing during a trial**:
  - The first charge waits until the trial ends (Stripe's `trial_end`),
    when more than two days are left. Stripe refuses a closer end.
  - With two days or less left, it charges at once.
- **Stripe's customer portal** handles changing the card or the plan,
  invoices and receipts, and cancelling. Writ builds none of these.
- **Statuses.** `tenants.billing_status` gains `active`, `past_due` and
  `ended`. A worker (`billing.EventWorker`) reads each subscription
  event and sets the status from all of the workspace's subscriptions:
  - Active or trialing in Stripe means `active`.
  - Past due or unpaid means `past_due`.
  - Cancelled or paused means `ended`.
  - Incomplete means nothing yet: a trial stays a trial.
  - Paused counts as ended, as nothing is paid, but Stripe can resume
    it: no second subscription starts while one is paused
    (`already_subscribed`). Writ does not pause subscriptions itself.
  - If any subscription is active the workspace is active. Otherwise,
    if any is past due it is past due. Otherwise, if any has ended it
    has ended.
  - Events older than the last one applied to a subscription change
    nothing, and Stripe never restarts a cancelled subscription.
    Stripe's times are whole seconds; of two events in the same second,
    the one further along (pending, then active or past due, then ended)
    wins.
- **A failed payment has 14 days' grace** (`tenants.GracePeriod`,
  `tenants.grace_ends_at`).
  - The plan left the length open. 14 days matches Stripe's default
    schedule of retries (about two weeks) before it gives up.
  - The workspace works as usual until the grace ends, then is
    read-only until paid.
  - A workspace already past due keeps the grace it was first given.
    Retries that fail again do not extend it.
- **Read-only** (decision 0064) now also covers an ended subscription
  and a payment late past its grace.
  - Checkout and the portal stay allowed in a read-only workspace
    (`readOnlyAllowed`), so it can be paid for.
- **How the status changes, safely.**
  - The guard trigger still refuses any change to the billing columns
    from the API role. The only ways in are two narrow functions:
    `set_tenant_billing` (platform admins: comped or a trial) and the
    new `set_tenant_subscription`.
  - `set_tenant_subscription` sets only `active`, `past_due` or
    `ended`, and changes only the tenant of the transaction. It belongs
    to the tenants module and reads no billing table: the billing module
    calls it only for a workspace it holds a Stripe customer for, from
    events the webhook found that customer for.
  - It never touches a comped workspace: Stripe does not undo an
    admin's decision. To comp a paying workspace, cancel its
    subscription in Stripe too.
  - **Cancelling during a trial does not cut it short.** The trial's end
    stays on the tenant once a subscription starts (the API shows it
    only on a trial). A subscription that ends before that time puts the
    workspace back on its trial; one that ends after it makes it
    `ended`.
  - The worker records each change in the audit log as
    `billing.status_changed`, by Writ, with the status the workspace now
    has. Starting a checkout is recorded as `billing.checkout_started`.
- **A new permission, `billing.manage`**, for owners only, like
  `payment.manage`.
- **Its own webhook**: `POST /v1/webhooks/stripe-billing`.
  - It has its own secret (`BILLING_WEBHOOK_SECRET`), as an endpoint on
    Writ's own account.
  - It listens to `customer.subscription.created`, `.updated`,
    `.deleted`, `.paused` and `.resumed`.
  - Events from connected accounts (with an `account`) are ignored: they
    are `payments`'.
  - The customer finds the workspace (`find_billing_customer`).
- **Its own key**: `BILLING_STRIPE_KEY`, not `STRIPE_SECRET_KEY`.
  - Billing then does not turn payments on, or the other way round.
  - A restricted key needs only Customers, Checkout Sessions and the
    customer portal, and reading Prices.
  - `BILLING_DIR` runs a stand-in instead, for development. With
    `BILLING_WEBHOOK_SECRET` set, its checkout sends the billing webhook
    the event that starts the subscription, as Stripe would.
- **Web: Settings → Billing** (`/app/settings/billing`), for owners:
  - It shows the status and the plan.
  - Buttons go to Checkout for each plan offered, and to Stripe's
    portal. Whether the plans are offered is the API's to say
    (`can_subscribe` on GET .../billing); the app decides nothing.
  - Stripe sends the owner back to it.
  - The banner and the Plan section in Settings say when a payment has
    failed or the subscription has ended, and link owners there. Others
    are told an owner can.
- **The trial emails now link to Settings → Billing** instead of the
  contact page.

## Not done

- **Off in deployed environments** until #123 settles the Stripe
  Canada account and Writ's GST/HST and QST registration. The
  `BILLING_*` settings are not in Terraform.
  `TENANT_TRIALS` stays off until both are done (before-launch.md).
- **Writ's pages show no prices**: Checkout does.
- **The email and Settings link go to the current workspace.** An
  owner of several workspaces may have to switch first, as with any
  link into the app.
- **No emails of its own for a failed payment.** Stripe's customer
  emails (failed payment, receipts, upcoming renewal) are turned on in
  its Dashboard (runbook), and the banner says so in the app.
