# 0083: The web app at the main domain

Date: 2026-12-14

## Why

Decision 0081 put the web app on AWS at app.staging.writhq.ca. The team
wants Writ at its own address, https://www.writhq.ca, with everything
the web app does working there: the landing and legal pages, signing
in and up, the app, and the public forms, petitions and volunteer pages.
Until now www.writhq.ca went to a Vercel project. There are no customers
yet, so staging serves it until a production environment exists.

writhq.ca's DNS is at Cloudflare, not in Route 53: the AWS account holds
only the staging.writhq.ca zone.

## Decision

- **`web_dns_external`:** web_url's host may have its DNS elsewhere.
  Terraform asks ACM for its certificate and makes no DNS records for
  it; a person adds two at the DNS provider (output `web.dns`): the
  certificate's validation CNAME, during the first apply, which waits
  for it, and the host's CNAME to the load balancer, after it. Both
  are DNS-only at Cloudflare (not proxied), so the load balancer and its
  firewall see the visitor.
- **`web_redirect_hosts`:** earlier addresses keep their certificate and
  Route 53 records and are sent to web_url with a 301, path and query
  kept. Sign-in works on one origin only (APP_URL, its cookies and the
  callback), so the web app is served at one address and the others
  forward to it.
- The web app's resources are keyed by host; `moved` blocks in staging
  keep app.staging.writhq.ca's certificate and records.
- The API and Zitadel keep their addresses (api.staging.writhq.ca,
  auth.staging.writhq.ca); the API's WEB_URL (CORS, links in email)
  becomes www.writhq.ca.

## Later

- A production environment, with its own database and Zitadel, takes
  www.writhq.ca over; staging goes back to app.staging.writhq.ca.
- The bare writhq.ca is not covered: Cloudflare forwards it to www.
