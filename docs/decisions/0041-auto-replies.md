# 0041: Auto-replies on Facebook and Instagram

Date: 2026-12-09

The sidebar's Auto-replies section was hidden until it had an API
(pull request 52). It now has one: an instant reply and an away message
per connected Page or Instagram account.

## What it does

- **Two auto-replies per account** (`social_auto_replies`, one row per
  account, made the first time it is saved; migration 00044):
  - the **instant reply**, sent once, when someone writes to the account
    for the first time (the webhook makes their conversation);
  - the **away message**, sent when someone writes outside the office's
    hours. When both apply, only the away message goes.
- **Hours** are ISO weekdays and an opening and closing time, on the
  tenant's clock (`tenants.LocationOf`, decision 0030). No hours past
  midnight. With no day chosen, the office is never open, so the away
  message answers every time.
- **Languages.** Each is written in English, French or both, at most 900
  characters each. Writ rarely knows a new sender's language, so both are
  sent together in one message, English first.
- **Limits.** A conversation gets at most one auto-reply a day
  (`social_threads.auto_replied_at`), and none for a message more than an
  hour old (Meta sends some again, late). It goes through the reply job,
  so it is sent only within Meta's 24 hours, at most once, like a
  teammate's reply. It is not sent when Meta is not set up on the server.
- **It does not answer for the team.** The conversation stays unread and
  open; the message is marked `auto_reply` (`instant` or `away`) and has
  no `sent_by`, and the web app labels it.
- **Who may:** everyone who reads the inbox sees the settings
  (`inbox.read`); owners and admins change them (`social.manage`). Saving
  is audited (`social_account.auto_replies_changed`, with what is on, not
  the texts); each auto-reply sent is audited as the system
  (`social_thread.auto_replied`).
- **API:** `GET` and `PUT /v1/tenants/{tenant_id}/social-accounts/{account_id}/auto-replies`.
- **Web:** the Auto-replies section (`/app/replies`) is back in the
  sidebar, for everyone who reads the inbox.

## Not done

- No keyword replies ("hours", "address"): Meta's own tools do that, and
  a wrong automatic answer to a constituent is worse than a late one.
- No replies to comments: those are public, and stay with the team.
- History imported when a Page is connected (decision 0039) never gets an
  auto-reply.
- Not checked against real Meta yet; see docs/before-launch.md.
