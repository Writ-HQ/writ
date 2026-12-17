# 0092: Importing an audience from a Mailchimp export

Date: 2026-12-17

Status: accepted (2026-12-17). Built in issue #242; see "As built" below.

Many small nonprofits, groups and offices keep their mailing list in
Mailchimp. To switch to Writ they need to bring the list, and above all
who agreed to email and who said no, because CASL needs the first and
the law forbids ignoring the second. Today they would have to clean up
Mailchimp's files by hand for the CSV import (decision 0019). That
import gives every person the same consent, and it drops an opt-out
for anyone already in Writ.

## What Mailchimp gives

Mailchimp's own help page ("View or export your contacts") says:

- An audience export is a ZIP, with one CSV for each kind of contact:
  subscribed, unsubscribed, non-subscribed and cleaned. The kind is in
  the file's name, and a kind with nobody in it has no file. A
  one-kind export may come as that CSV alone. SMS contacts come in a
  separate folder.
- The columns are the audience's own fields, such as Email Address,
  First Name, Last Name, Address and Phone Number, plus `MEMBER_RATING`,
  `OPTIN_TIME`, `OPTIN_IP`, `CONFIRM_TIME`, `CONFIRM_IP`, location
  columns, `LAST_CHANGED`, `LEID`, `EUID`, `NOTES` and `TAGS`.
- **Language is not included.**
- Mailchimp works in UTC. The page does not give the time format.

The page does not show the following, so the import has to accept more
than one form of each and is checked later against a real export:

- the unsubscribed and cleaned files' own columns (by long practice
  `UNSUB_TIME`, `UNSUB_REASON` and `CLEAN_TIME`);
- the time format (by long practice `2024-03-05 14:02:11`, UTC);
- how `TAGS` is written (by long practice `"Volunteer","Donor"`);
- how a combined Address field is written (by long practice its parts
  are separated by two spaces).

"Non-subscribed" contacts are ones who never agreed to marketing email,
such as people who only bought something.

## Decision

**A Mailchimp export is a kind of import, not a new module.** It uses
decision 0019's steps of upload, check with preview, commit and undo,
and its limits of 5 MB, 10,000 rows and one import at a time per file.

**Upload.**
- The upload page also takes Mailchimp's ZIP, which is checked by its
  bytes, not its name. It may also take any one of its CSVs.
- From the ZIP, only the top-level CSVs named subscribed, unsubscribed,
  non-subscribed or cleaned are read. Anything else, such as the SMS
  folder, is left out, and the page says so.
- The ZIP itself is at most 5 MB. What is unpacked is counted as it is
  read, stopped at 20 MB, and at most 10,000 rows in all, so a crafted
  file cannot fill the disk.
- A lone CSV counts as Mailchimp's when it has `Email Address` with
  `LEID` or `EUID`. Its kind comes from its name, or else from its
  columns: `UNSUB_TIME` means unsubscribed and `CLEAN_TIME` means
  cleaned. A lone file with no kind is treated as subscribed only if it
  has an opt-in time.
- The files are joined into the one CSV that the import stores. It adds
  a "Mailchimp status" column and keeps the time columns, so check,
  commit and undo read it as they read any other file.
- `imports.source` (`csv` or `mailchimp`) is recorded, and the columns
  of each kind are shown with their counts.

**Mapping.**
- The mapping is filled in for the user: Email Address, First Name,
  Last Name and Phone Number, plus Address when it can be read.
- Columns that could hold personal data and that Writ has no place
  for, such as the IP addresses, the location columns, the member
  rating and the ids, are set to "ignore". The user can still map a
  column to a custom field, and `NOTES` is one of those.
- Address: a combined value whose parts are separated by two spaces is
  split into line 1, line 2, city, province, postal code and country.
  A value that cannot be split leaves that person's address empty and
  is counted in the check ("addresses not read: 12"). It is not an
  error, so the person still comes in.

**Email consent comes from the file, person by person.** The import's
one-consent-for-all option is not offered.

| Mailchimp's kind | In Writ |
|---|---|
| Subscribed | Opted in to email. The time is `CONFIRM_TIME`, or `OPTIN_TIME` if there is none. With neither, **no consent is recorded** (unknown), and the check counts them. Nobody is opted in without a time from the file. |
| Unsubscribed | Opted out of email at `UNSUB_TIME`. Without one, `LAST_CHANGED`. Without that either, the time of the import, because an opt-out is never dropped. |
| Cleaned | The address is suppressed as bounced, through messaging. No consent is recorded. |
| Non-subscribed | Brought in with no email consent. |

- Each consent event has the new source `mailchimp`, so a person's
  history shows where it came from. Its `occurred_at` is Mailchimp's
  time, so the history shows when consent was given, as CASL needs.
- IP addresses are not kept.

**People already in Writ.** An import never changes a live person
(decision 0019), with one exception: an opt-out.
- An unsubscribed row that matches someone already in Writ by email
  records the opt-out on that person, with Mailchimp's time.
- A cleaned row suppresses the address whoever has it.
- Because consent now is a person's latest change (decision 0013), an
  opt-in given in Writ *after* the Mailchimp opt-out still stands.
- Subscribed and non-subscribed rows that match someone are skipped as
  before. A known person is never opted in by a file.
- These opt-outs and suppressions are counted in the check ("will opt
  out 4 people already in Writ") and recorded in the commit's audit
  entry.
- Undo deletes the people the import made, but does not take back an
  opt-out or a suppression. Undo says so.

**Tags.**
- `TAGS` is split into tag names, and each becomes a Writ tag. One that
  does not exist yet is made, through contacts' Go interface. One
  import makes at most 200 new tags, else the check refuses the file. A
  person keeps at most 50 tags, as now, and the rest are counted. The
  check names the tags it will make.
- Mailchimp's groups, which are columns of their own, are not turned
  into tags. A group column can be mapped to a custom field instead.

**Language.** Mailchimp's export does not include it, so people come in
with language unknown. The import page says so.

**The rules that hold for every import hold here too:**
- An office's export marker (Mailchimp files never carry one).
- The erased-person check: a row with an erased person's address is
  never brought in, and an erased address is not suppressed, so it is
  not kept in another form.
- Owners and admins only (`import.manage`).
- English and French.

**Messaging's part.**
- `email_suppressions.reason` gains `imported`.
- Messaging gains `SuppressImported(ctx, tx, tenantID, addresses)`, so
  imports never touch messaging's table.
- A suppression from an import behaves like a bounce: mailings, tests
  and automatic emails skip it.
- `contacts.ConsentSource` gains `mailchimp`.

## Not in this

- Importing straight from Mailchimp's API with a connected account. The
  export is enough to switch, and it needs no Mailchimp app or keys.
- SMS consent from the SMS folder, until Writ sends SMS.
- Groups as tags, and Mailchimp's campaign history and reports.

## Order of the work

1. This note, approved.
2. API:
   - reading the ZIP and the CSVs;
   - the joined file, with `source`;
   - the mapping filled in;
   - consent per row;
   - opt-outs and suppressions for people already in Writ;
   - tags by name;
   - the counts in the check;
   - the migration;
   - tests on fictional samples of each file and of the ZIP, including
     a crafted ZIP.
3. Web, in English and French:
   - the upload takes the ZIP;
   - the page explains a Mailchimp import;
   - the counts are shown;
   - undo's wording.
4. CLAUDE.md, decision 0019's link to this note, and the "As built"
   section.

## Before launch

- Export a test Mailchimp audience of fictional contacts, with tags,
  an address and someone in each kind. Import it on staging, and fix
  the column names, time format and tags format if they differ.
- A lawyer to confirm that Mailchimp's opt-in record, its times without
  the IP addresses, is enough evidence of express consent under CASL.

## As built

Built in issue #242, as above, with these differences and details:

- **Its own upload.** `POST /v1/tenants/{tenant_id}/imports/mailchimp`
  takes the file as `application/octet-stream`. The spec tool cannot
  give one operation both `text/csv` and a binary body, and an upload
  the user chose as Mailchimp's needs no guessing. The import page has a
  second card, "From Mailchimp". The other steps are an import's own.
- **ZIP or CSV, told apart by bytes.** `?filename=` is the file's own
  name, read only for a lone CSV's kind and not kept. A lone CSV's kind
  comes from the unsubscribed and cleaned files' own columns, or else
  from its name. Without one, its people are of kind unknown and come
  in with no consent, and the page says to upload the ZIP or keep the
  file's name.
- **Which files.**
  - In a ZIP, a CSV whose name says a kind is read wherever it is,
    unless a folder in its path names SMS. Other files are counted as
    left out. macOS's `__MACOSX` entries are skipped silently.
  - Limits: 64 entries; 20 MB unpacked, counted as read whatever the
    entry claims; 10,000 people in all; 50 columns after the join.
  - A lone CSV must have an `Email Address` column. The `LEID` test was
    dropped, since a CSV the user chose as Mailchimp's needs no
    guessing.
- **Kept columns.** IP addresses, the location columns, the member
  rating and Mailchimp's ids are dropped when the files are joined, so
  they are never stored. The joined file keeps the times and adds
  `Mailchimp status`. The status, the times, `NOTES` and the
  unsubscribe and clean columns are suggested as "Leave out".
- **People already known are opted out as of the import, not at
  Mailchimp's time.**
  - Consent now is the latest change (decision 0013). An opt-out dated
    2024 would lose to any opt-in recorded since, such as an earlier
    spreadsheet import's "agreed to email" for everyone. That would
    break the issue's rule that someone who unsubscribed is never sent
    a mailing.
  - So the opt-out is recorded as now, with source `mailchimp`, through
    `contacts.OptOutByEmail`. Someone already opted out gets no second
    row.
  - Someone who really did opt in again in Writ after unsubscribing in
    Mailchimp is opted out too, and needs a new opt-in. This is the
    safe side.
  - People the import creates get Mailchimp's own time.
  - Each opt-out of a known person publishes `consent.changed`
    (decision 0059).
- **Times.** `2006-01-02 15:04:05` in UTC, RFC 3339, and a few shorter
  forms are read. A time ahead of now is unreadable.
  - A subscribed person's time is `CONFIRM_TIME`, or else `OPTIN_TIME`.
  - An unsubscribed person's time is `UNSUB_TIME`, or else
    `LAST_CHANGED`, or else the import's own time.
- **Suppression.**
  - `email_suppressions.reason` gains `imported`, and
    `messaging.SuppressImported` writes it.
  - An erased person's row is never read, so their address is never
    suppressed either.
  - A cleaned row is suppressed even when the row itself is skipped as
    a duplicate.
- **Addresses and tags for every import.** `address` and `tags` are
  targets of any import, not only Mailchimp's, and so are the headers
  "Tags" and "Étiquettes". Tag names may be separated by commas or by
  semicolons, so Writ's own export (decision 0020) brings its tags back
  when imported again.
  - A whole address beside any of its parts is refused (422, and the
    form says so).
  - An address that cannot be split, or that fails the address check,
    is left out. The person still comes in, and the check counts it
    (`addresses_unread`).
  - A tag name that is too long makes its row a problem.
  - A person gets at most 50 tags, the import's own first. Any more
    are left off without a count.
- **The check.** It reports `new_tags`, `addresses_unread` and
  `mailchimp`, counted over the rows among `ok`, duplicates included.
  Sending one consent for everyone with a Mailchimp import is 422.
- **Audit.** `import.committed` adds `source`, `opted_in`, `opted_out`,
  `known_opted_out` and `suppressed` for a Mailchimp import.
- **Tests.**
  - Unit tests on fictional files: the ZIP, the lone files, a crafted
    ZIP that unpacks past the limit, too many entries, too many people,
    a broken ZIP, kinds from names, times, addresses and tags.
  - An end-to-end test: upload, check counts, commit, consent histories
    with Mailchimp's time, a known person opted out, suppression, undo
    keeping both, the audit, and refusals, including a campaign
    refusing an office's file.
- **Not checked** against a real Mailchimp export (before-launch item),
  and not tried in a browser: the local database holds another branch's
  migrations.
