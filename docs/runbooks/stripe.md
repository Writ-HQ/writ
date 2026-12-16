# Stripe (payments, decision 0057)

Workspace payments moved to each workspace's own Helcim account
(decision 0088): see "Workspace payments" in runbooks/helcim.md. These
steps are kept until step 4 of issue #239 removes what is left of
Stripe. `STRIPE_SECRET_KEY` is no longer read (the API refuses to start
with it); `STRIPE_WEBHOOK_SECRET` and the webhook (step 3) only apply
events for payments made through Stripe before.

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

# Billing

Paying for Writ moved to Helcim (decision 0087): see runbooks/helcim.md.
