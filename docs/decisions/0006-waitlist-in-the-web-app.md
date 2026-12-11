# 0006: The waitlist is saved by the web app

Date: 2026-11-24

## Decision

The public site collects waitlist signups through a Next.js server
action (web/src/app/[locale]/waitlist/actions.ts) that writes straight
to a PostgreSQL database named by WAITLIST_DATABASE_URL. The table is in
web/db/waitlist.sql. The log-in and sign-up pages stay in the code but
are hidden (404, no links) until AUTH_PAGES_ENABLED is set.

Update, 2026-11-24: the contact form (/contact) is saved the same way,
by web/src/app/[locale]/contact/actions.ts into the contact_messages
table (web/db/contact.sql) in the same database. Its rules are in
web/src/lib/contact.ts, with tests. Everything below applies to it too,
except that a message has no consent column: it is kept only to reply.

Update, 2026-12-11: the contact form is gone. The contact page's buttons
open an email to Writ instead, so the waitlist is the only form left
under this decision. A contact_messages table made before then is not
written to any more.

Update, 2026-12-11: the waitlist is gone too. Every button that led to it
says Sign up and goes to /signup, old /waitlist links redirect there, and
AUTH_PAGES_ENABLED and SIGNUP_OPEN (decision 0067) are removed: the log-in
and sign-up pages always show. Whether an account can be made is still
Zitadel's "Register allowed". The web app writes to no database any more;
what to do with the signups already collected is in
docs/before-launch.md.

## Why

The site needs to go live before the API and its infrastructure are
deployed, and the waitlist and contact messages are the only things it
needs to store. This is an exception to "all business logic lives in
Go"; it covers only those two forms.

## What still holds

- Validation runs on the server (web/src/lib/waitlist.ts, with tests);
  queries are parameterised.
- Each signup stores the consent text the person agreed to, in their
  language, and when.
- Nothing submitted is logged.
- No hard deletes: rows have deleted_at.

## Later

When the API is deployed, move the waitlist behind a Go endpoint and
into the main database in ca-central-1, then retire
WAITLIST_DATABASE_URL. Until then, the waitlist database's location must
be checked against the rule that data stays in Canada
(docs/before-launch.md).
