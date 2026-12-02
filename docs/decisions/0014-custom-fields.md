# 0014: Custom fields

Date: 2026-12-01

The custom fields of the PRD's "People and households" requirement
(section 6.2). Decided while the user was away; review it.

## Decisions

- **A tenant defines its own fields** on people (`custom_fields`): a label
  and a kind. Labels are unique in a tenant, ignoring case. A tenant has
  at most 50 live fields, which keeps the person form usable.
- **Five kinds:** `text` (up to 1,000 characters), `number`, `date`
  (`YYYY-MM-DD`, years 1800 to 2200), `yes_no` and `choice` (one of 1 to
  50 options, matched ignoring case and stored as the option is written).
  No multi-select or long-text kinds yet; tags cover "several of".
- **A field's kind never changes,** so values never need converting. A
  trigger refuses it from every role, as for a tenant's kind (0008).
- **Options** of a choice field may be added and reordered; one may be
  removed only if nobody has it (`409 conflict`), counting deleted
  people, who can be restored. Renaming an option is remove plus add.
- **Values** live in `person_field_values`, one row per person and field,
  changed in place; clearing sets the value to NULL, so nothing is
  deleted. The column is `jsonb`, limited by a check to a string, number
  or boolean, and the contacts module checks each value against its
  field's kind. On a person they appear as `fields`, keyed by field id,
  with empty fields left out. `PATCH` sets only the values given; `null`
  clears one.
- **Deleting a field** hides it and everyone's values in it; nothing is
  erased. Its label can then be used again.
- **Permissions.** Defining fields is settings, so it takes a new
  permission, `field.manage`: owners and admins. Setting values on a
  person is `person.write`, like any other detail.
- **Audit events:** `field.created` (with the kind), `field.updated`
  (which of label and options changed) and `field.deleted` (with how many
  people had a value). Values are not audited, like other person details.
- **The API spec** declares values as any JSON (`additionalProperties:
  true`) because oapi-codegen cannot generate a type for "string, number
  or boolean"; the description says what is allowed, and the API checks.

## Follow-ups

- Labels are tenant data, entered once in the office's language; a
  bilingual label pair can come if offices ask.
- Lists can filter on field values; CSV import can map columns to fields.
