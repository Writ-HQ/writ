# 0066: Setting up a new workspace

Date: 2026-12-11

Part three of issue #130, following docs/proposals/onboarding.md.
Decisions 0064 and 0065 added the trial and paying for Writ. This adds
the questions a new workspace answers, and what the answers set up.
Sign-up itself and its safeguards are part four.

## What changed

- **Who may create a workspace.** `GET /v1/me` has `can_create_workspace`:
  - It is true for platform admins, and for everyone when
    `TENANT_SELF_SERVE` is on.
  - Part four adds its limits here.
  - The web app asks the API and decides nothing itself.
- **New details on a tenant** (migration 00073):
  - `province`: one of the 13 two-letter codes.
  - `government_level`: federal, provincial or municipal, for offices
    and campaigns only.
  - Both are plain details that owners and admins can change. No rules
    depend on them yet.
  - "Not a registered charity" makes the kind `advocacy`.
- **Sections.** `tenants.sections` lists the sidebar sections a
  workspace shows:
  - Null means every section, so workspaces made before this are
    unchanged.
  - Overview, Contacts and Settings are always shown.
  - A section shows only when the role's permission, the kind's pack and
    `sections` all allow it.
  - **Hiding a section changes the sidebar only, never access.** Its
    pages and the API work as before.
  - Getting-started checklist items for hidden sections drop off Today.
  - Owners and admins change sections in Settings → Sections (PATCH
    `sections`).
- **Starter sets.** Package `starter` holds the whole table, pinned by
  a test:
  - Goals and the sections each one shows.
  - Starter items, each with a stable id (`tag.volunteer`,
    `form.newsletter`): tags, case topics, one signup form and email
    templates, in English and French.
  - Which items each kind always gets, and which each goal adds.
  - The goal "take payments" is offered only to kinds with the
    `payments` pack.
- **`POST /v1/workspace-setup/preview`** returns, for a kind, goals and
  languages, the goals offered, the sections and the items. The web app
  shows these and decides nothing.
- **`POST /v1/tenants` takes an optional `setup`**: the goals, the
  languages, and the ids of the items left switched on.
  - Each module makes its own items, through its own `...Tx` function,
    in the tenant-creation transaction: `contacts.CreateTagTx`,
    `cases.CreateTopicTx`, `forms.CreateTx` and
    `messaging.CreateTemplateTx`. Package `starter` calls them through
    the `tenants.SetupApplier` interface, so `tenants` imports none of
    them.
  - Either everything is made or nothing is.
  - Tags and topics are named in the workspace's default language. The
    form and templates have text in each chosen language.
  - **The form starts closed**, so nothing is public until someone opens
    it.
  - One audit event, `tenant.setup_applied`, lists the goals, languages
    and items. Each item also records its own event as usual.
  - With one language, it becomes the default language. The province
    sets the time zone, unless one is given.
  - Without `setup`, creation works as before.
- **Web: `/app/new-workspace`** asks one question per screen, with Back
  on each:
  1. The kind, with a follow-up for groups (registered charity?) and
     for offices and campaigns (level of government).
  2. The kind again, confirmed on its own screen, as it never changes.
  3. The name and the province.
  4. The languages.
  5. The goals, from those the API offers.
  6. The team: up to 10 people to invite, optional.
  7. What will be set up, each item with a switch, and Start.
  - Start creates the workspace, then invites each person, with Writ
    emailing the link.
  - It opens Today. If an invitation failed, or this server sends no
    email, it opens the team in Settings instead.
  - Platform admins, who set workspaces up for others, keep the short
    form.

## Not done

- **The starter content is a placeholder.** The wording is neutral and
  the examples fictional. It needs review with the pilot office, and,
  for campaigns and charities, with someone who has run one.
- **No custom fields in starter sets.**
- **`TENANT_SELF_SERVE` stays off.** Until part four, only platform
  admins can create workspaces, and they get the short form. Part four
  adds sign-up and its safeguards.
- **The web app does not edit province or level yet.** The API accepts
  them in PATCH.
