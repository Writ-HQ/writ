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

## Not done

Writ does not yet store who agreed to which version, and the legal pages
still describe the website rather than the product. Both are in
before-launch.md.
