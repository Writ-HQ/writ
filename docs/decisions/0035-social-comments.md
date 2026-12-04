# 0035: Comments in the social inbox

Date: 2026-12-04

Constituents comment on a Page's and an Instagram account's posts far
more than they message it, and the inbox (decision 0024) had messages
only. Issue #85. Written before Writ has a Meta app: nothing here has run
against Meta (see "Not verified").

## What there is

- **Comments arrive by the same signed webhook** (`POST
  /v1/webhooks/meta`), as `changes` beside `messaging`: the Page's
  `feed` field (`item: comment`, verbs `add`, `edited`, `remove`, `hide`,
  `unhide`; posts, reactions and the rest are ignored) and the Instagram
  account's `comments` field (new comments only: Meta documents no edits
  or removals for it; `live_comments` is ignored, since live comments
  cannot be replied to or hidden). They are routed by
  `find_social_account` exactly as messages are, and recorded in the
  same request: the payload holds who commented (id and name, or
  Instagram username), the text and the post, so nothing is fetched while
  Meta waits. Recording is idempotent (unique on the account and Meta's
  comment id). A comment with no `from` or no post is dropped: there is
  no thread to put it in.
- **A comment thread is one person's comments on one post**, a row of
  `social_threads` with `kind = 'comments'` and the post's id (and, on
  Facebook, its address when Meta gives it). Its comments, and the
  Page's public replies, are in `social_comments` (migration 00040).
- **The Page's own comments.** One that answers a comment Writ has goes
  into that comment's thread as the Page's (`out`, `sent`); if it is a
  reply sent through Writ whose id the worker has not yet recorded, it is
  matched to it (same account, being sent, same text), as message echoes
  are. The Page's comments on its own posts, answering no one, are not
  anyone's thread and are ignored.
- **Edits and removals.** An edit replaces the text, sets `edited_at`
  and marks the thread unread. A comment removed on Meta (by its author,
  or deleted through Writ) loses its text in Writ at once; the row stays
  as the record that there was one. A comment hidden or shown on Meta,
  in Meta's own tools too, is recorded (`hidden`).

## Why one thread per person per post

The choices were a thread per post (everyone's comments on it), a
thread per person (all their comments), or one per person per post.

- **Per person per post** is what the team acts on: one constituent's
  question under one announcement. It can be linked to one of the
  tenant's people by hand, as conversations are (`PATCH`, merge hooks,
  `person_id` filter), done or open, read or unread, without dragging in
  everyone else who commented. A thread per post would hold many people,
  so it could not be linked to one, and erasing a person would mean
  cutting comments out of a shared thread.
- **Not per person across posts**, because a comment only makes sense
  under its post, and the person's id on comments is not known to match
  the one on their messages (Meta's ids are app- and Page-scoped), so
  comments and messages are not merged into one thread either.
- Replies between commenters (B answering A) go into B's thread, with
  Meta's parent id kept on the comment.

Comment threads reuse `social_threads` rather than a table of their own,
so linking, triage, deleting, merging (`MovePersonThreads`), the purges
and the inbox's order and cursor work unchanged; a check keeps a post id
on comment threads only, and the unique index for one conversation per
person per account now applies to conversations only, with another for
one comment thread per person per post.

## The API

- `GET .../social-threads?kind=messages|comments` (default both). Every
  thread carries `kind`, `post_id` and `post_url`; `reply_until` is null
  for comments (Meta has no 24-hour window for them).
- `GET .../social-threads/{id}/comments`: newest first, cursor an id.
  `404` on a conversation, and `.../messages` is `404` on a comment
  thread (as is replying there with a message).
- `POST .../social-threads/{id}/comments` with `reply_to` (one of the
  person's comments in this thread) and `text`: a **public** reply,
  `202`, queued in the same transaction, audited
  (`social_comment.replied`, ids and the platform only), and sent by a
  River job (`social.comment_reply`, tenant and comment ids only) **at
  most once**, as message replies are: one a worker started and did not
  finish is marked failed `unknown`, never sent twice; Meta asking Writ to
  slow down puts it back. `409 comment_unavailable` (new code) for a
  comment removed, or hidden on Instagram (which refuses replies to
  hidden comments); `409 conflict` when the account is disconnected.
- `POST .../social-threads/{id}/comments/{comment_id}/moderation` with
  `action` `hide`, `unhide` or `delete`: `202`, the comment's
  `moderation` says what is waiting, a River job
  (`social.moderate_comment`) does it, and `moderation_failure` says why
  the last one failed (`rejected`, `disconnected`, `unknown`). Hiding and
  showing again may be repeated, and deleting a comment already gone
  counts as deleted (Meta's code 100, subcode 33), so these jobs are
  simply retried (five attempts) rather than kept to at most once. Audited
  as `social_comment.hidden`, `.unhidden`, `.deleted`.
- **Who may:** reading and replying are `inbox.read` and `inbox.reply`
  (owners, admins, staff), as for messages. **Hiding** is `inbox.reply`
  too: abusive comments on an office's Page need hiding at once, by
  whoever is working the inbox. **Deleting** removes a constituent's
  public speech for good, so it is `social.manage` (owners and admins).
  Only the person's comments are hidden or deleted; the Page's own
  replies are managed on Meta. Volunteers see none of it.
- **The unread count.** `GET .../inbox-summary` returns `unread` (what
  the sidebar shows), which **includes comments**, and `messages` and
  `comments`, how many of each. A new comment or an edit to one makes
  the thread unread like a new message; a reply marks it read. Counting
  comments in the badge is the point: they are most of what people send.
- **Token failures** mark the account as needing to be connected again
  (`needs_reconnect_since`, decision 0029), from replies and from
  moderation alike; a call that works clears it.

## Meta

- `social.Meta` gains `ReplyComment`, `HideComment` and `DeleteComment`;
  the stand-in writes each to a file; `social.Graph` calls `POST
  /{comment-id}/comments` (Facebook) or `POST /{ig-comment-id}/replies`
  (Instagram) with `message`, `POST /{comment-id}` with `is_hidden`
  (Facebook) or `hide` (Instagram), and `DELETE /{comment-id}`, all with
  the Page's token and `appsecret_proof`. Errors map as in decision 0029.
- **Webhook fields.** Pages are now subscribed to `feed` as well
  (`subscribed_apps`). The app's dashboard needs `feed` on the Page
  object and `comments` on the Instagram object. Pages connected before
  this must be connected again.
- **Permissions** (Meta's permissions reference, the Page webhook and
  Instagram webhook field references): `pages_read_user_content` (read
  people's comments on the Page, and the feed webhook's comment details),
  `pages_manage_engagement` (reply to, hide and delete comments on the
  Page), `instagram_manage_comments` (read, reply to, hide and delete
  comments on the Instagram account; Meta's field table lists it with
  `instagram_basic`, `pages_manage_metadata`, `pages_read_engagement` and
  `pages_show_list`, which Writ already asks for). Added to
  `social.Permissions` and the web app's `META_SCOPES` (a test pins them
  equal) and to App Review in docs/before-launch.md.

## Privacy, erasure and retention

Comments are public on Meta, but Writ's copy is personal information like
any message, and can be about the person (health, immigration, money).

- **No text in logs; audit events hold ids and the platform only.**
- **Erasing a person** (`purge erase`, decision 0021) removes their
  linked threads, conversations and comment threads alike, with their
  messages and comments, **and every other comment thread of the same
  commenter on the same account**, linked or not: the commenter's id ties
  them to the person as surely as the link does. Purging a deleted person
  after 90 days does the same.
- **What erasure cannot do.** Writ cannot delete a person's comments
  from Facebook or Instagram: they are the person's own, on the Page.
  Erasure removes Writ's copy; the office can delete or hide the comments
  on Meta through Writ first if the person asks for that too. No
  fingerprints are kept for comments: Writ never links a comment to a
  person by itself, so a new comment from the same Meta account arrives
  in a new, unlinked thread, as a new message does; nothing re-links. A
  fingerprint would only serve to drop the person's future public
  comments on the tenant's own Page, which the team needs to see (and
  moderate).
- **Deleting a thread** (owners and admins) works for comment threads as
  for conversations; `purge retention` removes it, with its comments,
  the next day.
- **Retention.** Consistent with conversations: a comment thread stays
  until it is deleted, or its person is erased or purged; removed
  comments keep no text. The proposal for the lawyer (docs/before-launch.md,
  with conversations): remove unlinked conversations and comment threads
  with no activity for two years, the audit log's period. Not enforced
  until confirmed.
- **Merging people** moves comment threads through the existing merge
  hook.
- Tables: `social_comments` is tenant-scoped under forced row-level
  security, with no DELETE for the application (only `purge`, as
  writ_owner while purging), composite foreign keys to its thread,
  account and replied-to comment in the same tenant; tested for
  cross-tenant reads and writes, erasure and retention.

## The web app

The inbox has Everything / Messages / Comments beside open and done
(`?kind=` in the URL). A comment thread's page lists the comments oldest
first with the Page's replies, a link to the post on Facebook when Meta
gave one, and, per comment, **Reply in public** (the box says plainly
that everyone who can see the post can read it, and to ask for a message
for anything private), Hide or Show again, and Delete (owners and admins,
after a confirmation). Both languages.

## Not verified

Nothing here has run against Meta; see the "Comments go through the real
Graph API" item in docs/before-launch.md for what to check on staging.
In particular: whether `from` is present on feed comments with
`pages_read_user_content`; whether Instagram sends edits, removals or the
account's own replies; the exact reply edge for a reply to a reply on
Facebook; and whether Instagram moderation needs `ads_management` or
`ads_read` for Page roles that come through a business portfolio.

## Sources

Read on 2026-12-04 at developers.facebook.com: Webhooks for Pages (the
`feed` field and its `value`), Instagram Platform webhooks overview,
webhook notification examples and fields/permissions table (`comments`,
`live_comments`), IG Comment reference (hide, delete) and its `replies`
edge, Graph API Comment reference (`is_hidden`, delete), Pages API
comments and mentions, and the permissions reference
(`pages_manage_engagement`, `pages_read_user_content`,
`pages_read_engagement`, `instagram_manage_comments`).
