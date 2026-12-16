# Helcim (paying for Writ, decision 0087)

Billing is off in every deployed environment until #123 settles Writ's
tax registration (GST/HST, and QST for Quebec) and before-launch.md's
billing item is done. It runs on Writ's own Helcim account. Workspaces'
own payment links use their own Helcim accounts: see "Workspace
payments" at the end.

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

# Workspace payments (decisions 0088 and 0089)

Payment links are off in every deployed environment until #123 and
before-launch.md's payments item are done. Each workspace connects its
own Helcim account; Writ's operator sets up only the key.

1. **Key.** Make 32 random bytes (`openssl rand -base64 32`) and store
   them as `PAYMENTS_TOKEN_KEY` for the API and the worker, with
   `WEB_URL` set (links go to `<WEB_URL>/<language>/pay#<token>`). The
   key seals the tokens owners paste, and signs the links. Changing it
   makes every connected account and every open link unusable: owners
   paste their tokens again.
2. **A workspace's token.** On a Helcim developer test account, do what
   Settings → Payments tells an owner: an API Access Configuration named
   "Writ" with General **Read & Write** (monthly payments make a plan
   and subscriptions), Settings **No access**, Transaction Processing
   **Positive Transaction**, and the web app's address on the checkout
   list. Paste the token in Settings → Payments of an advocacy
   test workspace and see "Connected" with its last four characters.
   If paying later fails with Helcim refusing to show the transaction,
   the token needs more access to read transactions than Helcim's docs
   say: raise General and note it on the page's steps.
3. **Check it** on the test account.
   - Ask for a $10 payment for nobody in particular, open the link in a
     private window, give a name and email, and pay with one of Helcim's
     test cards. See "Thank you", then the payment as Paid in Writ with
     the payer added to the contacts, and in Helcim a purchase with the
     invoice number `WRIT-...`.
   - Ask for another, pay it, and close the tab as soon as Helcim's form
     says it is approved. Within 25 minutes (the worker's
     `payments.check`) see it as Paid.
   - Pay with a declining test card and see the page say so, with
     nothing recorded.
   - Ask for a payment for a membership of a 12-month type and pay it:
     a term is added.
   - Ask for a $15 monthly payment and pay it. See it as Paid in Writ,
     with "monthly payments starting" and then (within a few minutes,
     the worker's `payments.subscribe`) no note. In Helcim see a payment
     plan "Writ monthly payments", a customer whose code is the
     invoice number `WRIT-...`, and a subscription for $15 starting the
     same day next month. If making the plan is refused, the token needs
     Settings Read too: say so on the page's steps.
   - Ask for a second monthly payment and pay it: Helcim has no second
     plan.
   - Use Helcim's test tools (or wait a month) to have the subscription
     take a payment, then within the hour (`payments.renewals`) see a
     second payment of $15 in Writ for the same payer.
   - Select "Stop monthly payments" on it, and see the subscription
     cancelled in Helcim. Cancel the other one in Helcim's dashboard and
     see "monthly payments stopped" in Writ within the hour.
   - A one-month membership type with a price: ask for its payment and
     pay it (a month is added), then cancel the membership and see its
     subscription cancelled in Helcim.
   - Disconnect, and see that the open link can no longer be paid.
   - The API logs `payments=helcim` at start-up, and the admin panel's
     System tab says Helcim for payments.

Development: set `PAYMENTS_DIR=./.payments`, any 32-byte base64 value as
`PAYMENTS_TOKEN_KEY`, and `WEB_URL`. The stand-in takes any token of 16
characters or more without "refused" in it. Its "card form" is a button
on the pay page that finishes the payment at once. To play a payer who
closed the tab, start a checkout, leave the page, and run `make worker`;
the end-to-end tests (api/internal/e2e/payments_test.go) do the same
with `StandIn.SetPaid` and `StandIn.Decline`. The stand-in keeps plans
and subscriptions in `recurring.json` in its folder;
api/internal/e2e/monthly_payments_test.go plays later months with
`StandIn.TakeMonth` and a cancellation in Helcim with
`StandIn.CancelInHelcim`.
