# 0026: How the web app's screens are built

Date: 2026-12-02

The first of the real screens (the plan: workspace and building blocks,
then contacts, import and export, casework, and the overview). This note
records the choices every later screen follows.

## Workspaces

- A workspace is a tenant the user belongs to. The current one is kept
  in an httpOnly cookie (`writ-workspace`, a tenant id, not secret) and
  checked against the user's own tenants (GET /v1/tenants) on every
  request; an id they no longer belong to is ignored, and the first
  workspace is used. The API checks membership again on every call.
- Someone in no workspace sees how to join one: by invitation.
- `requireWorkspace(locale)` (web/src/lib/workspace/server.ts) is what a
  page that shows a workspace's data calls first.

## Roles

- web/src/lib/workspace/roles.ts copies the API's permission table, only
  to hide what the API would refuse. A test reads
  api/internal/tenants/permissions.go and fails if the two differ.
- The sidebar shows only the sections a role can use; a section page
  says so if reached anyway.

## Data and changes

- Pages are server components that call the API as the user. No
  TanStack Query: there is no client-side cache to keep right.
- Changes are server actions. Each checks its input (Zod) and the role,
  calls the API, and returns a code, never English text; `settle()`
  sends an expired session to sign in again. The page words the code
  from `App.errors` in the reader's language, and calls `refresh()`
  after a change.
- Lists page with the API's cursors, carried in the URL (`after`). A
  cursor carries ids only, never search text.
- Building blocks are in web/src/components/app: shadcn-style components
  on Radix (dialogs), sonner (toasts), TanStack Table v9 (tables),
  React Hook Form with Zod (forms).

## Invitations

- The inviter sees the one-time link (`/<locale>/invite#<token>`) and
  sends it themselves until SES is set up (decision 0010).
- The invite page moves the token from the fragment into this tab's
  session storage, removes it from the address bar, and sends it to the
  API only in a request body. Signed out, it offers sign-in and sign-up
  and comes back to itself.

## Not checked yet

- The Team page and accepting an invitation have run only against
  unit tests and a build, not against a real API and Zitadel.
