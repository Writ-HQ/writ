# 0049: Organisations and relationships between people

Date: 2026-12-10

Issue #118. Business and charity customers (decision 0048) keep track of
the employers, schools, clubs and businesses people belong to, and of
how people are related to each other. Constituency offices need the
same for casework: who cares for whom, who speaks for a family.

## What it does

- **Organisations** are a table of the contacts module (migration
  00047): a name (1 to 200 characters), an email, a phone (E.164), a
  website (http or https only, at most 300 characters) and notes (at
  most 2,000). They are part of the shared core, in every kind of
  workspace, not a pack. API: `/v1/tenants/{tenant_id}/organisations`
  (list by name, create), `/organisations/search` (the text in a POST
  body, as for people), `/organisations/{id}` (read, replace whole with
  PUT, delete) and `/organisations/{id}/people`.
- **Links** (`person_organisations`) join a person to an organisation
  with an optional role ("Treasurer"), at most one live link per pair
  (409 conflict for a second). API under `/people/{id}/organisations`;
  the role changes with PATCH.
- **Relationships** (`person_relationships`) are stored once, as "person
  is the <kind> of other": partner, parent, sibling, relative,
  caregiver, friend, colleague. Kinds that read the same both ways
  (partner, sibling, relative, friend, colleague) are stored with the
  smaller id first, which a CHECK enforces, so the same pair cannot be
  recorded twice in opposite directions. The API speaks from one
  person's side: the role is what the other person is to them, and
  adds `child` and `cared_for` as the other ends of parent and
  caregiver. A relationship added on one person shows on both pages.
- **Who may do what:** reading needs person.read, changes person.write,
  deleting an organisation person.delete (owners and admins), as for
  people. Volunteers see none, as they see no people (decision 0012).
  Deleting an organisation unlinks everyone and is in the audit log
  (`organisation.deleted`, with the number of people unlinked).
- **Deletes** set deleted_at. A deleted person's links and
  relationships stay but are not shown, so restoring the person brings
  them back. Merging people (decision 0018) moves the duplicate's
  links and relationships to the person kept, dropping any the kept
  person already has and any that would relate the person to themself.
- **Purge (decision 0021):** erasing a person removes their links and
  relationships for good; `retention` removes organisations deleted 90
  days ago with their links, counted as `organisations` in the
  `retention.purged` event.
- **Export** (decision 0020) has an Organisations column after Tags:
  each organisation's name, with the role in brackets, separated by
  semicolons. Import does not read it yet.
- **Web:** Contacts -> Organisations (list, search, add), an
  organisation's page (details and the people linked), and two cards on
  a person's page: Organisations (link, unlink) and Relationships (add,
  remove), with people found through the people search.

Every table is under forced row-level security by tenant, and the
foreign keys carry tenant_id, so a link or relationship cannot point
into another tenant even as the owner role; tests show both.

## Not yet

- CSV import mapping an organisation column (find or create by name).
- Filtering people and lists by organisation.
- Relationship kinds a tenant defines itself; the fixed list covers
  what the products we compared offer most.
