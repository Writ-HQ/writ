# 0032: Import and export files in S3

Date: 2026-12-04

Import uploads and export files were kept in PostgreSQL, in `imports.file`
and `exports.file` (decisions 0019 and 0020). CLAUDE.md asks for S3 with
tenant-prefixed keys and short-lived signed downloads. This note records
how they moved.

## Decision

- **Package `files`, behind an interface.** `files.Store` has Put, Get,
  Delete, DeletePrefix and DownloadURL. `files.S3` keeps files in one
  private bucket per environment in ca-central-1 (`FILES_BUCKET`,
  `FILES_REGION`, which accepts Canadian regions only); `files.Dir` keeps
  them in a folder (`FILES_DIR`) for development and tests. The API, the
  worker and the purge tool need exactly one of the two, the same one, or
  they do not start. `make run` and `make worker` default to `./.files`,
  which git ignores.
- **Keys are fixed by the row.** An import's file is
  `tenants/<tenant id>/imports/<import id>.csv`, an export's
  `tenants/<tenant id>/exports/<export id>.csv`. The row keeps the key in
  `file_key`, and a check constraint (migration 00038) refuses any other
  key, so a row can only point at its own file in its own tenant's
  folder. The stores refuse keys and prefixes of any other shape, and
  never delete more than one tenant's folder. Keys hold ids only.
- **Uploads go through the API, not presigned uploads.** The API already
  reads the whole file to check its type, size and rows (decision 0019);
  sending it to S3 from the browser first would mean reading it back and
  trusting a file the API has not checked. The API writes the file, then
  records the import; if recording fails, it deletes the file.
- **Downloads are a five-minute link.** `GET .../exports/{id}/file`
  checks who is asking, records `export.downloaded` and answers `303` with
  a presigned S3 link that names the file, says `no-store`, and works for
  five minutes (`exports.LinkLifetime`). The web app's download route
  sends the browser there, so the file never passes through the web app
  and the access token never leaves it. With `files.Dir` there are no
  links, and the API sends the file (`200`), as before. Each link issued
  is one audited download.
- **No CloudFront.** Signed CloudFront URLs would serve files from edge
  locations outside Canada. A presigned S3 link is served from
  ca-central-1 only.
- **The database forgets first, then the store deletes.** Expiring an
  export, the retention purge and erasure take the keys their rows let go
  of, and delete the files once the transaction has committed. A delete
  that fails leaves a file no row points at: the expiry job deletes again
  on retry, and erasure deletes the tenant's whole imports and exports
  folders, which also catches files a failed upload left. The export job
  deletes its file if its transaction fails.
- **The bucket is the backstop.** Private (public access blocked, owner
  enforced, TLS only), encrypted (SSE-S3), no versions, so a deleted file
  is gone. Each file is tagged with its kind; lifecycle rules remove
  exports after 2 days and imports (and anything untagged) after 45, past
  the 30-day retention period. Each task's role reaches only `tenants/*`:
  the API and the worker read, write and delete, the purge deletes and
  lists.
- **Nothing is copied.** No environment had been deployed, so migration
  00038 drops the file columns, expires imports that still needed their
  files and ready exports, and fails an import being committed.

## Consequences

- Erasure and retention now touch S3 after the database. An erasure whose
  file deletes fail reports it; the person is erased and the lifecycle
  rules remove the files later.
- A presigned link works for whoever holds it for five minutes; it is
  given only to the person who asked for the export, after the role and
  owner checks, and only through a redirect.
- The bucket has not been created against real AWS: Terraform is
  plan-tested only (docs/before-launch.md).
