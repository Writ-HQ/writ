# 0019: Background worker and CSV import

Date: 2026-12-01

(An audience exported from Mailchimp is imported through the same steps:
decision 0092.)

The background worker CLAUDE.md has planned since week 1, and the PRD's
"Import from spreadsheets" (section 6.2): check, preview, commit, and
undo the whole import. Built while the user was away; review it.

## Background jobs

- **River** (v0.51), as the stack names, in **a schema of its own,
  `river`** (migration 00019). This resolves 0002's follow-up: River
  deletes finished jobs, and `writ_app` has no DELETE anywhere in
  `public`. Default privileges give `writ_app` SELECT, INSERT, UPDATE and
  DELETE on what `writ_owner` creates in `river`, and nothing more; a
  test checks that `public` still has no DELETE.
- **River's own migrations** run after Writ's, in `cmd/migrate` (and so
  `make migrate`, which now calls it) and in the test database.
- **Jobs go with their change.** The API holds an insert-only River
  client and enqueues with `InsertTx` inside the same
  `database.WithTenant` transaction as the change that needs the job, so
  the job exists if and only if the change commits. A test proves both
  halves.
- **Job arguments hold a tenant id, the id of the user who caused the
  job, and ids. Never personal data**, because River's tables are not
  under row-level security. The worker does its work inside
  `database.WithTenant` as that user. This settles 0002's "work with no
  user" for now: every job so far has a user behind it. A system job
  (a retention purge) will need its own decision.
- **`cmd/worker`** connects as `writ_app` (`DATABASE_URL`), works the
  default queue (`WORKER_CONCURRENCY`, 10 by default), and on SIGTERM
  finishes the jobs in hand (60 seconds at most). The image now holds
  `/worker` beside `/server` and `/migrate`. `make worker` runs it
  locally.

## CSV import

- **A module of its own, `imports`,** owning the `imports` table
  (migration 00020). People are checked and written through functions
  of the contacts module (`CheckPerson`, `MatchExisting`,
  `CreateImported`, `UndoImport`), and `people.import_id` (owned by
  contacts) records which import created a person.
- **Step 1, upload.** `POST /imports` with the CSV as the body
  (`text/csv`), up to 5 MB, 10,000 people and 50 columns. Commas,
  semicolons (French spreadsheets) and tabs are recognised, and a file
  that is not UTF-8 is read as Windows-1252, which is how spreadsheets
  on Windows save French accents. Each column comes back with what its
  header suggests, from English and French headers.
- **The file is kept in the database,** in the tenant's own row under
  row-level security, because Writ has no object storage yet. CLAUDE.md
  wants uploads in S3; moving it there is in docs/before-launch.md.
- **Step 2, check.** `POST /imports/{id}/check` with a mapping (what each
  column holds: name, email, phone, language, address parts, a custom
  field) and options (tags and a consent for everyone, and whether to
  skip or create rows that match someone known). Every row is checked
  as `POST /people` would, and province names in either language become
  codes. The answer has the counts, the first 200 problems (row and kind
  of column, never the cell) and a preview of 10 rows. It can be run
  again until the import is committed.
- **Duplicates:** a row matches someone already known, or an earlier
  row, by email (ignoring case) or phone. By default such rows are
  skipped, to be merged by hand (0018) if needed.
- **Step 3, commit.** `POST /imports/{id}/commit` marks the import
  committing and enqueues the job in the same transaction. The worker
  reads the rows again, so the result matches the people as they are
  then, and writes the whole import in one transaction or nothing. It
  tries three times; if the last try fails, the import is `failed`.
  Imported consent is recorded with source `import`.
- **Step 4, undo.** `POST /imports/{id}/undo` deletes every person the
  import created, except those other records have since been merged
  into, who now hold more than the import gave. Nothing is erased.
- **Office data stays out of campaigns** (0008): a campaign tenant refuses
  a file whose first line is `# Writ office export`
  (`imports.OfficeExportMarker`). Exports must write it.
- **Permissions:** a new `import.manage` for owners and admins, since an
  import is a bulk change to the tenant's data.
- **Audit:** `import.committed` (people created and skipped) and
  `import.undone` (people deleted and kept).

## Follow-ups

- Deploy the worker as its own ECS service (Terraform), in
  docs/before-launch.md.
- Uploads in S3 with presigned URLs, as CLAUDE.md says, once storage
  exists.
- Exports, which write the office marker.
