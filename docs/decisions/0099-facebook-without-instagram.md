# 0099: Connecting a Facebook Page without Instagram

Date: 2026-12-23. Changes how accounts are connected (decisions 0024,
0027 and 0029).

## Why

Writ's login dialog asked for every permission at once, Instagram's
included. An organisation with a Facebook Page and no Instagram account
could get stuck in Facebook's dialog: its Instagram step has nothing to
choose, and Continue stays greyed out (found on staging, 2026-12-19).

It also tied App Review together. A live app must not ask for a
permission Meta has not granted, so Facebook could not go live before
Instagram, which has not yet run against Meta.

## What there is

- **Two buttons** under Connected accounts: "Connect a Facebook Page",
  the first, and "Connect Facebook and Instagram". The first asks Meta
  for the permissions in `META_SCOPES` that are not Instagram's
  (`scopesFor`); the second asks for all of them.
- **The choice travels in the state cookie** that already ties Meta's
  answer to the browser and workspace, so Meta's answer cannot change it.
  A cookie without a choice counts as Facebook only.
- **`facebook_only` on the connect request.** With it the API does not
  ask Meta for the Pages' Instagram accounts (reading them needs
  `instagram_basic`) and connects none, even if Meta mentions one.
  Without it nothing changes, so older callers work as before.
- **`META_INSTAGRAM=false`** on the web app (Terraform's
  `meta.instagram`, true by default) hides the second button and refuses
  that choice, for the time when only Facebook's permissions are
  approved.

Connecting a Page only never disconnects its Instagram account: one
connected before stays as it was. To add Instagram later, use the second
button. An Instagram account whose access Meta stopped accepting is
connected again with the second button too.

## Not done

- It has not run against Meta. Try it with a Page that has no Instagram
  account.
- `business_management` is still asked for in both
  (runbooks/meta-app-review.md asks whether it is needed).
