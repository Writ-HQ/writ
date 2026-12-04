# 0034: Pictures on posts, and Instagram publishing

Date: 2026-12-04

Scheduled posts (decision 0025) were text for Facebook Pages only,
because Instagram publishes only posts with a picture or video. Import and
export files are now in S3 (decision 0032), so pictures can be kept the
same way. Issue #84. Written before Writ has a Meta app: nothing here has
run against Meta or real AWS (see "Not verified").

## Uploading a picture

- **`POST /v1/tenants/{tenant_id}/social-media`**, the body the picture
  itself (`application/octet-stream`). Owners, admins and staff
  (`post.write`). It goes through the API, not a presigned upload, for the
  reason in decision 0032: the API checks it before it is kept.
- **JPEG or PNG, told by the first bytes** (`FF D8 FF`, or PNG's eight-byte
  signature). The name and the Content-Type are ignored. GIF, WebP, HEIC
  and the rest are refused (`422`, field `file`).
- **At most 8 MB** (Instagram's limit; Facebook's is 10), read with one
  byte to spare so a larger body is never read whole, **and at most 25
  megapixels**. The size in pixels is read from the header first
  (`image.DecodeConfig`), so a small file that claims a huge picture is
  refused before any pixel is decoded.
- **Writ keeps a fresh JPEG of it, never the upload.** The picture is
  decoded whole and encoded again (quality 90), so only its pixels are
  kept. This is how metadata is handled:

  **EXIF is stripped, not refused.** Phone photos almost always carry
  EXIF, often with the GPS position where they were taken: a photo of a
  constituent at their door, sent to an office, can say where they live.
  Refusing such photos would refuse most photos and push staff to tools
  that keep the location. Re-encoding drops EXIF (GPS, camera, times,
  owner names), XMP, IPTC, comments, thumbnails and anything appended
  after the image, so none of it is stored or ever reaches Meta. EXIF's
  orientation is the one tag read: the pixels are turned as it says
  first, so the photo stays upright without it. The colour profile goes
  too (a wide-gamut photo looks a little flatter; Instagram converts to
  sRGB anyway). A PNG's transparency is drawn over white.

  **Everything becomes JPEG.** Instagram takes JPEG only; storing one JPEG
  for both platforms means a picture never needs converting at publishing
  time, and a picture uploaded for Facebook can be moved to Instagram.
  The cost is JPEG's look for sharp graphics; both platforms re-encode
  what they are given anyway.
- **Stored under `tenants/<tenant>/media/<id>.jpg`** through `files.Store`,
  tagged `kind=media`. `files` accepts that key shape only (a `.png` or
  any other folder is refused), and the row's `file_key` is checked by
  migration 00039 as for imports and exports, so a row can only point at
  its own file in its own tenant's folder. The file is written first,
  then the row; if the row fails, the file is deleted.
- **`social_media`** (migration 00039): tenant-scoped, forced row-level
  security, no DELETE for the application, composite foreign key to the
  post with the tenant, so a picture can only be on a post of its own
  tenant. Recorded in the audit log as `social_media.uploaded`, with its
  size and pixels only.
- **`GET .../social-media/{id}/file`** answers `303` with a five-minute
  presigned link that shows the picture (no `Content-Disposition`), or the
  JPEG itself with files in a folder. The web app's route
  `/[locale]/app/posts/media/[id]` sends the browser there, as exports do,
  so the token stays on the server.

## Pictures on a post

- A post has up to ten pictures, in order (`pictures` on create and
  update; on update the list replaces the post's, an empty list removes
  them). Each may have alternative text, up to 1,000 characters
  (Instagram's limit), written in the post's language or both languages,
  like the post. Response posts carry `pictures` with each picture's id,
  text and size.
- A picture belongs to one post at a time. A picture id the tenant does
  not have (another tenant's included, which row-level security hides) or
  that is on another post is refused (`422`, field `pictures`), the same
  way.
- A picture taken off a post, or never attached, is **loose**. `purge
  retention` removes loose pictures a day after they became loose (row and
  file), and the pictures of deleted posts when those posts are removed
  after 90 days. A published post keeps its pictures, so the post page can
  show what went out.
- Erasing a person (decision 0021) does not look at pictures: Writ cannot
  tell who is in one. A picture leaves Writ a day after it is taken off a
  post that can still be changed, or 90 days after its post is deleted.
- Changing pictures is a change: the post goes back to draft, as in
  decision 0025. The approval flow is otherwise unchanged.
- **Links.** A photo post has no link of its own on either platform, so a
  post's link is added at the end of its text as the caption. On
  Instagram it cannot be clicked; the form says so.

## Instagram's rules

Checked on create, on update and again on approve (`422`):

- at least one picture;
- each between 4:5 and 1.91:1 (Instagram's image reference);
- the caption, with the link, at most 2,200 characters, 30 hashtags and
  20 @mentions.

Pictures narrower than 320 or wider than 1,440 pixels are scaled by
Instagram, so they are not refused. Carousels are cropped by Instagram to
the first picture's shape.

## Publishing

`social.Meta` changed: `Publish(ctx, PostTarget, OutgoingPost)` publishes
on either platform, and two methods were added for Instagram, `Prepare`
and `ContainerStatus`. `OutgoingPicture` carries a link and alternative
text; links are made by the worker (`PublishWorker.Files`) from the file
store, valid for **30 minutes** (`PictureLinkLifetime`): Facebook fetches
during the call, Instagram while it makes the container, which Writ waits
for at most ten minutes. Never a public bucket: the link is a SigV4
presigned GET on the private bucket, in ca-central-1.

- **Facebook, one picture:** `POST /{page-id}/photos` with `url`,
  `caption` and `alt_text_custom`. Meta answers with the photo's id and
  the post's; the post's is kept.
- **Facebook, several:** each picture `POST /{page-id}/photos` with
  `published=false` (and its `alt_text_custom`), then one
  `POST /{page-id}/feed` with `message` and `attached_media[i]`
  (`{"media_fbid": ...}`). Unpublished photos left by a failure are
  removed by Meta after about a day.
- **Instagram, one picture:** `POST /{ig-user-id}/media` with `image_url`,
  `caption` and `alt_text`.
- **Instagram, several: a carousel** (Meta allows up to 20; Writ ten).
  Each picture `POST /{ig-user-id}/media` with `image_url`,
  `is_carousel_item=true` and `alt_text` (no caption there: Instagram
  takes none), then `media_type=CAROUSEL`, `children` and `caption`.
  It was simple, so it is done.
- **Then** `GET /{container-id}?fields=status_code` until `FINISHED`, and
  `POST /{ig-user-id}/media_publish` with `creation_id`.
- **Errors.** Instagram's content-publishing errors that mean nothing was
  published are treated as `ErrThrottled` (tried again later): the 24-hour
  publishing limit (subcode 2207042), a container not ready (2207027) and
  one expired (2207020). Anything else follows decision 0029's table.
- A file store with no links (`FILES_DIR`, development) works with the
  stand-in only; the Graph client refuses a picture without a link
  (`rejected`), saying publishing pictures needs `FILES_BUCKET`.

### At most once, across Instagram's two steps

Decision 0025's rule stays: the one call that publishes (`Publish`) is
made only after the post is marked `publishing` in a committed
transaction, and a post found still `publishing` (a worker stopped
mid-call) is failed `unknown`, never published again.

For Instagram the job goes in steps, each starting from the post locked
and still `scheduled` under the job's approval:

1. **Prepare.** With no container kept, it makes one (outside any
   transaction), then keeps its id on the post (`social_posts.container_id`
   and `container_at`, migration 00039) if the post is still scheduled
   under that approval and has none. Making a container publishes
   nothing, so this step is safe to repeat: an error other than a refusal
   is tried again by River (a refusal, or the last attempt, fails the
   post `rejected`), and a container made by a run that stopped before
   keeping it is never published and expires after 24 hours.
2. **Check.** With a container kept, it asks its status. `IN_PROGRESS`:
   the job snoozes a minute (Meta's advice; snoozing does not use up an
   attempt), and after ten minutes the post fails `rejected`. `EXPIRED`:
   the container is forgotten and step 1 runs again. `ERROR`: failed
   `rejected`. `PUBLISHED` (not Writ's doing, since Writ marks before
   publishing): failed `unknown`, never published again.
3. **Publish.** `FINISHED`: in one transaction the post is checked to
   still hold that container and marked `publishing`; then
   `media_publish` is called with that container, once. Meta asking Writ
   to slow down (nothing published) puts the post back to `scheduled`
   with its container kept, and the retry checks and publishes the same
   container.

So a container is published at most once, by the one run that marked the
post; a retry never makes a second post. Any change to a post, and every
new approval, clears the container (`EditPost`, `ApprovePost`), so an old
job, or an old container, never publishes what was not approved. The
Facebook steps that publish nothing (unpublished photo uploads) run after
the mark, inside `Publish`; repeating them is harmless, but a run that
stops there fails the post `unknown` like any other.

## Permissions

`instagram_content_publish` is added to `social.Permissions` and the web
app's `META_SCOPES` (a Go test now reads the web app's list and checks the
two agree). Meta's content publishing page lists `instagram_basic`,
`instagram_content_publish` and `pages_read_engagement` (Writ asks for all
three), and **also `ads_management` and `ads_read` when the person's role
on the Page was granted through a business portfolio.** Writ does not ask
for those: they are ad permissions, a political tenant's App Review for
them is a separate question, and whether they are needed is to be seen on
staging (docs/before-launch.md). Facebook photo posts need nothing beyond
`pages_manage_posts`, `pages_read_engagement` and `pages_show_list`,
which Writ asks for already.

## Infrastructure

- The files bucket's lifecycle rules (Terraform, plan-tested only): no
  rule removes pictures, which live as long as a post has them, which S3
  cannot see. The catch-all rule that removed every file after 45 days
  (for files written without their tag) now only aborts unfinished
  multipart uploads: S3 has no filter for "untagged", and a rule for every
  file would delete pictures in use. Writ tags every file in the same
  request that writes it. Exports (2 days) and imports (45 days) keep
  their rules. Loose and purged pictures are removed by `purge retention`.
- Task roles: nothing new was needed. The API and worker already read,
  write and delete under `tenants/*` (pictures included), and the worker's
  read is what lets the links it signs work; the purge deletes. A plan
  test now pins that no rule expires pictures and that the API and worker
  have what pictures need.
- The web app's server actions now take 9 MB (`bodySizeLimit`), for an
  8 MB picture and the form around it.

## Web app

The post form attaches pictures (upload, preview, move up or down,
remove), each with a description for people who cannot see it, both
languages. Instagram accounts can be chosen, and the form says what
Instagram would refuse before sending (no picture, a picture's shape,
the caption). The post page shows the pictures and their descriptions,
and marks those without one. The needs-reconnect notice above the posts
now names Instagram accounts too, since posts go to them.

## Not verified

Nothing here has run against Meta or AWS: the Graph calls were written
from Meta's documentation and tested against a fake Graph API; the S3
links against a signer with fictional credentials. To confirm on staging
(docs/before-launch.md): that Meta fetches from the presigned links; the
container statuses and timings; the error codes above; that alternative
text shows; whether `ads_management` and `ads_read` are needed; that the
worker's temporary credentials outlast a half-hour link (a presigned
link stops working when the credentials that signed it expire).

## Sources

Read on 2026-12-04 at developers.facebook.com: Instagram Platform,
content publishing (Facebook Login: containers, carousels, status codes,
polling once a minute for at most five minutes, 24-hour expiry, the
publishing limit, permissions); IG User media reference (JPEG only, 8 MB,
4:5 to 1.91:1, 320 to 1,440 pixels wide, `alt_text` up to 1,000
characters for images and carousel items, caption 2,200 characters, 30
hashtags, 20 mentions, carousels up to 20); Instagram Graph API error
codes (2207042, 2207027, 2207020, 2207052, 2207009, 2207005); Page photos
reference (`url`, `caption`, `published`, `alt_text_custom`, 10 MB, the
multi-photo flow with `attached_media`).
