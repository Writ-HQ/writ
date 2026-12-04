# 0025: Scheduled posts with approval

Date: 2026-12-02

The roadmap's "scheduled publishing with approvals" (weeks 11–15), built
on the social inbox (decision 0024) and, like it, against a stand-in
for Meta. Built while the user was away; review it.

## What there is

- **Table `social_posts`** (migration 00027), owned by the social module,
  tenant-scoped under forced row-level security, with no DELETE for the
  application. API under `/v1/tenants/{tenant_id}/social-posts`.
- **A post** is text (up to 5,000 characters), an optional http or https
  link, a connected Facebook Page of the tenant, and an optional time to
  publish. No time means as soon as it is approved.
- **Facebook Pages only.** Instagram's API publishes only posts with a
  picture or video, which Writ cannot attach yet; a post to an Instagram
  account is refused, saying so. (Changed by decision 0034: posts now
  carry pictures, and go to Instagram too.)

## How a post moves

- draft → pending (submit) → scheduled (approve) → publishing → published,
  or failed. An owner or admin may also approve a draft directly.
- pending → draft (reject, with a note for the author).
- draft, pending, scheduled or failed → draft (any change).

- Staff write, change, submit and delete posts (`post.write`: owners,
  admins and staff). Owners and admins approve, or send a post back with
  a note saying why (`post.approve`). Volunteers see none of it.
- **Any change sends a post back to draft and forgets its approval**, so
  what is published is always exactly what was approved. A published post
  cannot be changed; one being published cannot be changed or deleted.
- An owner or admin may approve a draft directly, including their own:
  one person's approval is enough. Whether some tenants want a second
  person is in docs/before-launch.md.
- Approving a post whose time has passed is refused (`422`): choose a new
  time, or none. Approving one for a disconnected Page is refused (`409`).

## Publishing

Approving queues a River job in the same transaction, scheduled for the
post's time. The job names the tenant, the post and the approval (its
time), and nothing else. It publishes only if the post is still
scheduled under that approval: a post changed and approved again has a
new job, and the old one does nothing, so two jobs never publish one
post. A job that runs early (a worker's clock behind the database's)
waits until the time rather than finishing unpublished.

As with replies, a post is published at most once: the job marks it
`publishing` before calling Meta, and one found still `publishing` (a
worker stopped mid-call) is marked failed (`unknown`), not tried again.
Meta refusing it marks it failed (`rejected`); a Page disconnected since
approval marks it failed (`disconnected`). Changing a failed post makes it
a draft, to be approved again. Publishing and failing are audited with
the approver as the actor.

## Deleting

Deleting takes a post out of Writ and stops it being published; it does
not remove a published post from Facebook. Deleted posts are kept for the
same 90 days as deleted people and cases, then `purge retention` removes
them. Posts are the Page's words, not anyone's personal data, so erasing
a person does not touch them.

## Not done

- Publishing through the real Graph API (`pages_manage_posts` and App
  Review), with the rest of Writ's Meta app (docs/before-launch.md).
- Pictures and video, and so Instagram.
- Changing or deleting a post on Facebook after it is published.
- A rule that someone other than the author approves.
- Any rule about what an office may post, or when (such as during an
  election period); see docs/before-launch.md.
- The screens in the web app.

## Later: order and who sent a post back (2026-12-03)

- `GET .../social-posts?order=scheduled` lists the next to go out first:
  posts with no time (they go as soon as they are approved), then by
  `scheduled_for`, soonest first, ties by id. The cursor is still a post
  id; the next page starts after where that post is now. The default,
  `newest`, is unchanged. The web app uses it for the Waiting for
  approval and Scheduled tabs, instead of sorting one page in the browser.
- Sending a post back records `sent_back_by` and `sent_back_at` with the
  note (migration 00031); asking for approval again, or approving, clears
  all three. A note written before the migration has no author or time,
  and the screens fall back to "Sent back:".

## Update 2026-12-03

- With `order=scheduled` the cursor now carries the last post's
  `scheduled_for` (or that it had none) with its id, as they were when
  the page was read: opaque base64url of the id and the time in
  microseconds, no personal data. Editing a post moves it, so a cursor
  that was only an id made the next page start from the post's new
  place: moved to next month, everything in between was skipped. The
  next page now starts where the last one ended; a post moved or deleted
  between pages skips and repeats nothing else.
- `newest` keeps its id cursor, which never moves, and cursors it gave
  before still work. A cursor from one order is refused with the other,
  and so are `order=scheduled` cursors given before this change: 400
  `invalid_cursor`. Only a page-2-or-later address saved before the
  change is affected: the web app shows its load error there, and the
  first page works as before.
- A cursor naming no post of the tenant (another tenant's, or none) is
  refused with 400 `invalid_cursor` rather than giving an empty page;
  both are refused the same way, so it tells nothing. A deleted post's
  cursor still works.

## Later: pictures and Instagram (2026-12-04)

Posts carry pictures, and Instagram accounts can be posted to: see
decision 0034, which also describes how the publishing job keeps "at most
once" across Instagram's two steps.
