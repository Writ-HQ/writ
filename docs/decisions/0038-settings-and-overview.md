# 0038: Workspace settings, and one overview for the app and the preview

Date: 2026-12-09

The API has let owners and admins define custom fields (0014), rename
and delete tags (0012) and rename case topics (0015), but the web app
had no screen for any of it: fields could be filled in but not made.
Separately, the public preview (the dashboard framed in the landing
page's hero) had its own overview, which showed things Writ does not do:
case statuses it does not have, follower counts, an average time to
resolve, and a twelve-month chart.

## Decisions

- **Settings holds what a workspace's records are organised by.** For
  owners and admins (field.manage, tag.manage, topic.manage), Settings
  has three more sections after the time zone and team: Custom fields
  (add, rename, change a choice field's choices, delete; a field's kind
  is fixed), Tags (rename, delete; new tags are still made in Contacts),
  and Case topics (add, rename, delete). An index at the top links to
  each. Email settings stay with Email and social accounts with the
  Inbox, where they are used.
- **Topics are managed in one place.** Casework's Topics button now
  opens Settings at its topics, in place of a dialog of its own.
- **A 409 is worded where it happens.** useAction takes words for an
  error code: on a name or label, `conflict` means the name is in use
  (or, for fields, the workspace has 50 or someone has a removed
  choice), not that someone else changed it at the same time.
- **The overview shows the inbox and the next posts.** Beside Today and
  the week's cases: unread conversations and comment threads (from
  inbox-summary, for inbox.read) and the next three scheduled posts
  with their accounts (post.write).
- **The preview is the app's overview.** /[locale]/preview renders the
  same WorkspaceOverview with fictional data in the API's shape
  (src/components/dashboard/data.ts), so it can only show what the app
  shows. Its post times are counted from the current hour and the page
  is rebuilt hourly, so they never fall in the past. The old preview
  overview, its chart and its range picker are gone.
- **Creating a workspace has a page of its own** (/app/new-workspace,
  platform admins only). Someone in no workspace sees the welcome
  screen with a button to it, not the form; the workspace menu in the
  top bar links to it too, and Settings no longer carries the form.
