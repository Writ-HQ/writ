# 0036: Documents on cases, and the malware scan

Date: 2026-12-06

Casework needs paper: a hydro bill with the wrong amount, a signed consent
form, a letter from an agency. Staff kept them in email or on a shared
drive, outside the case and outside Writ's retention and erasure. Files
are in S3 since decision 0032, so documents are kept the same way.
Written before staging has been applied: nothing here has run against real
AWS (see "Not verified").

## The API

- **`POST /v1/tenants/{tenant_id}/cases/{case_id}/documents?name=`**, the
  body the file itself (`application/octet-stream`). Owners, admins and
  staff (`case.write`). Through the API, not a presigned upload, for
  decision 0032's reason: it is checked before it is kept.
- **PDF, JPEG, PNG or HEIC, told by the bytes** (`%PDF-`, `FF D8 FF`, PNG's
  signature, or an ISO `ftyp` box with a HEIC brand; AVIF and video are
  not HEIC). The Content-Type and the name do not count. Word files,
  spreadsheets, web pages and everything else are refused (`422`, field
  `file`). HEIC is there because that is what an iPhone photographs a
  letter as.
- **At most 5 MB**, read with one byte to spare. A phone photo of a page
  is 2 to 4 MB; a scanned letter far less. Unlike pictures for posts
  (decision 0034), the file is kept as sent: a document is evidence, and
  re-encoding a PDF is not possible without changing it. Its metadata
  stays with it, and it is never published anywhere.
- **`name`**: 1 to 200 characters of plain text, the file's own name by
  default in the web app. It is personal data like a note's text: never
  logged, never in the audit log.
- **`GET .../documents`** lists them, oldest first, with type, size, who
  added them and the scan's status. **`GET .../documents/{id}/file`** is a
  303 to a five-minute presigned link that downloads the file (S3), or the
  file itself with files in a folder (development). The download is named
  after the document in the letters a file name may hold (`Facture
  d'Hydro – été.pdf` downloads as `Facture-d-Hydro-ete.pdf`). Every
  opening is audited (`case_document.downloaded`). Owners, admins and staff
  (`case.read`); volunteers see no cases, so no documents.
- **`DELETE .../documents/{id}`**: owners and admins (`case.delete`), as
  for deleting a case. The row is marked; the purge removes it and its
  file 90 days later, as it does deleted cases (decision 0021).
- The case's history records `document_added` and `document_deleted`, with
  the document's id. The audit log records `case_document.uploaded`,
  `downloaded`, `deleted` and `infected`, by id with the case id, type and
  size: never the name.

## Storage

`tenants/<tenant>/cases/<case>/<document>.<pdf|jpg|png|heic>`, checked by
the database (`case_documents_file_key_is_its_own`) as for imports, exports
and pictures, so a row can only point at its own file, in its own tenant's
and case's folder. Tagged `kind=cases`. The bucket's lifecycle rules do
not expire documents: the purge does (below).

## The malware scan

A constituent's attachment is untrusted, and the person who opens it is a
caseworker on an office computer. So no document opens until it has been
scanned.

- **Amazon GuardDuty Malware Protection for S3** scans every new object
  under `tenants/` in the files bucket. It runs in ca-central-1, reads the
  object inside AWS (the file never leaves the account or Canada), and
  costs per GB scanned. No scanner to run or keep up to date ourselves,
  which ClamAV in a container would need.
- Each result goes to **EventBridge**; a rule sends those for this bucket
  to an **SQS queue** (encrypted, a dead-letter queue after three failed
  tries, and an alarm on it). The worker reads the queue
  (`files/scan`, `SCAN_RESULTS_QUEUE_URL`) and records each result by the
  object's key (`cases.RecordScan`). Results for imports, exports and
  pictures are dropped: only documents wait for one.
- **Status**: `pending` until a result arrives; `clean`
  (`NO_THREATS_FOUND`); `infected` (`THREATS_FOUND`: the file is deleted at
  once, the row stays so the case shows what happened, and
  `case_document.infected` is audited); `failed` (unsupported, access
  denied, failed or skipped: it stays closed; delete it and add it again,
  or ask for another copy). Only the first result counts. Opening anything
  but `clean` is `409 conflict`.
- **A second lock in the bucket**: GuardDuty tags each object it scanned
  (`GuardDutyMalwareScanStatus`), and the bucket policy refuses to serve a
  document not tagged `NO_THREATS_FOUND` to anyone but GuardDuty. A link
  signed by mistake still does not open an unscanned file.
- **Development** (files in a folder) has no scan: documents are
  `unscanned` and open at once. The API knows by its store: S3 means a
  scan. The worker refuses to start with `FILES_BUCKET` and no
  `SCAN_RESULTS_QUEUE_URL`, since without it no document would ever open.

## Retention, merges and erasure

- A document goes with its case. Merging two people moves their cases, so
  their documents follow without anything more.
- **Erasing a person** removes the documents on their cases, rows and
  files (`purge erase` reports how many).
- **Retention**: documents deleted more than 90 days ago, and **every
  document of a case closed more than two years ago**, rows and files.
  The case itself, its notes and history stay: an office may need to know
  it helped someone, years later, but not keep their bills. Two years is
  the default (`Periods.ClosedCaseDocuments`), the same as the audit log;
  a pilot office may need a different period from its own rules.

## Not chosen

- **Presigned uploads straight to S3**: the API could not check the type
  or size before the file is kept (decision 0032).
- **Converting everything to PDF**: changes the evidence, and HEIC
  conversion needs native libraries.
- **Word and Excel files**: macros are the commonest way malware reaches
  an office, and offices can print to PDF.
- **Opening documents in the browser**: every download is an attachment,
  so a crafted PDF or image never renders inside Writ's origin.

## Not verified

Nothing here has run against AWS. The GuardDuty plan, its IAM role and the
EventBridge event were written from AWS's documentation and plan-tested
with a mocked provider; the event parser is tested against the documented
shape. To confirm on staging (docs/before-launch.md): that the plan turns
on for the bucket, that an EICAR test file comes back `infected` and is
deleted, that a clean PDF comes back `clean` and opens, and that the
bucket policy lets GuardDuty scan while refusing an untagged document.
GuardDuty's tag may land a moment after its result: a document opened in
that moment fails once and opens on the next try.
