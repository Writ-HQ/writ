# 0044: Clicks, not opens

Date: 2026-12-09

Offices want to know whether a mailing was read. Opens are measured with a
hidden image, which reports when and roughly where each person read the
email, and Apple and others now open every email to hide that, so the
count is both intrusive and wrong. Clicks are fewer and plainer: a person
chose to follow a link.

## Decision

- **Writ never counts opens.** The SES event reader drops `Open` events
  even if a configuration set reports them, and the web app no longer
  shows the count. (`stats.opened` stays in the API, always zero, so the
  contract does not break.)
- **Clicks are counted only when turned on**, per environment:
  `MAIL_TRACK_CLICKS=true` on the worker, from Terraform's
  `mail.track_clicks` (default `false`). The API reads the same value
  only to report it (`clicks_counted` on the mail settings, decision
  0061). SES rewrites the links when the
  configuration set's event destination includes **Click**; the worker
  marks every link `ses:no-track` unless tracking is on, so a
  configuration set changed by hand cannot start tracking alone.
- **Never tracked:** the unsubscribe link, test mailings, and the
  plain-text part (SES rewrites HTML only).
- What is kept is what was already kept: the first click's time on each
  recipient (`mailing_recipients.clicked_at`), counted on the mailing.
  Which link was clicked is not kept.
- **The privacy policy says so** ("When a campaign uses Writ"): no
  hidden images, and how click tracking works; it says tracking is off
  today and will be updated before it is turned on.

## To turn it on

1. Update the privacy policy's paragraph to say click tracking is on.
2. Add **Click** to the configuration set's event destination (decision
   0028, step 7). Not Open.
3. Set `track_clicks = true` in the environment's `mail` and have a
   person apply the plan.

## Not done

- Writ does not run its own redirect: SES's link domain is used. A
  custom tracking domain (HTTPS, under the sending domain) is a
  before-launch choice.
- Per-link counts.
