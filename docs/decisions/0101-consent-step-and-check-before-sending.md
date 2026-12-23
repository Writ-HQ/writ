# 0101: Recording consent from an email, and a check before sending

Date: 2026-12-23

Status: accepted.

Working a made-up case from start to end with the case agent (decision
0098) showed two gaps. The agent read the constituent's "yes, you have my
permission" and could only ask a person to go and record it elsewhere on
the page; approving that note looked like recording consent and was not.
And an email was approved without being read.

## Decision

- **A step, `record_consent`.** When an email filed on the case gives
  consent to act and none is recorded, the agent proposes recording it and
  shows the constituent's words. A person presses Record consent; the agent
  still never records it. Approving records written consent, dated the day
  the email came.
- **The words are checked, not trusted.** The email must be filed on the
  case and show one of the constituent's addresses, and the quote must be
  in it word for word. Otherwise the agent is told to fix it. This shows
  the words are in the email, not who sent it: staff forward these emails,
  so the person who approves judges that.
- **It looks once more before waiting.** Nova Lite sometimes saw the
  permission and waited for it to be recorded. While consent is missing and
  emails are on the case, the first wait of a run is sent back to the
  emails, once, unless recording consent was proposed before.
- **What a person recorded stands.** If someone recorded consent by hand
  while the step waited, approving it changes nothing.
- **Refusing or taking back consent** is never a step: the agent waits and
  says a person should look.
- **A check before sending.** Approving an email opens a last look: who it
  goes to and each sentence with a date or an amount of money, in English
  or French, found by the web app (no AI). It sends only from there. The
  API does not require it: it is there to slow a person down, and it cannot
  show that they read it.
