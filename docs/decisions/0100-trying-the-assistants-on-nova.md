# 0100: Trying the assistants on Amazon Nova, and what it showed

Date: 2026-12-23

Status: accepted.

AWS does not let Writ's account use Claude on Bedrock yet, so the
assistants (decisions 0094 to 0098) had only ever run on the stand-in.
Amazon's own Nova Lite does work on the account, through a Canada profile.

## Decision

- **`ASSIST_MODEL=bedrock-nova`** calls `ca.amazon.nova-lite-v1:0` for both
  sizes instead of Claude. The API and the worker refuse it unless
  ENVIRONMENT is `local`: it is for trying the assistants out with made-up
  data. Deployed environments stay on Claude, and Terraform's IAM policy
  still allows only the two Claude profiles.
- **A final tool ends the run.** `Tool.Final` marks a tool whose success
  finishes the work (`propose`, in the intake assistant and the case
  agent). Before, the model was called once more just to say it was done;
  a proposal accepted on the last allowed step was thrown away as
  "too many steps". It also saves a call on every run.
- **All of an email's mistakes at once.** The case agent's `propose` names
  everything missing or wrong in an email together, since each correction
  costs one of its four steps.
- **No blanks.** An email or reply with a gap such as "[Your Name]" goes
  back to the model, so a person never approves one unfilled.
- **The case agent is told what has not happened**: that no agency was
  written to yet, and that consent is not recorded. Without it, it waited
  for an agency nobody had asked. When an email gives consent, it proposes
  a note asking a person to record it. A run has six steps, not four.
- **Failures are logged**, by assistant, workspace and kind (too many
  steps, cut off, declined, throttled, rejected, no usable answer). Never
  the error's text, which may repeat what the model was sent.
- **The briefing's week ends.** It counted everything since last Monday, so
  one asked for midweek mixed this week's cases into last week's. It now
  counts Monday to Sunday. A theme needs two cases in code, not only in
  the prompt, and asking again within the hour writes a new one.

## What Nova Lite is not good enough for

With made-up data it wrote usable steps, replies and briefings in 2 to 8
seconds. It is not a substitute for Claude: it filed an email that asked
for help but also held planted instructions as "not casework", every time,
although the brief says not to. A person sees that suggestion and its
reason before anything happens. Try the same email on Claude before
turning the intake assistant on for an office (docs/before-launch.md).
