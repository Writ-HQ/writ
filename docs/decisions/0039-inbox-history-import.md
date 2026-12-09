# 0039: Importing a Facebook Page's earlier conversations

Date: 2026-12-09

Until now, the inbox started empty when a Page was connected. It held
only what arrived by webhook after that (decision 0024). An office
connecting its Page has weeks of constituents' Messenger conversations it
still needs to answer or refer back to. Approved by the product owner.
Written before Writ has a Meta app: it was tested against a fake Graph
API and the stand-in, and the real checks are in
docs/runbooks/meta-facebook-test.md.

Facebook Page messages only. Instagram's conversations come later: Meta
lets only apps owned by a verified business read them (Conversations
API, Instagram Messaging). Writ does not connect to WhatsApp.

## What there is

- **When.** Connecting a Facebook Page queues a River job,
  `social.history` (tenant and account ids only), in the connect's own
  transaction. This happens the first time the Page is connected to the
  workspace, and again on a later connect if the last import failed. It
  is never repeated after it is done.
- **How much.** The Page's **100 most recently active conversations**
  (`social.HistoryConversations`), each with its **20 most recent
  messages** (`social.HistoryMessages`). The limit of 20 is Meta's:
  Meta gives the details of a conversation's 20 most recent messages
  only, and asking for an older one is an error. Meta offers no paging
  by time on the conversations list, so "the most recent 100" is what
  can be bounded.
- **As the webhook would.** The same participant ids (page-scoped), the
  same conversation per person, the same routing (only inside the
  tenant that connected the Page). The person's messages are recorded as
  received and the Page's as sent. Attachments are kept as kinds only
  (`image`, `video`, `file`). Times come from Meta's `created_time`. The
  person's name comes from the conversation's participants; if Meta
  gives none, the existing name lookup job is queued.
- **On the account.** `history_import` (`pending`, `done`, `failed`,
  `skipped`, or null when none was asked for), `history_imported_at`,
  and `history_conversations` and `history_messages` (migration 00043).
  These are in the API's `SocialAccount`, and the Connected accounts
  page says which (both languages).
- **Audit.** `social_account.history_imported`, as the system, holds the
  outcome and the two counts. It holds no names and no text.

## No duplicates, and safe with live webhooks

A message is unique per account and Meta id (`social_messages_once`,
decision 0024). The import inserts with the same `ON CONFLICT DO
NOTHING` as the webhook, so:

- a message the webhook brought before the import is not repeated;
- an imported message that Meta delivers again by webhook is not
  repeated, and it does not mark the conversation unread, because only a
  message actually added does that;
- running the import again adds nothing.

A Page message that matches a reply Writ is still sending (same text,
no Meta id yet) is matched to it, as message echoes are.

All of this relies on **the Graph API's message `id` being the
webhook's `mid`**. Meta's documentation implies this but does not state
it. It is the first check in the runbook.

## Retries, and resuming without redoing

Each imported conversation is marked
(`social_threads.history_imported_at`), so a retried job passes over it
without asking Meta again. Errors are handled as elsewhere in the module
(decision 0029):

- Meta asking Writ to slow down (codes 4, 17, 32, 613, 80006 and so on),
  or not answering, leaves the import pending. The job returns the
  error and River tries again with backoff, up to 8 attempts. After the
  last one the import is marked failed.
- A token Meta no longer accepts marks the account as needing to be
  connected again (`needs_reconnect_since`) and fails the import.
- Any other refusal (a permission missing) fails it.
- Connecting the Page again tries a failed import again.
- The job has 15 minutes per attempt.

If Meta refuses the one-call form (the conversation's `messages` field
with each message's fields), the client lists the message ids and asks
for each message separately. It leaves out a message Meta refuses
(older than the 20, or deleted) and keeps the rest.

## Read or unread

A conversation the import **starts** is open and unread only if the
person wrote last and Meta still allows a reply, that is, less than 24
hours ago. Otherwise it arrives **done and read**.

- History must not flood the inbox or the badge. A hundred old
  conversations marked unread would bury the ones that need an answer.
- A person whose message is still answerable may be waiting. Marking
  that conversation unread puts it in front of the team, and a reply from
  Writ is still possible.
- If the Page answered last, or more than 24 hours have passed, Writ
  cannot reply anyway (Meta's window). The conversation is a record, and
  any new message reopens it, as always.

A conversation the **webhook** started before the import is left as the
team has it. The import only adds the earlier messages and moves
`last_message_at` and `last_inbound_at` forward if the history has later
ones.

## Privacy and office/campaign separation

- **Another workspace's history is not imported.** If any other tenant
  has ever had the Page (accounts are never deleted), the import is
  `skipped`. What was written to the Page then belongs to that workspace
  (decision 0024): an office that lets its Page go does not hand its
  constituents' conversations to the campaign that connects it next
  (decision 0008). The check is the `social_account_held_elsewhere`
  SECURITY DEFINER function, in the manner of `find_social_account`: it
  answers yes or no and reads only that account's rows.
- **A deleted conversation is not brought back.** If the team deleted
  the conversation with someone (for a person who asked to be forgotten),
  the import passes over that person. Writ keeps no fingerprint of a
  purged conversation, so a Page connected before this change, whose
  conversations were deleted and purged, could have them imported on its
  next connect. No deployed environment has had a Page connected, so no
  such Page exists.
- No message text, names or tokens are logged. Errors name Meta's code,
  subcode and trace id only.

## The stand-in

`StandIn` gives every Page the same three fictional conversations, with
ids made from the Page's id: one recent and unread, two older. Local
stand-in mode (`SOCIAL_DIR`) therefore shows imported history. The
end-to-end tests use them through a recording double that gives history
only to the Pages a test asks for.

## Meta

`social.Meta` gains `Conversations(page, limit)` and
`ConversationMessages(page, conversation, limit)`. `social.Graph` calls:

- `GET /{page-id}/conversations?platform=messenger&fields=id,updated_time,participants&limit=…`,
  following `paging.cursors.after` while `paging.next` is given, up to
  the limit;
- `GET /{conversation-id}?fields=messages.limit(20){id,created_time,from,to,message,attachments}`,
  or `GET /{message-id}?fields=…` for each message when that is refused.

Both use the Page token with `appsecret_proof`, and errors map as in
decision 0029. They need a token from someone who can do the MESSAGING
task, with `pages_manage_metadata`, `pages_read_engagement` and
`pages_messaging`, which Writ already asks for. In Development mode
(Standard Access) this works for people with a role on the app. Real
customers need Advanced Access (App Review, docs/before-launch.md).
Conversations in the Requests folder that have been inactive for 30
days are not returned by Meta.

## Not verified against Meta

See the runbook. In particular: that the Graph message id equals the
webhook `mid`; the field-expansion syntax; whether `updated_time` and
`created_time` are ISO 8601 or Unix seconds (both are read); attachment
shapes (an audio message is recorded as `file`, not `audio` as the
webhook records it); and whether `participants` carries names without
the Business Asset User Profile Access feature.

## Sources

Read on 2026-12-09 at developers.facebook.com: Messenger Platform
Conversations API (permissions, tasks, the 20-message limit, Advanced
Access); Graph API reference for Page conversations (`platform`,
`user_id`, "time-based pagination is not available", error codes),
Conversation (`participants`, `updated_time`, `messages`) and Message
(`id`, `created_time`, `from`, `to`, `message`, `attachments`).
