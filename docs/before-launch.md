# Before launch

Things that are deliberately not done yet and must be before real
campaign data is in the system. Each item names where the decision was
made. Add to this list whenever something is deferred with the words
"before the pilot" or "before launch"; tick an item only when it is done
and verified, with the date.

## Before the penetration test (week 15)

- [ ] **MFA is verified by the API, not only by Zitadel.** Today Zitadel's
      Force MFA policy is the only enforcement, because access tokens
      carry no claim saying how the user signed in. Add that claim with a
      Zitadel action, read its real values from a token (never from
      documentation), then set `OIDC_REQUIRE_MFA`, `OIDC_MFA_CLAIM` and
      `OIDC_MFA_METHODS`. The check is already built and tested.
      See decisions/0004 and runbooks/zitadel-smoke-test.md, step 5.

## Before launch

- [ ] **Zitadel is self-hosted in AWS ca-central-1.** Development uses
      Zitadel Cloud in a US region. Names, email addresses and sign-in
      history of campaign staff are personal data, and the project's rule
      is that all data stays in ca-central-1. Moving changes the issuer
      URL, so every token and the `OIDC_ISSUER` setting change with it;
      users are matched by subject identifier, so plan how existing
      accounts carry over. See decisions/0004.
- [ ] **Revisit the landing page's sky-blue palette.** Kept for now by
      decision on 2026-11-22. Pale blue is close to one party's colours,
      and the project rule is to stay non-partisan in colours.
- [ ] **The landing page's claims are true.** It says supporter data never
      leaves Canada, which depends on self-hosting Zitadel in ca-central-1
      (above), and it describes features still on the roadmap (email,
      social inbox, consent, retention) as if available. Check every claim
      against what ships before the page is public.
- [ ] **Platform admins must hand over ownership and remove their own
      membership after onboarding a campaign.** Creating a tenant makes
      the creator its owner, so whoever onboards a campaign can read
      everything in it until they leave. The API can now do the whole
      hand-over: invite the office's own person as owner, and leave once
      they have joined (decisions/0009 and 0010). Keep a list of tenants
      a platform admin still belongs to, and clear it before any real
      campaign data goes in. See decisions/0005.
- [ ] **Access token lifetime is an hour or less** in the production
      Zitadel, and the kill switch (`users.disabled_at`) has admin
      tooling, so that shutting an account out does not need database
      access. See decisions/0004.
- [ ] **The staging infrastructure has been applied and a deploy has run
      end to end.** It is validated and plan-tested only.
      See decisions/0003.
- [ ] **Load balancer access logs, a web application firewall and
      alarms** (5xx rate, unhealthy targets, database CPU and storage).
      See decisions/0003.
- [ ] **Rate limiting** of unauthenticated requests.
      See decisions/0004.
- [ ] **A privileged, audited purge path** for privacy deletion requests
      and retention limits, covering `audit_log` and `security_events`.
      See decisions/0002.
- [ ] **Production uses one NAT gateway per zone and a multi-AZ
      database.** See decisions/0003.
- [ ] **Web sign-in has run end to end against Zitadel, before the
      pilot.** It is tested against a fake identity provider only. Work
      through runbooks/zitadel-web-app.md, including the points to
      confirm (refresh tokens for a PKCE web application, French in the
      hosted login, sign-out without an ID token). See decisions/0011.
- [ ] **Production sign-in has its own Zitadel application with
      Development mode off,** and exact https redirect URIs. The
      development application allows http and patterns, for localhost
      and Vercel previews. Each environment has its own SESSION_SECRET.
      See runbooks/zitadel-web-app.md.
- [ ] **The worker runs in staging and production** as its own ECS
      service, from the same image with `/worker` as the command, with
      `DATABASE_URL` for writ_app and alarms on failed jobs. It is not in
      the Terraform yet; until it is, imports stay `committing`. See
      decisions/0019.
- [ ] **Imported files move to S3,** under a tenant-prefixed key with
      presigned uploads, as CLAUDE.md asks. They are kept in the database
      for now. See decisions/0019.
- [ ] **Invitations are sent by email,** in English and French,
      through SES and the background worker, queued in the same
      transaction as the invitation. Until then the person who invites
      copies the link and sends it themselves. See decisions/0010.
- [ ] **Office data cannot reach a campaign through a spreadsheet.**
      Exports from office tenants carry a marker, and imports into
      campaign tenants refuse a file that has it. Build both with exports
      and CSV import. See decisions/0008.
- [ ] **An election lawyer has said which tenant kinds may share data.**
      Decision 0008 blocks office to campaign only; ask whether office to
      advocacy, or advocacy to campaign, need limits too.
- [ ] **An election lawyer has said how CASL applies to each tenant
      kind:** whether an office's, a campaign's or an advocacy group's
      messages are commercial electronic messages, and whether implied
      consent (which expires) must be told apart from express consent.
      The consent history records how consent was given, so either answer
      can be applied to it. See decisions/0013.
- [ ] **Google and Facebook sign-in are connected or removed.** The
      buttons on /login and /signup are not wired. Connecting them means
      adding Google and Facebook as identity providers in Zitadel,
      checking that Zitadel's Force MFA policy still applies to people
      who sign in through them (not only to local accounts), registering
      apps with Google and Meta, and naming both in the privacy policy as
      recipients of sign-in data. Meta then also leaves the "not a
      subprocessor" note in web/src/lib/subprocessors.ts in doubt.

- **Logos in the landing page band.** The Facebook, Instagram and X
  logos (web/src/components/landing/brand-logos.tsx, shapes from Simple
  Icons, CC0) must be checked against each owner's current brand
  guidelines: Meta's for Facebook and Instagram, X's for X. AWS may appear
  only as the official "Powered by AWS" badge, under AWS's trademark terms.

- **X (Twitter) in the landing page band.** X is named in the band (web/src/lib/built-with.ts) before Writ connects to it. By
  launch, either build the X integration (API access and its cost, terms,
  and naming X in the privacy policy) or take X out of the band.

- **Waitlist database.** Signups (names, email addresses, organisations)
  are saved to the database in WAITLIST_DATABASE_URL by the web app
  (docs/decisions/0006). Before the waitlist is promoted: confirm that
  database is in Canada (ca-central-1) or move it there, add rate
  limiting to the form beyond its hidden bot field, and name the
  database host in the privacy policy. Move the waitlist into the API
  when it is deployed.

- **Contact form.** Messages from /contact are saved to the
  contact_messages table in the same database (web/db/contact.sql, run
  it once there). Nobody is told when one arrives: before the page is
  promoted, add an email notification to the team (through SES once it
  is set up) or a routine to read the table, and decide who answers each
  topic. The waitlist database checks above (Canada, rate limiting,
  privacy policy) apply to it too.

- **Dashboard picture in the landing page hero.** Done 2026-11-30
  (decisions/0011): /app needs sign-in, and the hero frames
  /[locale]/preview, which renders the dashboard with fictional data
  only and reads no session. Checked on a local production build.

- **Features named on the landing page.** The band
  (web/src/lib/built-with.ts) and the feature grid (Overview in
  web/src/components/landing/sections.tsx) name SMS and calls, WhatsApp,
  casework (also on the constituency offices card in Built for),
  surveys, websites, appointments, automatic follow-ups, reviews and
  reputation, and document signing. None of these are built, and some
  are not on the roadmap yet (docs/product-plan.md). Before promoting the
  site beyond the waitlist, build them, mark them as coming, or take them
  out, so the page does not promise what Writ cannot do.

- **Legal pages.** /privacy, /terms, /dpa, /acceptable-use, /cookies and
  /subprocessors (web/src/content/legal) are drafts written from what Writ
  does today. Before they are relied on:
  - fill in every fact in web/src/content/legal/facts.ts (legal name,
    address, contact emails, governing province, website and waitlist
    hosts and locations); until then the pages show highlighted blanks;
  - have a lawyer review both languages, especially the terms, the data
    processing addendum, and the commitments on retention (24 months
    after launch), breach notice (72 hours) and deletion (90 days);
  - name a privacy officer.
