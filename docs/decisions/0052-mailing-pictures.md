# 0052: A picture in mailings, and results in plain words

Date: 2026-12-10

Part three of issue #126 (email that people want to send). Templates
(decision 0050) and scheduled sends (decision 0051) came first.

## What changed

- **One picture per mailing.** A draft takes a JPEG or PNG (PUT, GET and
  DELETE /v1/tenants/{tenant_id}/mailings/{mailing_id}/picture,
  mailing.write: owners, admins and staff). It is cleaned like a post
  picture (decision 0034: type read from its bytes, at most 8 MB and 25
  megapixels, turned upright, kept as a fresh JPEG without EXIF or GPS),
  then fitted within 1,200 × 1,600 pixels, since every recipient gets a
  copy. It is kept under tenants/<tenant>/mailings/<id>.jpg, which the
  database checks (mailings_picture_key_is_its_own).
- **Inside the email, never linked.** The send and test jobs attach the
  picture to each message (multipart/related, `cid:picture@writ`) and
  show it above the words, at most 600 pixels wide. Nothing is fetched
  when someone opens the email, so it cannot count opens; this keeps
  decision 0044's promise. The cost is a larger message; the fitting
  keeps it to a few hundred kilobytes.
- **Described in each language.** `picture_alt` (en, fr; one line, at
  most 300 characters) is set with PATCH like the rest of the draft and
  stays when the picture is replaced or removed. A bilingual email's alt
  text joins both languages.
- **Only a draft changes.** Changing the picture of a mailing that is
  scheduled, sending or sent is 409. A sent mailing keeps its picture,
  so the page can show what went out. Replacing a picture deletes the
  old file. Deleting a draft deletes its file once the change is
  committed.
- **Web.** A Picture card under the draft editor (upload, preview,
  remove, descriptions). The browser loads the picture through
  /[locale]/app/email/[id]/picture, as it does post pictures. A sent
  mailing shows the picture with its words.
- **Results in plain words.** Above the counts, the results panel says
  what the mail provider reported: how many of those sent were
  delivered, then only what happened (bounced and marked as spam, which
  Writ will not email again, unsubscribed, clicked). If nothing has been
  reported, it says so once.

## Not done

- Templates do not carry a picture. A mailing made from a template
  starts without one.
- One picture per mailing, always at the top. Pictures between
  paragraphs would need a richer body than plain text.
- No storage lifecycle rule: picture files go when their draft is
  deleted, and those of sent mailings stay with them.
