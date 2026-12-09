# 0050: Mail templates

Date: 2026-12-09

Teams send the same kinds of email again and again: a monthly update, a
reminder before an event, a thank-you. Until now each mailing was written
from nothing, or copied by hand from an old one. Issue #126 asks for
templates as the first step towards better email.

## Decision

- **A template is a name and the text of a mailing**: a subject and body
  in English, French or both, at least one. It has no audience, no
  opt-in choice and no list: those belong to each send. Table
  `mail_templates`, owned by the messaging module, tenant-scoped under
  forced row-level security. API under
  `/v1/tenants/{tenant_id}/mail-templates`.
- **Starting from a template copies its text** into the new draft
  (`template_id` on `POST .../mailings`, instead of `en` and `fr`).
  Nothing links them afterwards: changing or deleting the template
  never changes a draft or a sent mailing. This keeps what was sent
  exactly as it was sent, and needs no versioning.
- **Saving a mailing as a template** copies its saved text
  (`mailing_id` on `POST .../mail-templates`), from a draft or a sent
  mailing.
- **Who:** everyone who writes mailings (`mailing.write`: owners, admins
  and staff) reads, writes and deletes templates, as they do drafts.
  Volunteers see none. Templates are not audited, as drafts are not: no
  personal data goes in or out, and nothing is sent.
- **Limits:** at most 100 live templates per workspace (409 `conflict`
  for one more); the same lengths as a mailing (name and subject 200,
  body 50,000). Deleting sets `deleted_at`.
- **Web:** Email → Templates lists them; each opens to edit, start a
  mailing from it, or delete it. A new mailing links to the templates,
  and a mailing's page has "Save as template".

## Not now

- Variables such as a first name in the text: they need a decision on
  what a person without one receives.
- Formatted (HTML) templates and pictures: pictures come in a later part
  of #126.
- Shared templates across workspaces, or ones Writ provides per kind of
  organization: these belong with the packs (decision 0046).
