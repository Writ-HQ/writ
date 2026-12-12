# 0074: Agreeing to the terms before creating an account

Date: 2026-12-12

## Decision

- **Creating an account asks first, in a window**
  (web/src/components/auth/terms-dialog.tsx). It lists the Terms of
  service, the Privacy policy and the Acceptable use policy, each with a
  line saying what it is and a link that opens in a new tab, so what was
  typed stays. Nothing goes ahead until the box "I have read and agree
  to..." is ticked. "Cancel" closes it and keeps the form as it was.
- **It stands before both ways of creating an account:** Writ's sign-up
  form, before the first code is emailed, and the form for a Google,
  Microsoft or Facebook account that has no Writ account, before it
  creates one. Sending the code again does not ask again. A test checks
  that both forms go through it.
- **It replaces the line "By continuing, you agree to..."** on those
  forms. The /signup page without an auth request (the button to the
  hosted sign-up) keeps that line.

- **Writ records who agreed to which version.** The version is the
  legal pages' date (`LEGAL_UPDATED`, exported as `TERMS_VERSION`). The
  web app sends it as `terms_version` on POST /v1/sign-in/sign-up and
  /provider/sign-up, and refuses a form whose version is not the one it
  shows now (error "terms": reload to see the terms as they are). The
  API requires it (a date), keeps it in the sealed sign-up state, and
  once Zitadel has created the account writes one row to
  `terms_acceptances`: user, version and time. The table is user-scoped
  under row-level security, append-only (triggers refuse update, delete
  and truncate) and not purged by retention, unlike security_events.
  Recording happens after the account exists; if it fails, the error is
  logged and the sign-in goes on, because the person did agree and
  stranding a created account would be worse than a missing row.

## Not done

People who signed up before the terms change are not asked again, and
the legal pages still describe the website rather than the product.
Both are in before-launch.md.
