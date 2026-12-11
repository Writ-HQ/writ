# 0045: Landing pages from signup forms

Date: 2026-12-09

The roadmap's "landing pages" (weeks 8–10). Rather than a page builder, a
signup form (decision 0023) becomes the landing page: one page per
campaign ask, with room to say why.

## What changed

- **Longer introduction.** Up to 8,000 characters in each language (was
  2,000), still plain text with blank lines between paragraphs. No
  formatting, links or HTML: nothing typed by a tenant becomes markup.
- **A thank-you message** (`thanks`, up to 1,000 characters per language),
  shown on the confirmation page after Writ's own words, in the language
  the person signed up in. It is not on the public form, so it cannot be
  read without confirming.
- **A picture** at the top of the page (migration 00045):
  - `PUT /v1/tenants/{tenant_id}/signup-forms/{form_id}/picture` with the
    bytes; `DELETE` takes it away. Owners and admins (`form.manage`);
    recorded as `signup_form.updated` with `picture: added|removed`.
  - Read the same way as pictures for posts (decision 0034,
    `social.CleanPicture`): JPEG or PNG by its bytes, at most 8 MB and 25
    megapixels, kept as a fresh JPEG without EXIF or GPS under
    `tenants/<tenant>/forms/<picture id>.jpg`. The database checks the key
    (`signup_forms_picture_key_is_its_own`).
  - A new picture replaces the old one, whose file is deleted after the
    row no longer names it.
  - Described in each language (`picture_alt`, up to 300 characters, one
    line). Empty means the picture is decoration and gets `alt=""`.
  - **Public**: `GET /v1/signup-form/picture?key=` answers for open forms
    only, `303` to a five-minute presigned link (as downloads, decision
    0032), or the bytes from a folder store; `404` for a closed form, a
    missing one, or one without a picture. Never from a public bucket.
    `v=<picture id>` in the address makes a new picture a new address.
- **An embed snippet.** The form's page in the app has, for each
  language, an `<iframe>` of `/{locale}/forms/{key}/embed` to paste into
  the tenant's own website: the same form, without the page around it.
  Only that path may be framed by any site (`frame-ancestors *`); the
  form's own page and the confirmation page now refuse framing, since a
  framed confirm button could be clicked by a trick. Embedding is safe
  for the tenant: nothing counts until the person confirms from email.

## Purge

`purge retention` deletes the picture file of a form deleted more than
90 days ago and clears it from the form, which stays deleted (added
2026-12-11, issue #167).

## Not done

- No page builder, sections, colours or custom domains. If tenants ask,
  that is a separate decision.
- The picture is not resized for small screens; at most 8 MB, it is
  shown as kept.
