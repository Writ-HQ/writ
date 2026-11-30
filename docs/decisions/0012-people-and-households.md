# 0012: People and households

Date: 2026-12-01

The first part of the PRD's People requirements (section 6.2): people,
the households they live in, their contact details, language and tags.
Consent per channel, custom fields and the web app's screens follow as
their own changes; lists, CSV import and duplicates after the background
worker.

## Decisions

- **A new module, `contacts`,** the name CLAUDE.md gives it. The API and
  the tables use the PRD's plain words: people, households, tags.
- **A household is one postal address.** People who live there share
  it. The same address typed twice gives the same household: the
  contacts module computes a normalised key (lower case, apostrophes and
  periods dropped, other punctuation and spaces made one space), and a
  unique constraint makes it one household per key in a tenant.
  Abbreviations ("Street", "St") are not matched; duplicates will catch
  those. Households are never deleted: one nobody lives in any more is
  not shown, and is found again if someone moves in.
- **One person or everyone.** `PUT /people/{id}/household` moves one
  person: to the household at an address, into a household by id, or out
  of any household. `PATCH /households/{id}` changes the address for
  everyone there; if the tenant already has a household at the new
  address, everyone moves into that one, because the two were the same
  place written two ways. The web app asks which is meant.
- **Addresses.** Canada is the default country. In Canada the province or
  territory code is required (a database check enforces it) and the
  postal code, if given, is stored as `A1A 1A1`. Other countries are
  allowed, for people abroad, with their region and postal code as
  written.
- **Names.** First and last name, either of which may be empty. A person
  needs at least a name, an email address or a phone number. Lists are
  in order of last name, then first name, ignoring case, with people who
  have no last name at the end.
- **Language** is `en`, `fr` or `unknown`: the language a person is
  written to in. Other languages spoken can be a custom field.
- **Contact details** are ordered lists, the main one first, up to five
  email addresses and five phone numbers. Phone numbers are stored in
  E.164 form, parsed with `nyaruka/phonenumbers` (the Go port of
  Google's libphonenumber); Canadian numbers may be typed without the
  country code. Changing a list replaces it: the old rows are marked
  deleted and the new ones inserted.
- **Tags** are per tenant, with names unique ignoring case. Anyone who may
  edit people may make a tag. Renaming or deleting one changes it for
  everyone who has it, so it takes `tag.manage`: owners and admins.
- **Permissions.** `person.read`, `person.write` and `person.delete` for
  owners, admins and staff; `tag.manage` for owners and admins.
  Volunteers get none of them until lists exist: the PRD gives them only
  the lists they are assigned.
- **Delete is undo-able.** `DELETE /people/{id}` sets `deleted_at`; the
  person disappears from lists, searches and their household, keeping
  their details, tags and household. `POST /people/{id}/restore` brings
  them back, which is how the web app offers undo instead of "Are you
  sure?". Both are recorded in the audit log, with ids only.
- **Search text never goes in a URL.** URLs end up in load balancer
  logs, browser history and proxies, and a search for a name is personal
  data. `GET /people` takes only ids and codes as filters (tag, language);
  searching by name, email or phone is `POST /people/search`, with the
  text in the body. For the same reason a cursor carries only the id of
  the last person on the page, never their name: the next page starts
  after that person's place in the order, read again from the database.
- **Search** matches names ("first last" and "last first") and email
  addresses containing the text, ignoring case, and phone numbers
  containing its digits when it looks like part of one. Wildcards in the
  text match themselves. It is a scan of the tenant's people, which is
  fine for an office's numbers; a trigram index (pg_trgm) can come when
  real data shows it is needed.
- **Isolation.** Every table has `tenant_id`, forced row-level security
  with the tenant policy only, and no DELETE grant. Every link between
  them (person to household, email or phone to person, tag to person)
  carries `tenant_id` in its foreign key, so a row can only point at a
  row of its own tenant, whatever the code does. Database tests try
  reads, writes, inserts, moves, links and deletes across tenants.
- **Audit events:** `person.deleted`, `person.restored`, `tag.renamed`,
  and `tag.deleted` with the number of people it was taken off. Adding
  and changing people are not audited: they are the everyday work, not
  sensitive actions in CLAUDE.md's sense. A history of changes to a
  person can come with Cases.

## Follow-ups

- **Consent per channel** (PRD 6.2): opted in, opted out or not asked,
  per person and channel, with the source and date of every change.
- **Custom fields** (PRD 6.2).
- **The People screens** in the web app, once sign-in (decision 0011) is
  merged.
- **Lists, CSV import and duplicates,** after the background worker.
  Importing will reuse the household key and phone parsing here.
- **Accents in search and in the household key.** "Montréal" and
  "Montreal" do not match today. PostgreSQL's `unaccent` would fix
  search; decide with real data.
