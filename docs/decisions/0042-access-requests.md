# 0042: Access requests

Date: 2026-12-09

Under PIPEDA and the provincial privacy laws, a person may ask an office
for the personal information it holds about them. An office should not
have to hunt through screens to answer. Writ now gathers it into one
report.

## What it does

- **The access report** (web: `/app/contacts/{id}/access-report`, the
  "Access report" button on a person) shows, on one page to print or save
  as a PDF:
  - the person's details, address, tags and custom fields;
  - their whole consent history;
  - their cases, each with its details, notes, the names of its
    documents, and the email filed on it;
  - their Facebook and Instagram conversations, every message;
  - the emails Writ sent them (`GET .../people/{id}/mailings`, new), with
    the address used and when they unsubscribed.
- **Owners and admins only**, like any export (`export.manage`). The page
  first calls `POST .../people/{id}/access-report`, which records
  `person.access_report` in the audit log; if that is refused, nothing is
  read. Staff can list a person's mailings (`mailing.write`), as they can
  see mailings already.
- **The web app gathers it** from the existing endpoints, page by page
  (100 a page, at most 50 pages for each list; past that the part says it
  is incomplete instead of showing less without saying). No new tables, no
  file on the server, and no job: a person's records are small, and a file
  kept on the server would be one more copy to delete.
- **A document's contents are not in the report.** The report names each
  document; the office sends the files themselves if they are asked for.
  The PDF stays short and Writ does not open files a malware scan has not
  passed (decision 0036).
- **The report says what it leaves out:** sign-in records and the audit
  log are about the team, not the person.
- The saved file is named `access-report-<date>`, without the person's
  name (names stay out of titles and history, as on the person page).

## Not done

- Deleted cases and deleted people are not in the report: the API does
  not list them. An office answering a request about a deleted person
  restores them first. Erased people (decision 0021) have nothing left.
- No request tracking (when it came in, the 30-day deadline). Offices keep
  that in a case for now.
- Writ does not send the report; the office reads it first and sends it.
