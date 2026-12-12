# 0071: Changing your own name and email address

Date: 2026-12-12

Follows decision 0069 (Writ's own sign-in pages). The profile page
(/[locale]/app/profile) used to send people to Zitadel's own account
pages through "Manage account". Now that Writ has its own sign-in pages,
that link sent people to a login UI they never otherwise see. The page
now does the work itself.

## Decision

- **A person changes their own name** (PUT /v1/me/profile; first and
  last name, 1-100 characters each). The API tells Zitadel first
  (`PUT /v2/users/human/{id}` as the login client), then writes the
  display name into `users` at once (`auth.ProfileChanges.Rename`). It
  does not wait for the next userinfo refresh, which can be 24 hours
  away. GET /v1/me/profile reads the names and address from Zitadel.
- **A person changes their own email address in three steps.**
  1. They confirm who they are, with the same step as Settings -> Your
     sign-in (passkey, or password and second step; good for ten
     minutes).
  2. They name the new address (POST /v1/me/email). The API emails it a
     six-digit code, through the `sign_ups` store that account creation
     uses (30 minutes, five tries, sealed; `SignUp.For` holds the user's
     id).
  3. They enter the code (POST /v1/me/email/finish).
  Zitadel hears of the new address only once the code is right, and it
  is marked verified there: Writ checked it.
- **The login name follows the address** when it was the address before
  (the usual case). An account whose login name is something else keeps
  it.
- **An address that already has an account gets the same answer** and a
  different email ("this address already has a Writ account"), as
  sign-up does. Nobody can test which addresses have accounts.
- **Everything is recorded and announced in one transaction.** The
  security event `profile.email_changed` (no metadata) and the new
  address in `users` are written, then Zitadel is told. If Zitadel
  refuses, nothing is kept. A River job (`signin.email_changed`) emails
  the old address, in both languages, that the address was changed. The
  old address is sealed with SIGNIN_STATE_KEY in the job's arguments,
  never stored in plain text.
- **No uploaded pictures.** Each person gets a drawn face from the
  installed `@winkfold/avatars` profiles pack, picked from their user id
  (`faceFor` in web/src/components/dashboard/account.ts). Nothing is
  stored and nothing is uploaded.
- **The profile page also lists the person's sign-in methods** (with a
  link to Settings -> Your sign-in) and their workspaces, and they can
  leave a workspace from there (the existing DELETE on their own
  membership, after a confirmation). Signing out from the sidebar or the
  profile page now asks first too.
- Without own sign-in configured (SIGNIN_CLIENT_KEY), name and address
  are shown read-only.

## Not done

Notification preferences (no per-person notifications exist yet).
