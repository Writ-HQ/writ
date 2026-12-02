# 0020: Exports

Date: 2026-12-02

Downloading people as a spreadsheet: the last piece of the core CRM
(roadmap weeks 4–7), and the other half of the rule that office data
never reaches a campaign through a spreadsheet (0008). Built while the
user was away; review it.

## What an export is

- **A module of its own, `exports`,** owning the `exports` table
  (migration 00021). People are read through two functions of the
  contacts module: `ExportFields` (the tenant's custom fields) and
  `EachPerson` (everyone, or a list's people, a batch at a time).
- **Owners and admins only** (`export.manage`), as CLAUDE.md says. Every
  owner and admin sees every export of the tenant, so exports can be
  overseen, but **only the person who asked for one may download it.**
- **Everyone, or one list.** Lists already hold every filter (tags,
  language, consent, city, postal code, custom fields), so an export
  takes a list rather than a filter of its own. A search result cannot
  be exported, because search text would have to be stored, and it may
  be someone's name.
- **In the background.** `POST /exports` answers `202` and enqueues
  `export.prepare` in the same transaction; the job writes the file in
  one transaction and checks again that the person who asked is still
  an owner or admin (`failed`, `not_allowed` if not). The file is held
  in the tenant's own row, like an import's, until Writ has object
  storage (docs/before-launch.md). At most 50 MB (`too_large`), which
  is far more than an office of 100,000 people needs.
- **Kept for 24 hours.** When the file is ready, an `export.expire` job
  is scheduled for 24 hours on and empties it. An export past its time
  reads as `expired`, and its file is refused, even before the job has
  run.
- **Recorded:** `export.requested` (with the list's id and the
  language) and `export.downloaded` (with the number of people). The
  audit log never holds the file or anything in it.

## The file

- **Columns an import recognises,** so a file goes back in with its
  columns already matched: first name, last name, as many email and
  phone columns as the person with the most needs ("Email", "Email 2"),
  language, the household's address, then tags, consent on each
  channel (yes, no, or empty for not asked), and one column per custom
  field, headed by its label. The import now reads "Email 2" and
  "Téléphone 3" as email and phone columns.
- **In English or French.** The headings and words such as yes and no
  follow the `language` asked for, or the caller's own language.
- **UTF-8 with a byte order mark,** so Excel shows accents correctly.
- **Safe to open in a spreadsheet.** A cell starting with `=`, `+`, `-`,
  `@`, a tab or a carriage return gets an apostrophe in front, which
  stops a spreadsheet program running it as a formula (CSV injection).
  Phone numbers, which start with `+`, stay text this way. The import
  takes the apostrophe off again.
- **An office's file starts with the marker line** `# Writ office
  export`. A campaign's import refuses such a file; any other tenant's
  import drops the line and reads the rest. Deleting the line by hand
  gets past it: the marker stops mistakes, not someone set on breaking
  the rule, and the audit log records every export.

## Left for later

- Moving files to S3 with the import files (docs/before-launch.md).
- Exporting cases, and exports in other formats (Excel).
