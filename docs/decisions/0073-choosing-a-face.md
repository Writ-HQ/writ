# 0073: Choosing your own face

Date: 2026-12-12

Follows decision 0071. Everyone already had a drawn face, picked from
their user id among the 30 people in the `@winkfold/avatars` profiles
pack. Now a person may choose any of the package's 118 drawings instead.

## Decision

- **The profile page opens a window with every face**, in three tabs:
  women (12), men (18) and characters (88: the pack's cat and dog, and
  the doodles, blocks, bloom, stamps and pixels packs). The people were
  sorted by how they are drawn, since the package does not tag them;
  anyone may choose any face. The sets are in
  web/src/components/dashboard/avatars.ts, and a test fails if they
  differ from the package's.
- **The choice is stored on the account**, so it follows the person to
  every device: `users.avatar` (migration 00083), set or cleared with
  PUT /v1/me/avatar and returned as `avatar` on GET /v1/me. The API
  checks the shape only (a pack and a name; the database checks it too).
  Which faces exist is the web app's business. It shows the default face
  for an id it does not know, so a package update cannot leave anyone
  blank. API keys cannot call it.
- **The default face does not change.** It is still picked from the
  user's id among the same 30 people, in the same order. A test pins
  that. A chosen person keeps the pale background picked for them; the
  other packs bring their own colours.
- **Only the faces in use are loaded.** The profiles pack is always
  loaded, as before. Another pack loads only when it is someone's face
  or its tab is open in the window.
- **Not personal data.** The id names a drawing, never a photo. Uploaded
  pictures stay out (decision 0071).
