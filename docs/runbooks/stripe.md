# Stripe (payments, decision 0057)

Payments are off in every deployed environment until #123 says Stripe's
data residency is acceptable. These are the steps for when it is. Use a
test-mode key for staging; never paste a live key anywhere but Secrets
Manager.

1. **Platform account.** In Stripe, create (or use) Writ's platform
   account. Turn on Connect: Settings → Connect, with Canada as a
   supported country. Fill in the platform profile and branding (name,
   icon, colour) that workspaces see during onboarding.
2. **Key.** Create a restricted key with write access to Accounts,
   Account Links and Checkout Sessions, and read access to everything
   else Connect needs. Store it as `STRIPE_SECRET_KEY` in Secrets Manager
   for the API (the worker does not call Stripe).
3. **Webhook.** Developers → Webhooks → Add endpoint:
   - URL: `https://<api host>/v1/webhooks/stripe`
   - Listen to **events on Connected accounts**
   - API version: the one stripe-go v87 pins (2026-11-18.endive)
   - Events: `account.updated`, `account.application.deauthorized`,
     `checkout.session.completed`,
     `checkout.session.async_payment_succeeded`,
     `checkout.session.async_payment_failed`,
     `checkout.session.expired`, `invoice.paid`,
     `customer.subscription.deleted`, `charge.refunded`
   Store its signing secret as `STRIPE_WEBHOOK_SECRET`.
4. **WEB_URL** must be set: Stripe sends owners back to
   `<WEB_URL>/<locale>/app/settings/payments` and payers to
   `<WEB_URL>/<locale>/payments/thanks`.
5. **Check it.** In an advocacy test workspace, as owner: Settings →
   Payments → Connect Stripe, finish onboarding with Stripe's test data,
   and see "Ready to take payments". Ask for a $10 payment, pay it with
   test card 4242 4242 4242 4242, and see it as Paid with the payer
   linked to a person. Ask for a monthly one, pay it, then in the
   connected account's Dashboard advance the test clock a month and see
   the second payment; refund the first and cancel the subscription, and
   see both recorded. The API logs `payments=stripe stripe_webhook=true`
   at start-up.

Development: set `PAYMENTS_DIR=./.payments`, any `whsec_` value as
`STRIPE_WEBHOOK_SECRET`, and `WEB_URL`. The stand-in writes accounts and
checkouts as JSON files and returns the success page as the "checkout"
link; send signed events with `stripehook.Sign` (see
api/internal/e2e/payments_test.go) to play Stripe.

# Billing (paying for Writ, decision 0065)

Billing is off in every deployed environment until #123 settles the
Stripe Canada account and Writ's GST/HST and QST registration. It is on
Writ's own account, not Connect, and is set up apart from payments.

1. **Prices.** Products → add a product "Writ" with two recurring
   prices in **CAD**: monthly and yearly. Set each price's tax behaviour
   (exclusive: tax is added on top). Note their ids (`price_…`).
2. **Stripe Tax.** Settings → Tax: set the origin address, add Writ's
   registrations (GST/HST, and QST if registered in Quebec), and set the
   product's tax code to software as a service.
3. **Customer portal.** Settings → Billing → Customer portal: allow
   updating the payment method and the billing address, viewing
   invoices, cancelling at the end of the period, and switching between
   the two prices. Its default configuration is the one Writ uses.
4. **Customer emails.** Settings → Billing → Subscriptions and emails:
   turn on emails for failed payments, receipts and upcoming renewals,
   and leave Smart Retries on (about two weeks; Writ's grace is 14 days).
   Choose to cancel the subscription when all retries fail.
5. **Key.** Create a restricted key with write access to Customers,
   Checkout Sessions and Customer portal (Billing portal sessions), read
   access to Prices, and nothing else. Store it as `BILLING_STRIPE_KEY` for the API (the worker
   does not call Stripe).
6. **Webhook.** Developers → Webhooks → Add endpoint:
   - URL: `https://<api host>/v1/webhooks/stripe-billing`
   - Listen to **events on your account** (not connected accounts)
   - API version: the one stripe-go v87 pins (2026-11-18.endive)
   - Events: `customer.subscription.created`,
     `customer.subscription.updated`, `customer.subscription.deleted`,
     `customer.subscription.paused`, `customer.subscription.resumed`
   Store its signing secret as `BILLING_WEBHOOK_SECRET`.
7. **Settings.** `BILLING_PRICES=monthly=price_…,yearly=price_…` for the
   API and the worker, and `WEB_URL` (Stripe sends owners back to
   `<WEB_URL>/<locale>/app/settings/billing`). At start-up the API reads
   each price and refuses to start if one is not active, not in CAD, or
   does not recur once a month (monthly) or once a year (yearly); if
   Stripe does not answer it logs "billing prices not checked" and
   starts. It then logs `billing=stripe billing_webhook=true`.
8. **Check it.** Put a test workspace on a trial with more than two
   days left (POST /v1/admin/workspace-billing). As its owner, Settings →
   Billing → Pay monthly; in Checkout give a Quebec address and test card
   4242 4242 4242 4242, and see QST and GST added and no charge today.
   Back in Writ, see "Subscribed". In the Dashboard, advance the test
   clock past the trial and see the charge; use card 4000 0000 0000 0341
   for a failing renewal and see "Payment overdue" with its grace date.
   Cancel in the portal: while the workspace's own trial has not ended
   (Writ's clock, not the test clock) it is back on its trial; after
   that, see "Subscription ended" and the workspace read-only, with
   Billing still open to its owner.

Development: set `BILLING_DIR=./.billing`,
`BILLING_PRICES=monthly=price_dev_monthly,yearly=price_dev_yearly`, any
`whsec_` value as `BILLING_WEBHOOK_SECRET`, and `WEB_URL`. The stand-in
writes customers and checkouts as JSON files, returns the success page
as the "checkout" link, and starts the subscription by sending the
billing webhook its `customer.subscription.created` itself (run
`make worker` to apply it). To change or end it, send signed
subscription events with `stripehook.Sign` to the billing webhook (see
api/internal/e2e/subscriptions_test.go) to play Stripe.
