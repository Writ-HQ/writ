# Helcim (paying for Writ, decision 0087)

Billing is off in every deployed environment until #123 settles Writ's
tax registration (GST/HST, and QST for Quebec) and before-launch.md's
billing item is done. It runs on Writ's own Helcim account. Workspaces'
own payments are a separate setup (issue #239), not covered here.

Do the steps on a Helcim developer test account first. To get one, ask
Helcim support (tier2support@helcim.com) with the merchant ID. A test
account skips the allowed-address check (step 2), and its cards are
never charged. Then do them again on the live account.

1. **Tax.** Settings → Tax: add Writ's registrations (GST/HST, and QST
   if registered in Quebec). Helcim works out tax on each payment from
   this table and the plan's tax setting. Writ does not calculate any.
2. **API token.** All Tools → Integrations → API Access Configurations
   → New API Access, named "Writ billing":
   - Tick the checkout integration box and enter the web app's address
     (for example `https://www.writhq.ca`). HelcimPay.js does not open on
     any address that is not listed, and localhost never works.
   - Access restrictions: General **Read & Write** (customers, payment
     plans, subscriptions), Settings **No access**, Transaction
     Processing **Auth** (the $0 card check; Writ never charges a card
     itself, the subscriptions do).
   - Store the token as `BILLING_HELCIM_TOKEN` for the API and the
     worker. Never paste it into chat, an issue or a commit.

   If the API logs "billing plans not checked" with `ERR_FORBIDDEN` at
   start-up, Helcim wants more access for payment plans than its docs
   say. Raise Settings to Read and restart.
3. **Payment plans.** All Tools → Recurring → Payment Plans → New, twice:
   - "Writ monthly": type **subscription** (bills on each
     subscription's own start date), billing period monthly, every 1
     month, currency **CAD**, payment method card, the monthly price as
     the recurring amount, no set-up fee, no free trial (Writ's trial is
     its own), never expires, and the tax setting from step 1.
   - "Writ yearly": the same, billing period yearly.

   Note each plan's id and set
   `BILLING_PLANS=monthly=<id>,yearly=<id>` for the API and the
   worker. At start-up the API reads both plans and refuses to start if
   one is not active, not CAD, not of type subscription, or does not
   bill once a month (monthly) or once a year (yearly). If Helcim does
   not answer, it logs "billing plans not checked" and starts anyway.
4. **Retries.** In the Recurring settings, turn on retries for failed
   payments. Writ gives a past-due workspace 14 days' grace, so keep
   retries within about two weeks. Helcim emails receipts only to a
   customer with an email address, and Writ sends none (open in
   before-launch.md). Check that the card statement shows a name
   owners will recognise as Writ.
5. **Webhook.** All Tools → Integrations → Webhooks: turn it on, set the
   delivery URL to `https://<api host>/v1/webhooks/billing` (Helcim
   refuses a URL with the word "Helcim" in it), and choose **Card
   Transaction**. Store its verifier token as `BILLING_WEBHOOK_VERIFIER`
   for the API. Without it, billing still works: the worker reads every
   subscription back each hour, so changes only show later.
6. **Check it** on the test account.
   - Put a test workspace on a trial with more than two days left (POST
     /v1/admin/workspace-billing).
   - As its owner, open Settings → Billing → Pay monthly. HelcimPay.js
     opens over the page; use one of Helcim's test cards.
   - Back in Writ, see "Subscribed" with the card's last four digits,
     and the first payment on the day after the trial ends.
   - In Helcim, see the customer named after the workspace (no email or
     address) and its subscription to the monthly plan.
   - Process its payment early with a declining test card on the
     customer, and within the hour (or a minute, with the webhook) see
     "Payment overdue" with its grace date. Change the card in Writ and
     see the payment retried and the workspace active again.
   - Switch to yearly, then cancel. While the paid time lasts the
     workspace stays on; once it ends (and the trial with it) the
     workspace is read-only, with Billing still open to its owner.

Development: set `BILLING_DIR=./.billing` and
`BILLING_PLANS=monthly=1001,yearly=1002`, and leave
`BILLING_HELCIM_TOKEN` unset. Optionally set `BILLING_WEBHOOK_VERIFIER`
to any base64 value of 16 bytes or more. The stand-in keeps customers,
card checks and subscriptions as JSON files. Its card check needs no
card: the billing page shows a button that finishes it at once. Run
`make worker` for the hourly read-back. To play Helcim, edit a file in
`.billing/subscriptions`: set `"Status"` to `paused` or `cancelled`, or
add `"payment": {"Number": 1, "Status": "declined"}` for a failed
payment; the worker's next hourly read-back applies it. The billing
end-to-end tests do the same through `StandIn.SetSubscription`
(api/internal/e2e/subscriptions_test.go).
