# Writ — Project Memory

## What this is
A multi-tenant, automated CRM for any organisation in Canada: constituency
offices, political campaigns, advocacy groups, nonprofits and charities,
and businesses (decision 0046). It started from Campaign Nucleus (US), with
native social media integration and Canada-specific compliance, bilingual
support, and privacy. How Writ grows beyond political customers is in
/docs/proposals/writ-for-everyone.md; charity and business kinds, feature
packs, organisations and payments from it are built (decisions 0048, 0049
and 0057).

Each customer (an office, a campaign, a group, a charity or a business) is
a tenant. Tenants are often political opponents or competitors, so data
isolation between them is the most important property of the system.

## Users
- Owner (an office or campaign manager, an executive director, a business
  owner): full control, billing, exports
- Admin: manages team, settings, and data
- Staff: day-to-day CRM, messaging, social inbox
- Volunteer: limited access to assigned lists only

First customer type: constituency offices (federal or provincial), then
campaigns and advocacy groups; see /docs/decisions/0007. Keep the schema
jurisdiction-neutral. Office and campaign data must never mix (product
plan, Guardrails), and Writ does not connect to WhatsApp for any customer
(its policy bars political use and companies offering political
campaigning services, which Writ is; decision 0046).

## Roadmap (15 weeks)
- Weeks 1–3: Foundation — repo, CI, staging, auth with MFA, tenants, roles,
  invitations, audit log, row-level security
- Weeks 4–7: Core CRM — contacts, households, tags, custom fields, segments,
  CSV import (validate, preview, commit, rollback), deduplication, consent
- Weeks 8–10: Email (SES), bilingual templates, unsubscribe, tracking,
  signup forms and landing pages. Pilot starts week 10.
- Weeks 11–15: Social — Facebook and Instagram unified inbox matched to
  contacts, scheduled publishing with approvals. Penetration test week 15.
- Later: automation journeys (Temporal), donations and tax receipts, events,
  riding maps (PostGIS), SMS, more social platforms, AI features, mobile
  canvassing app. Proposed beyond that (not approved): CRA charity
  receipts, pipelines and invoices; see
  /docs/proposals/writ-for-everyone.md.

Current status: Week 1. API skeleton exists in /api (config, slog JSON
logging, request ID and recovery middleware, graceful shutdown, /healthz,
/readyz, Dockerfile, Makefile with run/test/lint). OpenAPI contract with
error and pagination conventions, `make generate` (oapi-codegen,
openapi-typescript) are in place. CI (lint, race tests, govulncheck,
generated-code check, web type-check, Docker build) and Dependabot are
configured but have not run yet: the repo is not on GitHub. Error codes
live in /api/internal/apierror/codes.go and must match the ErrorCode enum
in the spec. /web is a Next.js 16 App Router app (TypeScript strict,
Tailwind 4, next-intl 4) beside the generated API client in
/web/src/lib/api. Every route is under /[locale] (en, fr); strings live in
/web/messages/en.json and fr.json, and a Vitest test fails if their keys
differ or a value is empty. Next.js 16 calls middleware proxy.ts
(/web/src/proxy.ts). TypeScript stays on 5.x because openapi-typescript
requires it. The landing page is /web/src/app/[locale]/page.tsx, built
from /web/src/components/landing (Host Grotesk font, black and white with a pale
sky gradient; product visuals are coded mock-ups with fictional data, not
screenshots). Its buttons go to sign-up, log-in, the contact page (demo, help; its cards open an email to Writ), the public preview and the legal pages, which include an accessibility statement (/accessibility, WCAG 2.1 AA as the aim, not yet audited) and the data deletion instructions Meta asks for (/data-deletion), and the blog (/blog, posts in /web/src/content/blog in both languages, written in the docs' Markdown). A second test
fails if a French value is identical to the English one unless the key is
allowlisted. Web sign-in is in: authorization code with PKCE against
Zitadel's hosted login through openid-client (routes /api/auth/login,
callback and logout in /web/src/lib/auth/routes.ts). Tokens live only in
an encrypted httpOnly cookie (SESSION_SECRET), refreshed in proxy.ts
(/web/src/lib/proxy-handler.ts). Server code calls the API as the user
through /web/src/lib/api/server.ts, which handles the 401 codes and 503
(/web/src/lib/api/call.ts). /[locale]/app needs sign-in; pages there
call requireSession (/web/src/lib/auth/server.ts) before reading data.
The hero frames /[locale]/preview (fictional data, public).
Nothing has run against a real
Zitadel yet: /docs/runbooks/zitadel-web-app.md has the console steps and
checks. See /docs/decisions/0011. PostgreSQL 18
is in: migrations in /api/db/migrations (tenants, users, memberships,
audit_log), roles writ_owner and writ_app, sqlc per module, and
database.WithTenant (sets app.tenant_id and app.user_id) and
database.WithUser (user only, before a tenant is chosen) as the transaction
helpers. Every table is under row-level security; users are created only
through the provision_user database function. Database tests use
testcontainers via /api/internal/database/dbtest and need Docker.
Follow-ups are listed in /docs/decisions/0002. Authentication is in: httpserver.Authenticate verifies the Zitadel JWT
access token on every request except the public endpoints (which must
match `security: []` in the spec), auth.Service finds or creates the user,
and handlers read it with auth.UserFromContext. GET /v1/me is the first
authenticated endpoint. Tests use the fake identity provider in
/api/internal/auth/authtest; end-to-end tests are in /api/internal/e2e.
Profile data (email only if verified, name, locale) comes from the
provider's userinfo endpoint, on first sight and when older than 24 hours (5 minutes without a verified email),
never from access token claims. OIDC_REQUIRE_MFA adds an optional check of
the authentication-method claim (error code mfa_required); its accepted
values (OIDC_MFA_METHODS) have no default. Access tokens carry no such
claim, so it needs token introspection (OIDC_INTROSPECTION_CLIENT_ID and
_SECRET, an API application in the Writ project; auth.Introspector),
whose answer gives amr ("mfa") and auth_time; Terraform sets it with
own_sign_in_enabled. A password reset sets users.sessions_ended_at, and
the API refuses every login that started before it, refreshed tokens
included (401 session_ended); decision 0069. A passkey alone satisfies Force MFA
(checked locally on v4.21.0 by infra/zitadel/local/passkey-check.py,
2026-12-11); passkeys are allowed in Terraform and docker-compose.
Writ's own sign-in pages are planned (docs/proposals/own-sign-in.md;
decision 0069): Zitadel does not enforce Force MFA when another login
UI finishes a sign-in, so the web app's callback refuses an ID token
without "mfa" in amr (SIGNIN_REQUIRE_MFA; false only on localhost), and
Zitadel locks an account after five wrong passwords or codes.
infra/zitadel/local/session-check.py checks what this relies on.
The API side is in (package signin; POST /v1/sign-in/start, /password,
/passkey, /code): only the web app's server calls it (Writ-Sign-In-Key,
SIGNIN_CLIENT_KEY; otherwise 404), it calls Zitadel's Session API with a
login client's token (SIGNIN_ZITADEL_TOKEN; without it 503
provider_not_configured), carries a sealed state between steps
(SIGNIN_STATE_KEY, 10 minutes, no email address), answers an unknown
address as a password account, limits per forwarded address and login
name, and decides itself when a session may finish (policy.go: Force
MFA is applied here). infra/zitadel/local/signin-api-check.py checks
it, with the other API-level checks, in CI ("Sign-in checks", on
sign-in PRs and nightly); Terraform's own_sign_in_enabled makes its secrets. The web pages are
in: /[locale]/login?authRequest=... (where Zitadel sends the web
application's sign-ins once switched) runs each step as a server action
(/web/src/lib/auth/sign-in-flow.ts; SIGNIN_CLIENT_KEY, state cookie
writ-sign-in-step) and sends the browser to the callback itself.
Switching needs Zitadel's instance "Login V2 required" off
(runbooks/zitadel-web-app.md; locally infra/zitadel/local/own-sign-in.py
on|off); sign-in-pages-check.py checks the pages in a browser. An
account with no second step adds one while signing in (phase 2a; POST
/v1/sign-in/setup and /setup/finish): a passkey, an authenticator app
(QR code drawn by the web server; issuer Writ) or a security key, as the
instance allows. A person manages their own in Settings -> Your sign-in
(phase 2b; /app/settings/sign-in, /v1/me/sign-in-methods): the API asks
who they are first (passkey, or password and second step; good for ten
minutes), refuses to remove the last way in (409 last_sign_in_method),
and records each change as a security event and emails it (job
signin.method_changed; also for a second step added or a provider
connected while signing in). Its "Sign out everywhere" (POST
/v1/me/sign-out-everywhere; security event sessions.ended) ends every
login, this one too, as a reset does. The profile page
(/app/profile; decision 0071) changes one's own name (PUT
/v1/me/profile, written to users at once) and address (POST /v1/me/email
and /email/finish: the same who-are-you step, then a code to the new
address through sign_ups; Zitadel hears only once it is right; security
event profile.email_changed; job signin.email_changed tells the old
address, sealed), lists sign-in methods and workspaces (leave), and
shows a face from @winkfold/avatars picked by user id, or one the person
chose from all 118 in a window (women, men, characters; users.avatar,
PUT /v1/me/avatar; decision 0073); signing out asks first. A welcome tour
(a few steps, per role, sections and packs, highlighting the sidebar;
/web/src/lib/tour) opens once per person in a workspace that can be
used; finishing or skipping it records users.tour_seen_at (POST
/v1/me/tour; everyone before it marked seen); on wide screens its
window moves beside each step's sidebar link. Forgotten passwords are in
(phase 3; /forgot-password and /reset-password#token; POST
/v1/sign-in/forgot-password, /reset-password/check and /reset-password):
the API seals Zitadel's code into the link and the worker emails it
(jobs signin.reset_link and signin.password_changed; the worker has
SIGNIN_STATE_KEY, never the Zitadel token); a reset signs nobody in and
unlocks nothing. Creating an account is in (phase 4; on
/signup?authRequest=..., where the log-in page sends an auth request with
prompt=create; POST
/v1/sign-in/request, /sign-up, /sign-up/code and /sign-up/password): name
and email, an emailed six-digit code (30 minutes, five tries counted in
table sign_ups, sealed, seen only by naming its id in app.sign_up_id;
job signin.sign_up), a password, then a second step. Zitadel hears of
the account only once the code is right. The API refuses it (403
sign_up_closed) unless Zitadel's "Register allowed" is on, because
Zitadel does not apply that to the login client; invited people do not
need it, with their invitation's token (kept in the tab's storage) and
the address it was sent to (tenants.Service.Invited, find_invitation). An address with an account gets the same answer and a different
email. Google, Microsoft and Facebook are in (phase 5; POST
/v1/sign-in/provider, /provider/finish, /provider/sign-up and
/provider/sign-up/code; page /login/provider): through Zitadel's identity
provider intents, offered only when Zitadel has them and "External IDP
allowed" is on (the API applies that). A provider is a first step, as a
password is. An account at one that is connected to no Writ account is
never matched by address: its owner logs in to connect it, or creates an
account. providers-check.py checks them with a stand-in. Both ways of
creating an account first ask the person to agree to the terms, privacy
and acceptable use policies in a window (decision 0074); the API
requires terms_version (the legal pages' LEGAL_UPDATED date) and records
it with the time in terms_acceptances (user-scoped, append-only, never
purged) once the account exists.
OIDC_AUDIENCE is the Zitadel project ID.
Zitadel is the system of record for sign-ins.
security_events is a user-scoped, append-only table (RLS on app.user_id)
for user provisioned, email changed, account disabled or enabled,
sign-in methods added or removed in Settings, passwords reset, and
mfa_required rejections. users.disabled_at is the app-level kill switch:
checked on every request (error code account_disabled), not settable by
the API role, and every change is recorded by a trigger. Access tokens
live one hour. ENVIRONMENT (local, staging, production; default
production) turns on the interactive API docs at /docs outside production.
/api/cmd/devtoken gets a developer an access token through the device
flow. The real-token test against the development Zitadel passed on
2026-11-13: see /docs/runbooks/zitadel-smoke-test.md and
/docs/decisions/0004. Work deferred to before the pilot or launch is
listed in /docs/before-launch.md; add to it whenever something is
deferred. /infra holds Terraform for staging (modules network, database,
ecs-service, github-deploy, environment; instantiated in
/infra/environments/staging; state bucket in /infra/bootstrap). It is
validated and plan-tested but has never been applied. /api/cmd/migrate
applies migrations and ships in the API image. Staging also runs the
web app on AWS once web_url is set (web/Dockerfile,
infra/modules/environment/web.tf; decision 0081): at www.writhq.ca, whose
DNS is at Cloudflare (web_dns_external), with app.staging.<base_domain>
forwarding there (web_redirect_hosts; decision 0083), the
worker (deployed after the API), Redis (ElastiCache for Valkey, TLS and a
password; REDIS_URL is a secret; off in staging until the pilot, budget
alerts at 20, 40 and 60 USD), the daily `purge retention` on
EventBridge Scheduler, and an SNS alarms topic (failed purges, failed
jobs, no worker); `web_url` gives the API WEB_URL. ERASURE_KEY is an
empty Secrets Manager secret Terraform passes to the API, worker and
purge; a person sets its value once (runbook step 5b). Terraform is checked
locally with the hashicorp/terraform Docker image when it is not
installed.
.github/workflows/deploy-staging.yml deploys on merge to main through
OIDC, but only when the repository variable DEPLOY_ENABLED is true. See
/docs/runbooks/staging.md and /docs/decisions/0003; the pilot's steps
on real services, in order with their checks, are
/docs/runbooks/pilot.md (issue #124). Staging opts in to
cost savings whose defaults keep production as it is (issue #81): a
fck-nat instance instead of the NAT gateway, Graviton (ARM64) tasks (the
deploy builds the image for the task definition's architecture), the
worker on Fargate Spot. Its office_hours (weekdays 08:00-20:00 Toronto:
services scaled to zero and the database stopped outside them) is off:
staging is always on (decision 0082); the code stays for turning it
back on. `make staging-off` / `staging-on` / `staging-status` turn all of
staging off or on by hand (infra/scripts/staging-power.sh; decision
0084). Production is written but not applied (decision 0085):
/infra/environments/production, in staging's AWS account, at pilot size
(high_availability grows it), at api., auth. and www.writhq.ca (needs
writhq.ca's DNS in Route 53 first); released by hand through
.github/workflows/release-production.yml, which takes a commit staging
deployed successfully and waits for a reviewer in the GitHub environment
production, the only subject its deploy role trusts. Each successful
release is then published as a GitHub release tagged v<year>.<month>.<day>
(.github/scripts/release-notes.sh: an optional summary, then the pull
requests merged since the last one, mentioning nobody). Steps:
/docs/runbooks/production.md. Self-hosted Zitadel is written but
not applied (decision 0033, issue #86): zitadel*.tf in
/infra/modules/environment (own RDS, Zitadel and Login V2 in one task at
auth.<env>.<base_domain>, which becomes the API's OIDC issuer; off unless
zitadel_enabled), images pinned in /infra/zitadel/release.json and
built by .github/workflows/zitadel.yml (run by hand), operator steps in
/docs/runbooks/zitadel.md. A local Zitadel runs from docker-compose
(profile zitadel, `make zitadel-up`, `make zitadel-seed`; issuer
http://localhost:8180; /docs/runbooks/zitadel-local.md). Tenants are in: the
tenant comes from the path (/v1/tenants/{tenant_id}/...), and
httpserver.TenantContext checks membership for every operation with a
{tenant_id} parameter and puts the tenant and role in the request context
(tenants.MembershipFromContext). Anything but an active membership of a
live tenant is 404, identical to an unknown path. Roles are owner, admin,
staff, volunteer; the permission table is in
/api/internal/tenants/permissions.go and a test pins it. Tenant creation
needs users.platform_admin (set only by an operator, recorded as a
security event, grants no access to any tenant) unless TENANT_SELF_SERVE is
true. Slugs are generated with a random suffix. Modules record audit
events with audit.Record in their own transaction, and build error bodies
with apierror.New. See /docs/decisions/0005. Owners read the audit log
(GET /v1/tenants/{tenant_id}/audit-events, package auditlog, permission
audit.read, owners only; web Settings -> Activity log, every action
worded in /web/src/lib/audit/audit.ts, which a test checks against the Go
code). See /docs/decisions/0043. Every tenant has a kind
(office, campaign, advocacy, charity or business): required at
creation, returned on every tenant, and never changed (a trigger refuses
it from every role). See /docs/decisions/0008. The kind decides the tenant's packs (political, nonprofit,
charity_receipts, business; table in /api/internal/tenants/packs.go,
pinned by a test; `packs` on every tenant). An operation marked
`x-writ-pack` in the spec (and in httpserver's packOperations) is 404
for a tenant without the pack; sidebar sections can name a pack. See
/docs/decisions/0048. Team management is in: list members, change a
role, remove a member or leave (/v1/tenants/{tenant_id}/members).
Admins cannot act on owners or make anyone an owner, the last owner
stays (error code last_owner), and every team change locks the tenant
row and decides with roles re-read under the lock. Other modules show
users through auth.People, never by reading users. See
/docs/decisions/0009. Invitations are in: an owner or admin invites an
address with a role and gets a one-time token (only its hash is stored)
to send as a link; the invitee accepts signed in, only with that address
verified by Zitadel (POST /v1/invitations/preview and /accept, token in
the body). With MAIL_FROM, Writ emails the link instead (both languages;
the token is made by the job, messaging.InvitationWorker, and never
returned or stored), unless the inviter sends send_email false.
See /docs/decisions/0010. People are in (module contacts; API under
/v1/tenants/{tenant_id}/people, /households and /tags): names,
language (en, fr, unknown), up to five emails and phones (E.164),
households (one per normalised address; move one person or everyone),
and tags. Delete is undo-able (POST .../restore). Search text goes in a
POST body, never a URL, and cursors carry ids only. Owners, admins and
staff work with people; renaming or deleting tags is owners and admins;
volunteers see none until lists exist. See /docs/decisions/0012.
Consent is in: an append-only history per person and channel (email,
sms, phone, mail) in consent_events; a person's consent now is their
latest change by occurred_at, shown as `consent` on every person. See
/docs/decisions/0013. Custom fields are in: a tenant defines up to 50
(text, number, date, yes_no, choice; kind never changes; field.manage is
owners and admins), and values are `fields` on every person, keyed by
field id. See /docs/decisions/0014. Cases are in (module cases;
/v1/tenants/{tenant_id}/cases and /case-topics): one person per case,
numbered per tenant, status open/waiting/closed, topic, assignee (an
active member who works on cases), due date, agency, consent to act,
notes, and an append-only history (case_events). A case needs attention
when not closed and overdue or quiet for 14 days. PATCH empties optional
fields through `clear`. Staff open and work cases; deleting cases and
managing topics is owners and admins. Other modules read people through
contacts.Names and roles through tenants.ActiveRoles. See
/docs/decisions/0015. Today is in (GET /v1/tenants/{tenant_id}/today,
package today, no tables): up to five tasks as kinds and counts, which
the web app words, and cases opened and closed this week against last.
See /docs/decisions/0016. Today also carries a getting-started checklist
for owners and admins (add people, invite the team, connect social, open a
form, send a mailing), each item worked out from what exists, until all
are done or one of them hides it for everyone (tenants.checklist_hidden_at,
PATCH checklist_hidden); see /docs/decisions/0053. Lists are in (/v1/tenants/{tenant_id}/lists):
a name and a saved filter (tags, language, consent, city, postal prefix,
field values, has email or phone) evaluated by the same ListPeople query
as /people; volunteers read only the lists assigned to them (list.read
for all roles, list.manage for owners, admins and staff). See
/docs/decisions/0017. Duplicates are in: GET /people/{id}/duplicates
suggests matches (email, phone, name; household), and POST
/people/{id}/merge keeps one record, carries the other's details and
consent history over, and deletes it (people.merged_into; never
restored). Other modules move their data in the same transaction
through contacts.Service.OnMerge hooks (cases.MovePersonCases). See
/docs/decisions/0018. Organisations are in
(/v1/tenants/{tenant_id}/organisations, web /app/contacts/organisations):
name, email, phone, website and notes; people linked with a role
(/people/{id}/organisations) and relationships between people
(/people/{id}/relationships; stored once, symmetric kinds with the
smaller id first, read from either side). Merging moves both; exports
have an Organisations column; the retention purge removes organisations
deleted 90 days ago. See /docs/decisions/0049. Automatic messages are in
(/v1/tenants/{tenant_id}/automatic-messages, web /app/email/automatic):
three switches, all off until an owner or admin turns them on: a welcome
on confirming a signup form, a birthday email from a chosen date field,
and a reminder to the assignee of a case quiet for 14 days. Opted-in
people only, with an unsubscribe link; at most once per occasion
(automatic_sends); sent 9 a.m. to 8 p.m. on the tenant's clock by an
hourly River scan; each send audited as automatic_message.sent. See
/docs/decisions/0051. API keys are in (module apikeys;
/v1/tenants/{tenant_id}/api-keys, web Settings -> API keys): owners and
admins make keys (`writ_` + 32 random bytes, shown once, SHA-256 stored,
found through find_api_key) that act as their maker with the lower of
the key's role and the maker's, in their own workspace only, and only for
operations marked `x-writ-api-key: true` in the spec (others 403,
another workspace 404). A key ends when revoked, expired, or its maker
leaves; audit events made with a key carry api_key_id; `purge retention`
deletes usage counts older than a year. See
/docs/decisions/0056. Outgoing webhooks are in (module webhooks,
package events; /v1/tenants/{tenant_id}/webhooks, web Settings ->
Webhooks): owners and admins add up to 10 https endpoints and choose
events (people, consent, signups, cases); modules publish through
events.Publisher in the change's transaction, and a River job delivers
each, signed as Standard Webhooks (secret sealed with
WEBHOOK_SECRET_KEY), eight attempts over about a day; payloads carry ids
unless the endpoint opts in to personal data; private addresses are
refused when connecting. See /docs/decisions/0059. The public API
reference is GET /v1/openapi.json (public, every environment): package
apispec filters the embedded spec to the operations marked
`x-writ-api-key: true`, what they refer to and the webhook payload. The
API keys page shows the workspace ID; the web app has no developer guide.
See /docs/decisions/0060. Access reports are in: an owner or admin
opens a person's access report (/app/contacts/[id]/access-report), which
POST .../people/{id}/access-report records in the audit log before the
web app gathers the person's details, consent, cases (notes, document
names, filed email), conversations and the mailings they were sent (GET
.../people/{id}/mailings), activities and the tasks about them,
memberships with their terms in the nonprofit pack, and petition
signatures (GET .../people/{id}/petition-signatures) in the petitions
pack, into one page to print or save as a PDF. See
/docs/decisions/0042. Activities are in (module activities;
POST .../people/{id}/activities, PATCH and DELETE .../activities/{id}):
calls, meetings, visits, emails, letters and notes on a person, with a
one-line summary and details (personal data); person.write logs and
changes one's own, activity.manage (owners, admins) any. GET
.../people/{id}/timeline (package timeline, no tables) merges
activities, case milestones, mailings sent, consent changes and linked
conversations, each only for a role that may see it; its cursor is a
source and an id. See /docs/decisions/0054. Tasks are in (module tasks;
/v1/tenants/{tenant_id}/tasks): a title, notes, optionally a person, an
assignee (the caller by default; taken off open tasks when they leave)
and a due day on the tenant's clock; open or done (who and when). One
shared list: person.read sees, person.write changes; filters mine,
assignee, unassigned, person, due=overdue|today. Today adds
my_tasks_overdue and my_tasks_due_today; web /app/tasks and a Tasks card
on the person page. See /docs/decisions/0055. The background worker is in: River in its own
schema `river` (writ_app may DELETE there only), River's migrations run
by cmd/migrate, jobs enqueued with InsertTx in the change's own
transaction (args: tenant, user and ids only, never personal data), and
/api/cmd/worker works them (`make worker`). CSV import is in (module
imports, /v1/tenants/{tenant_id}/imports): upload (text/csv, 5 MB,
10,000 rows, semicolons and Windows-1252 understood), check with a
mapping and preview, commit as a River job written whole or not at all,
and undo; import.manage is owners and admins; a campaign refuses a file
marked as an office export. See /docs/decisions/0019. An audience
exported from Mailchimp is an import too (POST .../imports/mailchimp,
application/octet-stream: Mailchimp's ZIP, 20 MB unpacked, or one of its
CSVs with ?filename=; source mailchimp): its files are joined with a
"Mailchimp status" column and IP addresses, locations and ids dropped;
email consent comes from the file (subscribed opted in at Mailchimp's
confirmation or opt-in time, never without one; unsubscribed opted out;
cleaned suppressed through messaging.SuppressImported; consent source
mailchimp), people already known who unsubscribed are opted out as of
the import, and undo keeps opt-outs and suppressions. Targets address
(a whole address in one cell) and tags (made by name, 200 per import)
work for any import. See /docs/decisions/0092. Exports are in
(module exports, /v1/tenants/{tenant_id}/exports): everyone or one
list, as a CSV file in English or French written by a River job, that
only the person who asked may download, for 24 hours; export.manage is
owners and admins; an office's file starts with the marker campaign
imports refuse; requests and downloads are audited. See
/docs/decisions/0020. Rate limiting is in (Redis through REDIS_URL; off
without it): per address without a token, per user with one, 429
rate_limited, and requests go ahead if Redis is down. Platform admins
lock and unlock accounts (POST /v1/admin/accounts/lock and /unlock)
through the set_account_disabled database function. cmd/purge (as
writ_owner) is the only way rows are deleted for good: `erase` a person
on request, `retention` daily; the database allows it only inside
database.WithPurge. Erasing keeps fingerprints (HMAC-SHA256 under
ERASURE_KEY, with the tenant and kind; the key is never in the database)
of the person's emails and phones in erased_fingerprints. An import
skips any row with a value that matches one and that no live person has
(the check's `erased`), and restoring a deleted record with such a value
is 409 person_erased. The API, worker and `purge erase` refuse to start
without ERASURE_KEY. See /docs/decisions/0021. Mailings are in (module messaging;
/v1/tenants/{tenant_id}/mail-settings and /mailings): a tenant's from
name, reply-to and postal address; drafts in English, French or both to
a list or everyone; sending fixes the audience (has an address, not
opted out, opted in unless require_opt_in is false, not bounced or
complained) and a River job sends at most once per person through
messaging.Sender, which only FileSender (MAIL_DIR) implements until SES.
Unsubscribe is public (GET and POST /v1/unsubscribe?token=, one-click
RFC 8058) through the find_unsubscribe database function, and withdraws
consent to email. messaging.ApplyEvents records what the provider
reports; bounces and complaints suppress the address. Sending needs
MAIL_FROM (503 without it). Owners and admins send; staff write drafts. GET
.../mailings/{id}/audience counts who a draft would go to now, by the
same walk sending uses (eachRecipient over contacts.EachEmailable), in
ten seconds at most; the one total count in the API (decision 0031).
See /docs/decisions/0022. Owners and admins schedule a mailing (POST
.../mailings/{id}/schedule and /unschedule; status scheduled): a River
job checks it again at the time and sends it as whoever scheduled it, or
returns it to draft with schedule_failure; changing it returns it to
draft. See /docs/decisions/0058. A draft may test a second subject
(ab_test: subject B in each of its languages, 10-25% per group, a wait
of 1-24 hours; audiences of 1,000 or more, else 409 audience_too_small):
sending draws groups A and B (mailing_recipients.variant), holds the
rest and makes it `testing`; when the wait ends, the job
mailing.test_decide picks the higher click rate if MAIL_TRACK_CLICKS is
on (a tie goes to A). Otherwise an owner or admin chooses (POST
.../mailings/{id}/winner), or A goes 24 hours later. The rest then get
the winner. The web app sets a test up on the draft and shows each
group's results, with buttons to choose; mail settings carry
clicks_counted (MAIL_TRACK_CLICKS, read by the API too). See
/docs/decisions/0061. Signup forms are in (module forms;
/v1/tenants/{tenant_id}/signup-forms; public GET /v1/signup-form, POST
/v1/signup, GET and POST /v1/signup/confirm): double opt-in, where
confirming adds the person or finds the earliest with that address
without changing them, records consent (signup_form) and adds the form's
tags; form.manage is owners and admins, form.read adds staff. The web
app's public pages (/[locale]/forms/[key], /forms/confirm,
/unsubscribe) call the API from the browser (NEXT_PUBLIC_API_URL); the
API allows only WEB_URL's origin (CORS). See /docs/decisions/0023. A
form is also the landing page: an introduction of up to 8,000
characters, a thank-you message shown on confirming, a picture (PUT and
DELETE .../signup-forms/{form_id}/picture, cleaned like post pictures,
under tenants/<tenant>/forms/<id>.jpg; public GET
/v1/signup-form/picture for open forms) described in each language, and
an embed page /[locale]/forms/[key]/embed, the only form path other
sites may frame. `purge retention` deletes the picture of a form
deleted 90 days ago. See /docs/decisions/0045. The
social inbox is in (module social; /v1/tenants/{tenant_id}/social-accounts
and /social-threads; public GET and POST /v1/webhooks/meta): Facebook
Pages and Instagram accounts connected one tenant at a time, messages
from Meta's signed webhook (META_APP_SECRET, META_VERIFY_TOKEN) routed by
the find_social_account database function, conversations linked to
people by hand, and replies within Meta's 24 hours sent at most once by a
River job through social.Meta, which only StandIn (SOCIAL_DIR)
implements until Writ has a Meta app. Page tokens are sealed with
SOCIAL_TOKEN_KEY. inbox.read and inbox.reply are owners, admins and
staff; social.manage is owners and admins. Conversations carry their
account's name; the list filters by unread, and GET
/v1/tenants/{tenant_id}/inbox-summary counts unread open conversations
for the sidebar badge. See /docs/decisions/0024.
Scheduled posts are in (/v1/tenants/{tenant_id}/social-posts): posts to
a connected Facebook Page (Instagram needs pictures, not yet), written
as drafts and submitted (post.write: owners, admins, staff), approved or
sent back with a note (post.approve: owners, admins), and published at
their time by a River job named by its approval, at most once, through
social.Meta's Publish. Any change returns a post to draft. A post
sent back carries who and when (sent_back_by, sent_back_at), and
order=scheduled lists the next to go out first. See
/docs/decisions/0025. Auto-replies are in (GET and PUT
/v1/tenants/{tenant_id}/social-accounts/{account_id}/auto-replies,
table social_auto_replies, web /app/replies): per account, an instant
reply when someone first writes and an away message outside office
hours (weekdays and times on the tenant's clock, tenants.LocationOf),
each in English, French or both and sent together; at most one a day
per conversation, through the reply job, leaving it unread; messages
carry auto_reply. inbox.read sees them, social.manage changes them. See
/docs/decisions/0041. Pictures for posts are in (POST
/v1/tenants/{tenant_id}/social-media, table social_media): JPEG or PNG
by their bytes, at most 8 MB and 25 megapixels, kept as a fresh JPEG
without EXIF or GPS under tenants/<tenant>/media/<id>.jpg; a post has up
to ten, each with alternative text. Instagram posts need one (4:5 to
1.91:1) and publish in two steps, the container kept on the post
(container_id) and published at most once; Meta fetches pictures from
half-hour presigned links the worker signs. Pictures on no post for a
day go in `purge retention`. See /docs/decisions/0034.
Documents on cases are in (/v1/tenants/{tenant_id}/cases/{case_id}/documents):
PDF, JPEG, PNG or HEIC by their bytes, at most 5 MB, kept as sent under
tenants/<tenant>/cases/<case>/<id>.<ext>; staff add and open them
(case.write, case.read), owners and admins delete (case.delete). None
opens until GuardDuty's malware scan says clean (EventBridge -> SQS ->
worker, SCAN_RESULTS_QUEUE_URL, package files/scan; a bucket policy also
refuses untagged documents); an infected file is deleted at once. With
files in a folder they are `unscanned`. The purge removes documents
deleted 90 days ago and those of cases closed two years ago. See
/docs/decisions/0036.
Email forwarded to cases is in (/v1/tenants/{tenant_id}/case-mailbox,
/case-emails; package mailin): each tenant has a secret address at
INBOUND_DOMAIN (find_case_mailbox finds its tenant); only a member with
case.write forwarding from their verified address, with DMARC passed,
is accepted. `[Case #N]` or `[Dossier no N]` in the subject files it,
otherwise it waits to be filed by hand; attachments that are documents
become the case's. SES receiving -> S3 -> SNS -> SQS -> worker
(INBOUND_QUEUE_URL, INBOUND_TOPIC_ARN, INBOUND_BUCKET), or INBOUND_DIR (a
folder of .eml files) in development. Unfiled email is purged after 30
days. See /docs/decisions/0037.
The web app works in the user's real workspaces
(cookie writ-workspace, checked on every request; requireWorkspace in
/web/src/lib/workspace/server.ts), shows only the sections their role
can use (/web/src/lib/workspace/roles.ts, pinned to permissions.go by a
test), and has the Team page (Settings), the invite page
(/[locale]/invite#token) and the contacts screens (/app/contacts: list
with saved lists, tag and language filters and search through a server
action; person page with consent, household, cases and duplicates; add
and edit forms; import as steps at /app/contacts/import/[id]; exports
at /app/contacts/export, downloaded through the route
/[locale]/app/contacts/export/[id]/file so the token stays on the
server), and the casework screens (/app/casework: list filtered by
status, topic, assignee and needing attention in the URL; case page
with details, notes and history; opening a case from a person or by
search; topics for owners and admins), and the overview (/app: Today's
tasks worded and linked to the cases they count, the week's cases
opened and closed against the week before, unread in the inbox, the
next scheduled posts, and saved lists; the public /[locale]/preview is
the same overview with fictional data), and Settings (time zone, team,
and for owners and admins custom fields, tags and case topics; decision
0038). The upload goes through a
server action, so next.config.ts raises serverActions.bodySizeLimit to 9 MB (pictures for posts too). Screens are server components; changes are
server actions that return error codes, worded from App.errors; shared
building blocks are in /web/src/components/app. See
/docs/decisions/0026. Every section in the sidebar now has a real page
(Email, Signup forms, Volunteers, Inbox, Auto-replies and Posts too); a test fails if a section has no page. Meta
login is configured in the web app (META_APP_ID, or META_STAND_IN for
testing). See /docs/decisions/0027, which also lists the API gaps found.
Lists are made and changed under Contacts (/app/contacts/lists). Setting a
list's assignees needs its assignees_version (409 when stale), and a
member who leaves or is removed is taken off every list
(tenants.Service.OnMemberRemoved hooks, contacts.UnassignMember). A 503
with error code provider_not_configured means this server is not set up
for email or Meta; the web app does not retry it.
Every tenant has a time_zone (one of Canada's eight; chosen on POST
/v1/tenants, America/Toronto without one; owners and admins change it in
Settings): "today" and "overdue" for cases
are on its clock (tenants.Tenant.Today, passed to the cases queries), and
the web app shows and schedules times in it (the app layout's
NextIntlClientProvider; server pages pass ws.current.timeZone), and so
do the dates in Writ's emails (invitation expiry). Writ's own emails for
a workspace (invitations, reminders, notices) are in its default_locale
alone, English unless an owner or admin chooses French in Settings ->
Email language (tenants.LocaleOf; decision 0093); mailings keep their
own languages. Exported files hold no
times. Platform admins create workspaces in the web app (the app's home
when they have none, and Settings). See /docs/decisions/0030.
Amazon SES is in (package messaging/ses, worker only): with MAIL_FROM,
the worker sends through SES v2 in ca-central-1 when
SES_CONFIGURATION_SET is set, or writes files with MAIL_DIR (exactly one
of the two); credentials from the AWS chain; bounces and complaints come
SES -> SNS -> SQS (SES_EVENTS_TOPIC_ARN, SES_EVENTS_QUEUE_URL), each SNS
signature and topic checked. See /docs/decisions/0028. Opens are never
counted; clicks only with MAIL_TRACK_CLICKS (Terraform mail.track_clicks,
off by default), otherwise every link is marked ses:no-track, and the
unsubscribe link always is. See /docs/decisions/0044. Mail templates are in
(/v1/tenants/{tenant_id}/mail-templates, table mail_templates): a name
and English and/or French text; POST .../mailings with template_id
copies the text into a new draft, and POST .../mail-templates with
mailing_id saves a mailing's text; nothing links them afterwards.
mailing.write (owners, admins, staff) does everything; at most 100 per
tenant. Web: /app/email/templates. See /docs/decisions/0050. A draft
takes one picture (PUT, GET, DELETE .../mailings/{id}/picture), cleaned
like post pictures, fitted to 1200x1600, kept under
tenants/<tenant>/mailings/<id>.jpg, described in each language
(picture_alt), and sent inside each email (cid:), never linked. The
results panel words what the provider reported. See
/docs/decisions/0052. Import and export files are in S3 (package
files; FILES_BUCKET, or FILES_DIR in development, which `make` defaults
to ./.files): keys tenants/<tenant>/imports|exports/<id>.csv, checked
by the database (file_key); the API writes uploads, the worker writes
exports, and downloads are a 303 to a five-minute presigned link (the
folder store sends the file instead); the database forgets a file
before the store deletes it. See /docs/decisions/0032. The Graph API
client is in (social.Graph): META_APP_ID turns it on in the API and the
worker and must equal the web app's; it also needs META_APP_SECRET,
META_VERIFY_TOKEN and SOCIAL_TOKEN_KEY (META_GRAPH_VERSION defaults to
v27.0); SOCIAL_DIR still runs the stand-in, and half a setup stops
start-up. Terraform passes them when its `meta` is set (and
WEBHOOK_SECRET_KEY with `webhooks_enabled`), as empty secrets a person
fills first (runbooks/staging.md, "Turning on Meta and webhooks"). An account whose token Meta refuses gets needs_reconnect_since
(set by the workers, cleared by connecting again or disconnecting), and
the inbox and posts pages say which accounts need connecting again. A Page can be connected without Instagram (`facebook_only`; META_INSTAGRAM=false, Terraform's meta.instagram, offers nothing else): see /docs/decisions/0099. The web app's META_SCOPES must equal the client's permissions
(a test pins it). See /docs/decisions/0029. Staging runs against Writ's
real Meta app (Development mode, 2026-12-19): connecting a Page, the
history import, replies and posts passed; live webhooks need the app
Live (runbooks/meta-facebook-test.md). Business Verification and App
Review are in /docs/before-launch.md.
Payments are in (module payments; /v1/tenants/{tenant_id}/payment-account
and /payments; public POST /v1/payment/preview, /checkout and /finish;
web /app/payments, /app/settings/payments and the public /[locale]/pay):
each workspace connects its own Helcim account (owners only,
payment.manage) by pasting an API token, which the API checks with
Helcim and seals (PAYMENTS_TOKEN_KEY; only its last four characters
shown), and owners, admins and staff make 24-hour links to
/<language>/pay#<token> (an HMAC, never stored), once or monthly,
optionally for a person (payment.request). The pay page opens
HelcimPay.js; the API reads each transaction back from Helcim before
recording it (table payment_checkouts, one Helcim invoice number per
attempt), and the job payments.check finds payments whose payer closed
the tab. A monthly link charges the first month and keeps the card on
a Helcim customer; payments.subscribe starts a subscription from next
month on the workspace's own plan (payment_accounts.plan_id, made
once), the hourly payments.renewals records each month Helcim takes as
a payment of its own and reads back cancellations made in Helcim, and
the team stops them (POST .../payments/{id}/stop, or cancelling the
membership; job payments.stop). Refunds happen in Helcim. The `payments` pack: advocacy,
charity and business only. PAYMENTS_TOKEN_KEY with WEB_URL, or
PAYMENTS_DIR too for the stand-in; off in deployed environments until
#123 (before-launch.md). Stripe is gone (decision 0090): the API
refuses to start with a STRIPE_* setting. See /docs/decisions/0057,
0088, 0089 and 0090, and runbooks/helcim.md.
Memberships are in (module memberships, nonprofit pack;
/v1/tenants/{tenant_id}/membership-types and /memberships; tables
membership_types, person_memberships, membership_terms and
membership_cancellations (every cancellation, kept for the timeline),
as `memberships` is the team's): types with a term of 1-24 months or for
life and an optional price; one live membership per person and type;
status (pending, active, ending, lapsed, cancelled) worked out on the
tenant's clock, never stored (a one-month type is never ending). A
type's term is fixed once it has members; API keys only read. Terms are recorded by hand or added when a
payment link asked for the membership is paid (payments' purpose
columns and the Service.WhenPaid hook, at most one term per payment).
membership.read and .write are owners, admins and staff; .manage
(types, deleting) owners and admins. The membership_ending switch
reminds members 30 days before and on the last day; Today counts
memberships_ending and memberships_lapsed; webhooks
membership.started, .renewed and .cancelled. Memberships show on the
person's timeline (source memberships; every cancellation, even one a
renewal took back) and as an export column; web
/app/memberships (list, new, [id], types) and a card on the person
page. See /docs/decisions/0062.
Volunteer shifts are in (module shifts, nonprofit pack;
/v1/tenants/{tenant_id}/volunteer-skills, /shifts, /volunteer-hours and
/people/{id}/volunteering; tables volunteer_skills, volunteer_profiles,
shifts, shift_signups, volunteer_hours): skills, shifts (titles in each
language, place, times up to 24 hours, spots, skills wanted, public or
not), places that staff sign people up for (once each; 409 shift_full)
and mark attended (which logs the shift's hours) or no-show, hours
logged by hand, and each person's skills and availability. A public
shift's page (public GET /v1/volunteer-shift, POST
/v1/volunteer-shift/signup, GET and POST /v1/volunteer-shift/confirm;
find_volunteer_shift and find_shift_signup) holds a place for 24 hours
and emails a link (job shift.link); confirming finds or adds the person
and records consent (source volunteer_shift) only if they ticked
keep_informed (contacts.Signup.WithoutConsent). Tokens in emailed links
(signup forms, shifts, unsubscribe) come from package linktoken. shift.read and .write are owners,
admins and staff; .manage (skills, deleting shifts) owners and admins.
Merging keeps the place further along; erase and retention purge places
and hours (holds that ran out, shifts deleted 90 days ago). Web:
/app/shifts (list, new, [id] with places, skills), a Volunteering card
on the person page with /app/contacts/[id]/volunteer-hours, and the public /[locale]/volunteer/[key] and
/volunteer/confirm pages (not framed). See /docs/decisions/0063.
Petitions are in (module petitions, pack petitions: campaign,
advocacy and charity; /v1/tenants/{tenant_id}/petitions; public GET
/v1/petition, POST /v1/petition/sign, GET and POST
/v1/petition/confirm; find_petition and find_petition_signature):
titles and statements in each language, addressed to, an optional
goal, a shown or hidden count, an optional postal code and comment,
tags, a closing time; draft, open (needs mail settings) or closed; the
text is fixed once anyone signed. Signing is double opt-in (job
petition.link, pending for 7 days); confirming finds or adds the person
and records consent (source petition) only with keep_informed; a second
signature is a duplicate. petition.read and .write are owners, admins
and staff; .manage (open, close, delete, remove a signature, print the
sheet) owners and admins. Webhook petition.signed, timeline source
petitions; merge, erase and retention purge signatures. Web:
/app/petitions (list, new, [id], [id]/sheet: the signature sheet,
recorded in the audit log before it is read), the public
/[locale]/petitions/[key], its framable .../embed, and
/petitions/confirm. See /docs/decisions/0068.
Breach records are in (module breaches, every kind of workspace;
/v1/tenants/{tenant_id}/breaches; tables breaches and breach_events,
kept: no DELETE, no deleted_at, history append-only): anyone on the
team reports a possible breach (breach.report; job
breach.reported_notice emails the owners a link, nothing more), and
owners only (breach.manage) work it in five steps under Settings: what
happened, who is affected (the export that leaked), the assessment of a
real risk of significant harm (Writ suggests, the owner decides),
notifying (commissioner suggested from the province; a notice drafted
in both languages, to copy or start a mailing draft) and closing (409
breach_incomplete until recorded; a closed breach is 409
breach_closed). Works in a read-only workspace; printable report per
breach and a register. Not legal advice until a lawyer reviews it. See
/docs/decisions/0070.
Own mailboxes are in (module mailboxes; GET, PUT and DELETE
/v1/tenants/{tenant_id}/mailbox; web Settings -> Your email): an owner,
admin or staff member (mailbox.manage_own) connects their own mailbox
by SMTP (465 or 587, TLS with the certificate checked, public addresses
only, checked again as dialled), tested by a test email before it is
saved; the password is sealed under MAILBOX_SECRET_KEY (503
provider_not_configured without it). Invitations go from the inviter's
mailbox, at most 200 a day on the tenant's clock, else from Writ; a
refused password marks it needs_reconnect and emails its owner. Nothing
is sent from one while the workspace is read-only; leaving the
workspace or disconnecting blanks the password, and `purge retention`
removes the row 30 days later. Terraform's own_mailboxes_enabled.
One-to-one email is in (POST and GET .../people/{id}/emails, table
mailbox_emails, job mailbox.email; "Write an email" on the person and
case pages): to one of the person's addresses, only from the writer's
working mailbox (409 mailbox_required or mailbox_needs_reconnect; never
from Writ's address), waiting for the next day past the 200, sent at
most once (status sending first), then an email activity on the
timeline, an email_sent case event and email.sent audited in one
transaction. See /docs/decisions/0086.
Sending domains are in (GET, POST, PATCH and DELETE
/v1/tenants/{tenant_id}/sending-domain, table sending_domains, web
/app/email/sending-domain): owners and admins (mail_settings.manage)
add one domain and the part before the @; the worker makes an SES
identity tagged writ-environment and writ-workspace (Easy DKIM RSA
2048, MAIL FROM bounce.<domain>, the configuration set), checks it
every 15 minutes while pending or broken and every 6 hours once
verified (sending_domains_due), and deletes it when removed or after
72 hours unverified. Once DKIM is verified, mailings, automatic emails
to people and confirmations go from it (Settings.SendFrom); Writ's own
notices never do. A domain is in one workspace at a time (409
domain_unavailable, never saying why; a failed claim holds nothing);
Writ's own domains are refused; owners and admins are emailed once when
a verified domain breaks. Off unless SENDING_DOMAINS (Terraform
mail.workspace_domains, which also grants the tag-scoped SES
permissions). See /docs/decisions/0091.
Events are in (package gatherings, every kind of workspace;
/v1/tenants/{tenant_id}/events; public GET /v1/event, POST
/v1/event/rsvp, GET and POST /v1/event/confirm; find_event and
find_event_rsvp; tables events and event_rsvps): titles and
descriptions in each language, a place and/or an https online link
(only ever in emails to those going), up to 7 days long, optional
places with a waitlist that fills a freed place at once (job
event.notice emails them; 409 event_full for the team unless
waitlisting), a public page that needs mail settings, cancelling with
an optional email, and check-in once it starts. Answers from the page
are double opt-in (job event.link, pending for 7 days, holding no
place); confirming finds or adds the person and records consent
(source event) only with keep_informed. An hourly scan
(event.reminder_scan, event.reminders) reminds those going within 24
hours, once, except in a read-only workspace. These emails ignore
opt-out but not bounces or complaints. event.read and .write are
owners, admins and staff; .manage (delete) owners and admins. Timeline
source events, merge keeps the answer further along, erase and
retention purge answers. Web: /app/events (list, new, [id],
[id]/check-in), an Events card on the person page, the access report,
and the public /[locale]/events/[key], its framable .../embed and
/events/confirm. See /docs/decisions/0071.
Riding maps, part 1, are in (module geo, every kind of workspace;
decision 0075): Writ places households itself, in PostgreSQL with
PostGIS, against open data an operator loads with /api/cmd/geodata
(runbooks/geodata.md: Statistics Canada's addresses and postal areas,
OpenStreetMap, Elections Canada's ridings); no address leaves Writ. The
extension is in schema postgis (functions written postgis.ST_...),
created by the role script, never a migration; local and test databases
use our own image, api/db/postgres/Dockerfile (dbtest builds it).
Reference tables (geo_addresses, geo_postal_areas, district_sets,
electoral_districts, geo_data_sets) have no tenant: writ_app reads,
writ_owner writes. Tenant tables household_points (accuracy address,
street, postal_area or none; coordinates never returned),
household_districts, place_scans and tenant_ridings. Job geo.scan
(every ten minutes, through live_tenants) queues geo.place per tenant,
which places households changed since its last scan, or all after new
reference data, behind geo.Geocoder (Pelias can replace geo.PostGIS).
GET .../households/{id}/place, .../district-sets and
.../district-sets/{id}/districts (person.read); GET, PUT and DELETE
.../riding (read by everyone, changed with tenant.update, audited);
list filter district_id (through households_in_district); exports get a
Riding column once boundaries exist. Web: Settings -> Riding, the
riding on the person page's household card, a riding in the list form.
The map is part 2 (map.read: owners, admins, staff; section map): POST
.../map/cells counts households and people per square of about 64
pixels (households with names from zoom 16; postal-area places left
out; people layer takes the list filter, cases layer status, topic,
assignee), GET .../districts/{id}/shape and
.../district-sets/{id}/district-at. The basemap is one PMTiles file
(OpenStreetMap, Protomaps' schema) read by package maptiles from S3
(MAP_TILES_BUCKET, Terraform map_tiles_enabled) or MAP_TILES_FILE, and
served by the public GET /v1/map-tiles/{z}/{x}/{y} (own rate limit).
Web /app/map with MapLibre; glyphs in web/public/map/fonts, so the
browser asks no third party.
The free trial is in: every tenant has billing_status (comped or trial)
and trial_ends_at. With TENANT_TRIALS (off until billing), new tenants
get 14 days, except campaigns; otherwise, and for every tenant made
before, comped. Only platform admins change it (POST
/v1/admin/workspace-billing, through the set_tenant_billing database
function, audited in the tenant; a trigger refuses the API role). Once a
trial ends the tenant is read-only: TenantContext answers 403
workspace_read_only to anything but GET and readOnlyAllowed
(/api/internal/httpserver/readonly.go: searches, exports, access
reports, taking access away), invitations cannot be accepted, scheduled
mailings and posts fail with read_only, and automatic emails and
auto-replies stop; a new job that sends or publishes for the team must
check tenants.ReadOnlyNow. Public pages keep working. An hourly job
(messaging.TrialScanWorker, through tenants_on_trial) emails owners 7
and 2 days before and at the end, as automatic sends of kind trial.
Web: days left on Today, a banner in the app layout in the last week or
once read-only, and a Plan section in Settings. See
/docs/decisions/0064.
Paying for Writ is in (module billing, apart from payments;
/v1/tenants/{tenant_id}/billing, /billing/checkout, /billing/card,
/billing/checkouts/{id}/finish, /billing/plan and /billing/cancel;
public POST /v1/webhooks/billing; web /app/settings/billing): Helcim
on Writ's own account (BILLING_HELCIM_TOKEN, or BILLING_DIR for the
stand-in; BILLING_PLANS names the monthly and yearly payment plans'
ids; BILLING_WEBHOOK_VERIFIER optional). Owners only (billing.manage)
subscribe: Writ makes a Helcim customer with the workspace's name only,
HelcimPay.js checks the card in an iframe ($0 verify; table
billing_checkouts, 60 minutes), and the API reads the transaction back
from Helcim before starting a subscription (from the day after a
trial ends, or today). Writ's page changes the card (retrying a failed
payment), switches plan and cancels (the workspace stays on for the
time paid); all work in a read-only workspace. Helcim sends no
subscription events, so an hourly job (billing.sync) reads every
subscription back, and the cardTransaction webhook queues one
customer's check (billing.transaction); they set billing_status
active, past_due (14 days' grace, tenants.grace_ends_at, then
read-only) or ended (read-only) through set_tenant_subscription, which
never touches a comped workspace; ending before a trial's end returns
the workspace to its trial. Helcim's tax table adds tax; Writ
calculates none. The API checks the plans are CAD and match their
names at start-up. Off in deployed environments until #123. See
/docs/decisions/0065 and 0087, and /docs/runbooks/helcim.md.
Setting up a workspace is in (package starter; POST
/v1/workspace-setup/preview; `setup` on POST /v1/tenants; web
/app/new-workspace): GET /v1/me's can_create_workspace (platform admins,
or anyone with TENANT_SELF_SERVE) decides who may. The kind, level of
government (offices and campaigns) and province, languages, goals and
team are asked one per screen; the starter table (pinned by a test)
turns goals into sections and starter items (tags, case topics, a closed
signup form, mail templates), each made by its own module's ...Tx
function in the creation transaction through tenants.SetupApplier and
audited as tenant.setup_applied. tenants.sections (null for every one)
hides sidebar sections and their checklist items, never access; owners
and admins change it in Settings -> Sections. Platform admins keep the
short form. The starter content is a placeholder until the pilot office
reviews it. See /docs/decisions/0066.
Sign-up safeguards are in: outside platform admins, a person creates at
most 3 workspaces a day (table workspace_creations, user-scoped and
append-only; 429 workspace_limit), needs a verified email (403
email_not_verified; a profile without one is refreshed after 5
minutes), only their first gets a trial (later
ones start with it over, never comped), and campaigns are not
self-service (GET /v1/me's workspace_kinds). During a trial a workspace
sends at most 200 mailing emails a day on its clock (the send job sets
held_until and snoozes), and its first mailing to more than 500 people
is in_review until a platform admin approves or refuses it (GET
/v1/admin/mailing-reviews, POST .../approve and .../refuse; web
/app/admin/reviews; through the
mailings_in_review and review_mailing database functions; audited in the
workspace; the sender is emailed); after one approval
(mail_settings.large_send_approved_at) nothing waits. The web app's
ABUSE_EMAIL (build time) shows a report address on the contact and legal pages and the footer. Sign-up
stays closed until before-launch.md's steps are done. See
/docs/decisions/0067.
The admin panel is in, phase 1 of 5 (decision 0076; web /app/admin,
"Admin panel" in the workspace menu, for platform admins): GET
/v1/admin/overview (counts of workspaces, accounts, mailings in review
and jobs that failed today) and GET /v1/admin/activity (package
platform, no tables), with mailing reviews as a tab. Platform admins'
actions (locking accounts, workspace billing, mailing reviews) are
recorded through package adminlog in platform_audit_log, which is
platform-scoped (only platform admins read it, and only as themselves
do they write it), append-only and never purged. Cross-workspace reads
go through SECURITY DEFINER functions that check is_platform_admin()
and turn app.platform_scan on. The panel never shows what is inside a
workspace. Phase 2 is in (decision 0077): a Workspaces tab
(/app/admin/workspaces; GET /v1/admin/workspaces, filters q, kind,
billing_status, suspended) and a page per workspace (facts, owners,
members by role, people and mailings as counts only), and suspending
one (POST /v1/admin/workspaces/{workspace_id}/suspend and /unsuspend,
with a reason and the state from /v1/me/sign-in-methods/confirm;
tenants.suspended_at, set only by set_tenant_suspended): a suspended
workspace is read-only whatever it pays (Billing.ReadOnly), changes get
403 workspace_suspended, its owners are emailed (job
workspace.suspension_notice) without the reason, which stays in
platform_audit_log. Phase 3 is in (decision 0078): an Accounts tab
(/app/admin/accounts; GET /v1/admin/accounts with filters, POST
/v1/admin/accounts/search with the text in the body) and a page per
account (its workspaces and roles, its security events' types and
times); locking and unlocking by id and closing (POST
/v1/admin/accounts/{account_id}/lock, /unlock, /close, each with a
reason and the confirmation state): closing takes the account off every
workspace (409 last_owner while the only owner), deactivates and scrubs
it at Zitadel (which the login client cannot delete), then close_account
blanks its name, address and picture and sets users.closed_at; an
access report (POST .../access-report, /app/admin/accounts/[id]/report)
recorded in platform_audit_log before it is read. Phase 4 is in
(decision 0079): a System tab (/app/admin/system; GET /v1/admin/system:
database, Redis and worker checks, each provider's mode as a word, job
counts by state and kind, email bounce and complaint counts over 7 and
30 days with the five workspaces nearest SES's limits, and the purge's
runs, overdue after 36 hours) and a Background jobs tab
(/app/admin/jobs; GET /v1/admin/jobs; POST .../jobs/{job_id}/retry and
/cancel through River's client, no confirmation, recorded as
job.retried and job.cancelled with target_type job and the id in
metadata). Never a job's arguments or errors. The worker records its
modes at start-up (worker_modes, record_worker_modes); cmd/purge records
each retention run in purge_runs (written only inside WithPurge, never
deleted). Phase 5 is in (decision 0080): Writ's own error tracking
beside Sentry (package errtrack; tables error_groups and error_events,
platform-scoped, written only through record_error, occurrences purged
after 90 days by `purge retention`). The API and worker report through
errtrack.Store (an errreport.Reporter with a bounded queue that drops
when full); the web app's server sends from onRequestError
(/web/src/lib/errors/report.ts) to POST /v1/error-reports with
Writ-Error-Report-Key (ERROR_REPORT_KEY, 32 characters or more; 404
without it; Terraform error_reports_enabled). Only what errreport keeps
for Sentry: type, safe summary, stack, route or job kind, status,
request id, workspace and account ids; never messages. Grouped by
fingerprint, at most 100 occurrences a group an hour. An Errors tab
(/app/admin/errors; GET /v1/admin/errors and /{error_id}; POST
.../resolve, /ignore, /reopen, recorded as error.resolved and so on);
the overview counts new and open errors. Every 15 minutes the worker
(with MAIL_FROM) emails platform admins one list of errors new or back
since resolved (job errtrack.alert, through take_error_alerts, which
marks them told; ignored errors never). Browser errors stay
Sentry-only.
Invitations to Writ are in (decision 0105; admin panel -> Invitations;
/v1/admin/invitations; table workspace_invitations): while sign-up is
closed a platform admin invites an address, the worker emails a link
(job workspace_invitation.email, page /join#token, 14 days), and that
address may create an account and one workspace, never a campaign.
Error reporting is in (package errreport; Sentry's SDKs behind
errreport.Reporter in Go and /web/src/lib/sentry): panics, the errors
behind 500s, jobs' final failures and the web app's server and browser
errors go to a Sentry-compatible tracker with SENTRY_DSN (web browser:
NEXT_PUBLIC_SENTRY_DSN at build time); without it nothing is sent.
Exception messages, request data and user details never leave (a
scrubber runs as beforeSend on every event). Terraform's sentry_enabled
is off: the host is not chosen (sentry.io has no Canadian region). See
/docs/decisions/0040. On the public website, browser error reports wait
for "Accept all" in the cookie box (cookie writ-cookie-choice, 180 days;
"Cookie settings" in the footer; not on /app, /preview or embeds); see
/docs/decisions/0072.
The AI groundwork is in (module assist; GET and PUT
/v1/tenants/{tenant_id}/assistants, GET .../suggestions, POST
.../suggestions/{id}/dismiss; web Settings -> AI assistants): tables
assist_settings, assist_suggestions and assist_usage; every assistant
off until an owner or admin turns it on (assist.manage; 409
assistant_unavailable until built: none is yet), suggestions that a
person approves (assist.Approve, in the owning module's transaction)
or dismisses, seen with the permissions of what they are about.
assist.Model is the one interface: bedrock.Model (Claude through
Bedrock's ca. inference profiles, Haiku 5.5 fast and Sonnet 5.5
strong; ASSIST_MODEL=bedrock) or StandIn (ASSIST_DIR). Only the worker
calls it, in River jobs; assist.Agent runs the tool loop (8 steps,
outside text through assist.Untrusted) and assist.Metered keeps each
workspace to ASSIST_MONTHLY_TOKENS a month. Terraform assist_enabled is
off. See /docs/decisions/0094. ASSIST_MODEL=bedrock-nova (ENVIRONMENT=local
only) tries them on Amazon Nova Lite with made-up data; a tool marked
`Final` ends a run when it succeeds; see /docs/decisions/0100. The compliance check is the first assistant
(POST .../mailings/{id}/compliance-check, mailing.write, 409
assistant_off when off; job assist.compliance_check): Writ's own rules
(one language, picture descriptions, opt-in) plus one Sonnet call for
English and French that disagree, partisan wording in an office and hard
reading; the answer is checked before it is kept, and the result is a
suggestion shown on the draft (outcome checked, over_allowance or
failed). It never blocks a send. See /docs/decisions/0095. The intake assistant is in (the first agent; Built): with it on,
each forwarded email waiting to be filed queues `assist.intake`
(cases.Receiver.OnUnfiled, set by the worker), or anyone with case.write
asks (POST .../case-emails/{id}/intake). As the member who forwarded it,
Sonnet 5.5 calls find_people, person_cases, case_topics and propose (at
most 8 steps); Writ refuses a proposal naming anything its tools did not
show. POST .../suggestions/{id}/approve adds the person and opens the
case if new and files the email, each through its module as the
approver; a refused step keeps what was made and the suggestion waits
again. The reply is drafted, never sent. Intake proposals are purged
after 30 days. See /docs/decisions/0096. The weekly briefing is in: an hourly
scan (assistants_on database function) queues `assist.briefing` for
workspaces with it on whose clock reads Monday 7 a.m., or owners and
admins write one now (POST .../briefing); Writ counts the week through
cases.WeekTx and Haiku 5.5 adds a headline, themes and solved cases from
the week's case summaries, without names. Owners and admins edit and
approve it (Settings -> AI assistants -> Weekly briefing; approve with
headline, themes, solved), which queues `assist.briefing_send` to email
each owner once (automatic send kind briefing). See
/docs/decisions/0097. The case agent is in (part A): staff start, pause or
stop it on a case (GET and PUT .../cases/{case_id}/agent, table
case_agents) while it is on; River job `assist.case_agent` runs on
starting, after each approval, when the case changes
(cases.Service.WithChangeHook, the receiver's OnFiled) and on the day it
chose to wait until, and proposes one step at a time (Sonnet 5.5):
email the person, write to or remind an agency from the workspace's list
(table agencies, /agencies, kept by owners and admins under Settings;
only with consent to act), record a reply, close the case, or wait.
Each step is approved by a person (edits subject, text, note); emails go
from the approver's own mailbox, at most three a case a week, five steps
a day. See /docs/decisions/0098. It also
proposes recording consent to act (`record_consent`) from the
constituent's own words in a filed email, and the web app asks for a last
look at an email's dates and amounts before it goes. See
/docs/decisions/0101. Ask Writ is in (POST and GET
/v1/tenants/{tenant_id}/ask, .../{conversation_id}/messages; case.read;
web /app/ask; tables ask_conversations and ask_messages, private to who
asked, kept 30 days): job `assist.ask` answers questions about people,
cases and tasks with tools that only read, as the member; Writ counts,
and refuses records and numbers no tool gave. See /docs/decisions/0102.
Asked to, it prepares tasks, case notes and saved lists (propose_plan,
offered only when the question asks for them; table ask_plan_items):
POST .../messages/{message_id}/approve does the items sent, as edited,
each once, in its module's transaction, as the approver, within 7 days.
The trial on a real model is internal/e2e/ask_trial_test.go. See
/docs/decisions/0103. It prepares emails too, one a person in their
language, at most 25: Writ fills in names and case numbers, leaves out who
opted out, bounced or has no address (item status `left_out`), and
approving queues them from the approver's own mailbox (409
mailbox_required without one); the web app shows their dates and amounts
first. Never to an agency. See /docs/decisions/0104.

## Stack
- API: Go, chi, pgx, sqlc, goose, River (jobs), go-playground/validator, slog
- Database: PostgreSQL with row-level security and PostGIS (pg_trgm later)
- Cache and rate limiting: Redis
- Web: Next.js App Router, TypeScript strict, Tailwind, shadcn/ui,
  TanStack Query, TanStack Table, React Hook Form, Zod, next-intl
- API contract: OpenAPI 3 in /openapi/openapi.yaml; oapi-codegen for Go,
  openapi-typescript for web
- Auth: Zitadel (OIDC), MFA required
- Files: S3 in ca-central-1, uploads through the API, five-minute
  presigned downloads (no CloudFront: decision 0032)
- Email: Amazon SES
- Infra: AWS ca-central-1, ECS Fargate, RDS, Terraform, GitHub Actions
- Observability: OpenTelemetry, Sentry
- Not yet in use (do not add without being asked): ClickHouse, Temporal,
  Typesense, Kafka, microservices

## Repository layout
- /api — Go. /api/cmd/server, /api/cmd/worker, /api/internal/<module>
- /web — Next.js
- /openapi — API spec
- /infra — Terraform
- /docs — decisions and notes

## Architecture rules
- Modular monolith. Modules: auth, tenants, audit, contacts, cases,
  imports, messaging, social, activities, tasks, memberships, shifts,
  petitions, breaches, events (package gatherings), geo, adminlog,
  assist (more later).
- Each module owns its tables. A module never queries another module's
  tables; it calls that module's Go interface.
- All business logic lives in Go. Next.js only renders and calls the API.
- API is versioned under /v1. Change the OpenAPI spec first, run
  `make generate`, then implement.
- List endpoints use cursor pagination and support filtering.
- Slow or external work (email, imports, webhooks) runs as River jobs,
  enqueued in the same transaction as the data change.
- External providers (SES, Meta, etc.) sit behind our own Go interfaces.

## Data rules
- Every tenant-scoped table has tenant_id NOT NULL, row-level security
  enabled and forced, and a policy using current_setting('app.tenant_id').
- Tables that belong to a user rather than a tenant (users,
  security_events) are under forced row-level security keyed on
  current_setting('app.user_id').
- All tenant queries run through the tenant transaction helper, which sets
  app.tenant_id with SET LOCAL. Never query tenant tables outside it.
- Inside a tenant, memberships and invitations also show the caller's
  own rows from every other tenant (memberships_own_select,
  invitations_invitee_select). Queries about a tenant's team or its
  invitations filter by current_tenant_id() themselves. See
  /docs/decisions/0009 and 0010.
- The application database role has no superuser or BYPASSRLS rights.
- Every table has created_at and updated_at. No hard deletes: use deleted_at.
- Primary keys are UUIDs.
- audit_log is append-only. Record an audit event, in the same transaction,
  for every sensitive action: logins, exports, role changes, deletions,
  imports, sends.
- Track consent and opt-out per contact per channel.
- Office and campaign data never mix. Any feature that moves people,
  cases or lists between tenants (copy, sync, export then import) refuses
  an office tenant as the source and a campaign tenant as the
  destination. A tenant's kind never changes. See /docs/decisions/0008.

## Security rules
- Never log personal data (names, emails, phones, addresses, notes).
- Never commit secrets. Secrets come from environment variables locally and
  AWS Secrets Manager in deployed environments.
- Every endpoint requires auth and a permission check unless explicitly
  public. Return 404, not 403, for tenants the user does not belong to.
- Only owner and admin roles may export data.
- Validate all input. Use sqlc parameterised queries only; no string-built SQL.
- Uploaded files: verify real type, enforce size limits, store under a
  tenant-prefixed key, never serve from a public bucket.
- Use only fictional data in seeds, tests, and examples.

## Canadian requirements
- English and French for every user-facing string, email template, and
  error message, via next-intl. A test fails if a key is missing in fr.
- All data stays in AWS ca-central-1. One exception: the AI assistants'
  calls to Claude go through Bedrock's ca. profiles, which also use
  ca-west-1 (Calgary); nothing is stored there (decision 0094).
- Design for: consent records, data retention and deletion, breach
  notification, and no sale of personal data (voter data included).
- Stay non-partisan in naming, copy, examples, and colours.

## Working conventions
- Every change includes tests. Lint and tests must pass before finishing.
- Every new tenant-scoped table needs a test proving cross-tenant reads
  and writes fail.
- Small, focused changes. Do not refactor unrelated code.
- Start each task on a new branch from an up-to-date main. Commit as you go
  and open a pull request when the task is done. Never leave finished work
  uncommitted.
- For large tasks, propose a plan and wait for approval before coding.
- Check current official documentation for library versions and APIs
  rather than assuming.
- Never run `terraform apply` or production migrations; show the plan and
  let a human run it.
- Record significant decisions as short notes in /docs/decisions.

## Commands
Run from the repo root:
- make run — start API locally (needs OIDC_ISSUER and OIDC_AUDIENCE to
  point at Zitadel for anything but the probes to work)
- make devtoken — sign in through the browser and print an access token
  (needs OIDC_ISSUER and OIDC_DEVTOKEN_CLIENT_ID)
- make test — run Go tests
- make lint — run linters
- make vuln — run govulncheck
- make db-up / make db-down — start or stop local PostgreSQL (Docker,
  host port 54320)
- make migrate / make migrate-status — apply the goose migrations, then
  River's, to the local database (through /api/cmd/migrate), or list them
- make worker — work background jobs (imports, exports, email) locally;
  with MAIL_FROM, MAIL_DIR, PUBLIC_API_URL and WEB_URL set, email is
  written to .eml files in MAIL_DIR
- make redis-up — start local Redis for rate limiting (host port 63790;
  set REDIS_URL=redis://localhost:63790/0)
- make zitadel-up / zitadel-seed / zitadel-down — start the local Zitadel
  (http://localhost:8180, login UI on 8181), create its Writ project and
  applications and print the .env lines, or stop it
- cd api && DATABASE_URL=<writ_owner URL> go run ./cmd/purge erase|retention
  — the operator's purge tool (decision 0021)
- make demo-seed — fill the local Writ with a demo login, team and two
  workspaces of made-up data (docs/runbooks/demo.md)
- make generate — regenerate code from OpenAPI (Go into
  /api/internal/oapi, TypeScript into /web/src/lib/api) and from SQL
  queries with sqlc (into /api/internal/<module>/<module>db)
- make generate-check — fail if generated code is out of date (CI runs this)
- npm --prefix web run dev — start the web app at http://localhost:3000
- make web — build the web app and run that instead: pages open at full
  speed, but code changes need it run again
- npm --prefix web run typecheck / lint / test / build — check the web
  app (CI runs all four; test includes the en/fr message check)
- make infra-check — format-check, validate and plan-test the Terraform
  code against a mocked provider (no AWS access, applies nothing), and
  test the staging on/off script against a stand-in aws
- make staging-off / staging-on / staging-status — turn all of staging
  off or on (real AWS; AWS_PROFILE), or see what runs
- [add further web commands as they are created]
