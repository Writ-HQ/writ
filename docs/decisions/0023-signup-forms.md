# 0023: Signup forms, confirmation links and the public pages

Date: 2026-12-02

Public forms through which people ask to get a tenant's email: the
roadmap's "signup forms and landing pages" (weeks 8–10). Built without a
mail provider, on the stand-in of decision 0022. Built while the user was
away; review it.

## What a form is

- **Module `forms`**, owning `signup_forms` and `signup_submissions`
  (migration 00025), both tenant-scoped under forced row-level security.
- **A form** has a name the team sees, a title and an optional
  introduction in English and in French, whether it asks for a phone
  number, up to 20 tags to give everyone who confirms, and a status (open
  or closed). Its link is `/{locale}/forms/{key}` on the web app, where
  the key is 12 random characters (about 60 bits), so forms cannot be
  found by guessing. Deleting a form takes its page down.
- **Who may:** owners and admins make, change and delete forms
  (`form.manage`); staff read them and their counts (`form.read`);
  volunteers see none of it.
- **An open form needs the tenant's mail settings** (decision 0022),
  `409 mail_settings_required` otherwise: the page must say who is asking
  for consent (name, postal address, email), as CASL requires, and the
  link is sent in the tenant's name.

## Double opt-in

Nothing typed into a public form reaches the tenant's people until the
address's owner says so.

1. **Asking** (`POST /v1/signup?key=…`) checks the details as a new
   person would be checked, plus a first name and a ticked consent box,
   and stores them as a pending request. A River job, enqueued in the same
   transaction, sends a link to the address. The answer is `202` whether
   or not the address is known.
2. **Reading the link** (`GET /v1/signup/confirm?token=…`) says who is
   asking and through which form, and changes nothing: mail scanners open
   links.
3. **Confirming** (`POST`, when the person presses the button) adds the
   person, or finds the earliest live person with that address. **A person
   found keeps everything they have**: nothing typed into a public form
   replaces what the team knows. Either way, their consent to email is
   recorded (source `signup_form`, by no one on the team, the form's name
   as the note), the form's tags are added (tags since deleted are
   skipped), and the request's details are cleared, so the person's record
   is the only copy. Following the link again changes nothing. A link sent
   before the form closed or was deleted still works.

Links work for 7 days. Only the token's hash is kept, made when the email
is sent.

## Against misuse

- **The email repeats nothing the person typed,** not even their name: a
  form cannot be used to send a stranger words of someone else's choosing.
  It says who is asking, through which form, and to ignore it if they did
  not ask; it has no unsubscribe link, as it is not to a list.
- **One link per form, address and day.** A second request within a day
  sends nothing and is told the same as the first.
- **A hidden field** (`website`) that people do not see and programs fill
  in: such a request is accepted and dropped.
- **Rate limits** (decision 0021): besides the 120 a minute for callers
  without a token, signups are limited to 30 an hour per address, enough
  for a tablet at an event.
- **No CAPTCHA.** It would send visitors' details to a third party; the
  measures above come first. Revisit after the pilot.

## Public, and narrow

The public operations (`GET /v1/signup-form`, `POST /v1/signup`, `GET` and
`POST /v1/signup/confirm`) carry a key or token in the query, as
unsubscribe does, because public operations are matched by exact path.
The tenant is unknown until the key or token is found, so two SECURITY
DEFINER functions, `find_signup_form` and `find_signup`, built like
`find_unsubscribe`, look up exactly one value across tenants and return
two ids; everything else happens inside that tenant
(`database.WithSystem`). The form's page is told the form's public text
and who is asking, never the team's name for it or its id; a confirmation
page is never told who the person is.

## The web pages

`/{locale}/forms/{key}`, `/{locale}/forms/confirm` and
`/{locale}/unsubscribe` (decision 0022's page) are in the web app, in
English and French, framed as the tenant's pages rather than Writ's. They
are not indexed by search engines.

**The visitor's browser calls the API directly**, not the web app's
server: called through the server, every visitor would share one address
and one rate limit. The API therefore allows the web app's origin
(`WEB_URL`, now read by the API as well as the worker) to call those
operations from the browser (CORS), answers the browser's preflight before
rate limiting and authentication, and allows no other origin, no
credentials, and nothing else. The web app learns the API's address at
build time (`NEXT_PUBLIC_API_URL`).

## Privacy and deletion

A pending request holds what a stranger typed. The purge tool's daily
`retention` run removes requests whose link expired (decision 0021);
erasing a person, or purging a deleted one, removes the requests that
added or found them.

## Not done

- The team's screens for forms.
- Embedding a form in another site (an iframe or a script). The web app's
  page is the only way in for now.
- Custom questions (custom fields), choosing which tags a visitor picks,
  and a postal address: a household needs a full address, which a public
  form is a poor place to collect.
- A lawyer's review of the consent wording (docs/before-launch.md).
