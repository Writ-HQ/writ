# 0064: The free trial, and read-only workspaces

Date: 2026-12-10

Part one of issue #130 (billing, the trial, onboarding and sign-up).
Decision 0047 says every new workspace gets a 14-day free trial; this is
how the trial works. Billing through Stripe (part two) adds paid plans.

## What changed

- **Every workspace has a billing status** (`tenants.billing_status`):
  - `comped`: it does not pay and is never read-only.
  - `trial`: on a free trial until `tenants.trial_ends_at`.
  - Part two adds the paid statuses.
- **Who starts where:**
  - A new workspace starts a 14-day trial when it is created.
  - A new campaign is comped. A free trial for a campaign waits for the
    election lawyer (decision 0047); comping it until then keeps
    campaigns usable without offering a trial.
  - Every workspace made before this is comped: the pilot never loses
    access.
- **Only a platform admin changes a workspace's billing**, through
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
    spec):
    - the two searches (they send their criteria in a body);
    - exports and access reports;
    - taking access away: leaving or removing a member, withdrawing an
      invitation, and revoking an API key, a webhook or a social account;
    - unscheduling a mailing.
  - **Stopped**, because Writ sends nothing for the workspace:
    - A scheduled mailing that falls due goes back to draft with
      `schedule_failure` `read_only`.
    - A scheduled post that falls due fails with `failure` `read_only`.
    - Automatic emails (welcome, birthday, membership ending, quiet-case
      reminders) and social auto-replies are not sent. Their switches
      stay on.
  - **Not stopped:**
    - The public side keeps working, for the people the workspace
      serves: signup forms and their confirmations, shift pages,
      unsubscribe links, and messages arriving from Meta. So does a
      mailing that was already sending when the trial ended.
    - Webhooks still deliver what public signups publish: the
      workspace's own data, sent to its own endpoints.
- **Trial notices:** an hourly worker job, `trial.scan`, emails every
  active owner from Writ, in English and then French:
  - when 7 days are left;
  - when 2 days are left;
  - when the trial has ended.
  - Each notice goes once for each trial end (table `trial_notices`,
    unique on tenant, kind and end). It is recorded before it goes, so a
    failure to send loses that one email rather than sending two.
  - Only the latest notice that applies is sent: a trial extended into
    its last two days does not get the 7-day notice late.
  - Setting a new end makes it a new trial, with notices of its own.
  - The job finds the trials before it knows any tenant, through the
    database function `tenants_on_trial`. The function returns ids and
    end times only.
  - Without email set up, the job does not run, so notices are not
    recorded as sent.
- **The web app:**
  - A banner above every page says how many days are left during the
    last week of a trial, or that the workspace is read-only and what
    that means.
  - Settings shows the plan: comped, the trial's end and the days left,
    or read-only.
  - The error and both new failure reasons are worded in English and
    French.
  - Until part two, the way to keep going is the contact page.

## Not yet

- **Paid plans and paying** come in part two (Stripe Billing).
- **Erasing a workspace** some time after its trial ended (the proposal
  suggests 90 days) waits for a lawyer to confirm the period. It is
  listed in docs/before-launch.md.
- **The trial's sending limits** (200 emails a day, and review of a
  first mailing to more than 500 people) are part four.
