# 0053: The getting-started checklist on Today

Date: 2026-12-09

A new workspace opened on an empty overview. Now owners and admins get a
short checklist on it until the workspace is set up. Issue #125; the
onboarding proposal (docs/proposals/onboarding.md) will choose which
items show from the answers to its questions.

## Decisions

- **Five items, in order:**
  1. `add_people`: done once the workspace holds a person.
  2. `invite_team`: done once anyone else is a member or has a pending
     invitation.
  3. `connect_social`: done once a Facebook Page or Instagram account is
     connected.
  4. `open_signup_form`: done once a signup form is open.
  5. `send_mailing`: done once a mailing is sending or sent.

  People come first: importing contacts is where Writ starts to be
  useful.
- **Each item is worked out from what exists,** so it ticks itself off
  and nothing about it is stored. `today` still owns no tables. It asks
  each module through its Go interface: contacts, tenants and social
  through their list methods (one row each); forms and messaging
  through `HasOpenForm` and `HasSentMailing`, small EXISTS queries.
- **A caller sees only the items their role can do:** importing, team
  management, social accounts, forms and sending. Today that means owners
  and admins; staff and volunteers get none. The items' permissions are
  in `api/internal/today/checklist.go`, and a test checks every role.
- **`GET .../today` returns `checklist`,** the items with `done`, or
  `null` once every item is done, when it is hidden, or when the caller
  can do none of them. Clients skip items they do not know, as they do
  task kinds.
- **Owners and admins hide it for everyone** with `PATCH
  /v1/tenants/{tenant_id}` and `checklist_hidden` (`tenant.update`),
  and show it again in Settings. It is stored as
  `tenants.checklist_hidden_at` (migration 00056), returned as
  `checklist_hidden` on every tenant, and audited as `tenant.updated`
  with the field named. Nothing is asked of the modules while it is
  hidden.
- **The web app** shows the checklist above the overview's cards: steps
  still to do link to where they are done (import, the team in Settings,
  connected accounts, a new form, a new mailing), and done steps are
  ticked. The public preview has no checklist.

## Not done

- The onboarding questions do not yet decide which items show.
- Items for features not built yet (donations, booking) come with them.
