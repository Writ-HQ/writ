# 0064: The free trial, and read-only workspaces

Date: 2026-12-10

Part one of issue #130 (billing, the trial, onboarding and sign-up).
Decision 0047 says every new workspace gets a 14-day free trial; this is
how the trial works. Billing through Stripe (part two) adds paid plans.

## What changed

- **Every workspace has a billing status** (`tenants.billing_status`):
  - `comped`: it does not pay and is never read-only.
  - `trial`: on a free trial until `tenants.trial_ends_at`.
  - The plan in #130 also lists active, past due and ended. Part two
    adds the paid ones (active, past due) with Stripe. "Ended" is not
    stored: it is a trial whose end has passed, which the API reports as
    `read_only`.
- **Who starts where:**
  - With `TENANT_TRIALS` on, a new workspace starts a 14-day trial when
    it is created. It is off by default, and new workspaces are then
    comped: until Writ has billing (part two), a trial would only lock a
    pilot workspace with no way to pay. Turn it on with billing.
  - A new campaign is comped. A free trial for a campaign waits for the
    election lawyer (decision 0047); comping it until then keeps
    campaigns usable without offering a trial.
  - Every workspace made before this is comped: the pilot never loses
    access.
- **Only a platform admin changes a workspace's billing** (not in the
  plan, but needed so that a trial can be extended or a workspace comped
  without database access), through
  `POST /v1/admin/workspace-billing`. The admin needs no membership, and
  gets none.
  - The admin can comp a workspace, or set when its trial ends (to
    extend one or start one again). A reason is required.
  - The database function `set_tenant_billing` makes the change and
    records `tenant.billing_changed` in the workspace's activity log,
    with the admin and the reason.
  - A trigger refuses any other change to the two columns from the API
    role.
  - The path does not name a tenant, because a tenant in the path would
    send the request through the membership check.
- **Read-only:** a workspace on a trial is read-only from the moment the
  trial ends. The API works that out from the two columns on every
  request; nothing changes in the database when a trial ends.
  - **Refused:** in `httpserver.TenantContext`, every tenant operation
    except GET answers 403 `workspace_read_only`, for people and API keys
    alike.
  - **Still allowed** (`readOnlyAllowed`, which a test checks against the
    spec). The plan names reading, exports, billing, leaving and signing
    out; the rest are reads by another name, or take access away, which a
    workspace that stops paying must still be able to do:
    - the two searches (they send their criteria in a body);
    - exports and access reports;
    - taking access away: leaving or removing a member, withdrawing an
      invitation, and revoking an API key, a webhook or a social account;
    - unscheduling a mailing.
  - **Joining:** an invitation made before cannot be accepted (403
    `workspace_read_only`); it stays pending.
  - **Stopped**, because Writ sends nothing on the team's behalf:
    - A scheduled mailing that falls due goes back to draft with
      `schedule_failure` `read_only`.
    - A scheduled post that falls due fails with `failure` `read_only`.
    - Automatic emails (welcome, birthday, membership ending, quiet-case
      reminders) and social auto-replies are not sent. Their switches
      stay on.
    - Every job that sends or publishes for the team must check
      `tenants.ReadOnlyNow` in its transaction; nothing enforces it for a
      new job.
  - **Not stopped** (a choice the plan did not spell out): what members
    of the public ask for is not the team acting, and refusing it would
    turn away the people the workspace serves.
    - The public side keeps working: signup forms and their confirmations, shift pages,
      unsubscribe links, and messages arriving from Meta. So does a
      mailing that was already sending when the trial ended.
    - Webhooks still deliver what public signups publish: the
      workspace's own data, sent to its own endpoints.
- **Trial notices:** an hourly worker job, `trial.scan`, emails every
  active owner from Writ, in English and then French:
  - when 7 days are left (day 7 of 14);
  - when 2 days are left (day 12);
  - when the trial has ended.
  - Each is an automatic send of kind `trial` (table `automatic_sends`;
    the occasion names the notice and the trial's end), like the
    reminders about quiet cases: it goes to each owner at most once for
    a trial end, one the provider could not take goes at the next run,
    bounces are recorded, and each one sent is in the activity log
    (`automatic_message.sent`).
  - Only the latest notice that applies is sent: a trial extended into
    its last two days does not get the 7-day notice late.
  - Setting a new end makes it a new trial, with notices of its own.
  - The job finds the trials before it knows any tenant, through the
    database function `tenants_on_trial`. The function returns ids and
    end times only.
  - Without email set up, the job does not run.
- **The web app:**
  - Today shows the days a trial has left; in its last week a banner
    above every page says so instead, and once it has ended, that the
    workspace is read-only and what that means. Read-only is what the
    API says; the app does not work it out.
  - Settings shows the plan: comped, the trial's end and the days left,
    or read-only.
  - The error, both new failure reasons and `tenant.billing_changed` in
    the activity log are worded in English and French. The audit-log
    wording test now also reads the actions database functions record.
  - Until part two, the way to keep going is the contact page.

## Not yet

- **Paid plans and paying** come in part two (Stripe Billing).
- **Erasing a workspace** some time after its trial ended (the proposal
  suggests 90 days) waits for a lawyer to confirm the period. It is
  listed in docs/before-launch.md.
- **The trial's sending limits** (200 emails a day, and review of a
  first mailing to more than 500 people) are part four.
