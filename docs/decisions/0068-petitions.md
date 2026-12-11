# 0068: Petitions

Date: 2026-12-11

Issue #131. Part one covers the API, the database and the job. Part two
adds the web screens: the team's pages, the public page and its embed,
and the signature sheet (see "Web screens" below).

## Who gets them

A new pack, `petitions`, for campaign, advocacy and charity workspaces.
Offices and businesses do not get it (the plan on #131, approved with
charities added). Operations are marked
`x-writ-pack: petitions` and are 404 without the pack, as the public
pages are.

## What changed

- **Petitions** (module `petitions`, table `petitions`;
  `/v1/tenants/{tenant_id}/petitions`).
  - A petition has:
    - a title in English, French or both (at most 200 characters);
    - a statement in each language (at most 8,000);
    - whom it is addressed to (one line, at most 200);
    - an optional goal (1 to 10,000,000 signatures);
    - whether its page shows the count (on by default);
    - whether it asks for a postal code, and whether it asks for a
      comment (each off by default);
    - up to 10 tags, given to everyone who signs;
    - an optional closing time.
  - Status is `draft`, `open` or `closed`. Opening needs a statement for
    every language with a title, a closing time still ahead, and the
    workspace's mail settings (409 `mail_settings_required`), because
    signing sends an email. A petition past its closing time is closed
    without anyone closing it.
  - Its text (titles, statements, addressed to) cannot change once
    anyone has signed (409): people signed what they read. Settings,
    tags, the goal and the closing time can.
  - Deleting is `deleted_at`; its page stops working.
- **Signatures** (table `petition_signatures`).
  - The team lists confirmed signatures, newest first, with the
    person's name from contacts; a person deleted since shows as
    deleted. The postal code and comment are shown when asked for.
  - Owners and admins remove a signature (a spoof, a request). It stays
    as `removed`, without its postal code and comment, so the count
    and the log stay honest.
- **The public page.**
  - `GET /v1/petition?key=` returns an open petition of a workspace with
    the pack and mail settings. `signatures` is null when the count is
    hidden. It never returns ids.
  - `POST /v1/petition/sign` (`202`) takes a language, names (last name
    required), an email, the postal code and comment when the petition
    asks for them, and `keep_informed`. It stores a pending signature
    for 7 days and sends a link to confirm in the person's language
    (job `petition.link`). The email contains nothing the person typed.
    - The postal code is optional per petition. A Canadian code is
      written `A1A 1A1`; any other is 3 to 10 letters, digits, spaces
      or hyphens, uppercased.
    - The same address asking again within a day gets the same `202`
      and no second email. A filled `website` field (a trap for bots)
      gets the same `202` and nothing is stored.
  - Confirming (`GET` and `POST /v1/petition/confirm`) finds or adds
    the person as a signup form does, adds the petition's tags, and
    records consent to email (source `petition`) only if they ticked
    `keep_informed`. A person who already signed gets
    `already_signed`; their second signature is kept as `duplicate`
    and not counted. Once confirmed, the email and names leave the signature row
    (the person holds them); the postal code and comment stay.
  - Lookups go through `find_petition` and `find_petition_signature`,
    as for shifts.
- **The signature sheet.** `POST .../signature-sheet` records in the
  audit log that an owner or admin printed the list, before the web
  app gathers it (as access reports do).
- **Elsewhere.**
  - Permissions: `petition.read` and `petition.write` for owners,
    admins and staff; `petition.manage` (open, close, delete, remove a
    signature, print the sheet) for owners and admins.
  - Merging moves signatures; when both people signed the same
    petition, the moved one becomes `duplicate`.
  - Webhook event `petition.signed` (with `petition_id`, and the person
    when the endpoint asks for personal data).
  - The person's timeline shows each petition signed (source
    `petitions`).
  - `purge erase` removes a person's signatures. `purge retention`
    removes pending signatures past their 7 days and petitions deleted
    90 days ago, with their signatures.

## Web screens

Part two (the `petitions` sidebar section, after Signup forms; a
workspace may hide it in Settings, and choosing "collect sign-ups" when
setting one up shows it with Signup forms).

- `/app/petitions` lists every petition, newest first, or those of one
  status. `/app/petitions/new` writes a draft. A petition's page shows
  its text in each language, what its page asks for and shows, its
  links while open (with a frame to paste into the team's own website),
  and the confirmed signatures, newest first, 50 at a time.
- Owners and admins open, close, reopen and delete from the petition's
  page. The page says beforehand what would stop it opening (a title
  without a statement, a closing time passed). Once anyone has signed,
  the form leaves the text as it is.
- The signature sheet (`/app/petitions/[id]/sheet`, owners and admins)
  records itself in the audit log, then lists every signature oldest
  first, numbered, with the postal code and comment when asked for,
  under the petition's text, to print or save as a PDF. It holds at most
  5,000 signatures and says so when there are more.
- Public pages: `/[locale]/petitions/[key]`, its embed page
  `.../embed` (the only petition path other sites may frame), and
  `/[locale]/petitions/confirm`, the page behind the emailed link. As
  for signup forms, the browser calls the API itself, opening the link
  only reads it, and the signature counts when the person presses the
  button. A person who had signed before is told their signature counts
  once.
- The person's timeline links each petition signed to its page.

## The access report

`GET .../people/{id}/petition-signatures` (petitions pack,
`petition.read`) lists every signature linked to a person, newest first:
counted, signed again (`duplicate`) or removed, with the postal code,
comment and `keep_informed` they gave and the petition, even one deleted
since. The access report (decision 0042) has a Petitions part from it in
workspaces with the pack.

## Not done

- API keys cannot reach petitions yet. Nobody has asked.
- The count on the page is not cached. A petition shared widely makes
  one count query per view; add a cache if that shows in the database.
- Signatures never confirmed are not in a person's access report: they
  are linked to no one, only to an address typed on the page, and are
  deleted 7 days after (`purge retention`).
