# 0057: Outgoing webhooks

Date: 2026-12-10

Part 2 of issue #128. A workspace's other tools (a newsletter service, a
spreadsheet, an automation service) want to know when something happens
in Writ without asking over and over. API keys (decision 0056) let them
ask; webhooks tell them.

## What is sent

- **Events:** `person.created`, `person.updated`, `person.deleted`,
  `person.restored`, `person.merged`, `consent.changed`,
  `signup.confirmed`, `case.opened`, `case.updated` and `case.closed`.
  An endpoint chooses at least one. `webhook.test` is sent only when
  someone asks for a test.
- **When:** a module publishes an event through package `events` inside
  the transaction of the change (`events.Publisher`, held by the
  contacts, cases, forms and messaging services). Package `webhooks`
  then records a delivery for every live, unpaused endpoint that wants
  it, and queues a River job for each, in that same transaction. A
  change that rolls back sends nothing. `events` imports no module, so
  any module can publish without importing `webhooks`.
- **Not sent:**
  - People added by a CSV import. One event for each of up to 10,000
    rows would flood the endpoint; an `import.committed` event can come
    later.
  - Opt-outs from spam complaints, which the worker applies without a
    service.
  - Changes to households, tags or organisations. These can be added
    later.
- **The body** (`WebhookPayload`) has `id`, `type`, `created_at` (when it
  happened), `workspace_id` and `data`. `data` holds ids, and the channel
  for consent changes. It never holds personal data.
- **Personal data is opt-in, per endpoint** (`include_personal_data`).
  When it is on, events about a person carry `person`, read when the
  delivery is sent and shaped as `GET .../people/{id}` returns it.
  - Case events never carry the person, even with the option on: that
    someone has a case is casework.
  - Turning the option on or off is audited.

## How it is sent

- **Signing follows the Standard Webhooks specification:**
  - the headers are `webhook-id` (the delivery's id, the same on every
    attempt), `webhook-timestamp` and `webhook-signature`;
  - the signature is `v1,` followed by the base64 HMAC-SHA256 of
    `id.timestamp.body`;
  - the secret is `whsec_` followed by 32 random bytes in base64.

  Any library for that specification verifies it, and a test checks
  Writ's signature against the specification's own example.
- **Secrets are sealed** with `WEBHOOK_SECRET_KEY` (AES-256-GCM, bound to
  the tenant and endpoint), as Page tokens are with `SOCIAL_TOKEN_KEY`.
  Writ has to sign with the secret, so it cannot keep only a hash. The
  API needs the key to add an endpoint or replace its secret, and
  without it answers `503 provider_not_configured`. The worker needs the
  key to sign. A secret is shown only when it is made or replaced.
- **Retries.** A `2xx` within 10 seconds is a delivery. Anything else is
  tried again after 1, 5 and 15 minutes, then 1, 3, 6 and 12 hours:
  eight attempts over about 22 hours. The last failure marks the
  delivery `failed` and is not reported as Writ's error, because an
  endpoint that is down is the customer's to fix.
  - Delivery is at least once. If recording a sent attempt fails, the
    delivery is sent again with the same `webhook-id`, which receivers
    use to ignore repeats.
  - A paused or removed endpoint ends the deliveries still waiting.
- **What is kept.** Only the status code of the endpoint's answer is
  kept, never its body. An error is one of `timeout`,
  `connection_failed`, `address_not_allowed`, `redirect`,
  `endpoint_removed` or `endpoint_paused`. Deliveries are listed for
  30 days, then the retention purge removes them, along with endpoints
  removed 30 days ago that have no deliveries left.

## Server-side request forgery

The worker connects to addresses the customer chooses, from inside the
VPC. Three checks keep it from reaching anything inside:

- **Adding an endpoint:** the address must be `https`, with no user
  name, password or fragment, and at most 2,000 characters. It may not
  be `localhost`, `*.internal` or `*.local`, or an IP address that is
  not on the internet.
- **Connecting:** the dialer refuses every address that is not public:
  loopback, private, link-local (where the metadata service lives),
  shared (100.64/10), multicast and unspecified. The check runs on the
  address actually dialled, after DNS, so a name pointing inside, or
  re-pointed later, is refused too (`address_not_allowed`).
- **Requests:** environment proxies are ignored, and redirects are not
  followed.

`ENVIRONMENT=local` lifts all three checks for development, and the
end-to-end tests lift them too.

## Who

Owners and admins (`webhook.manage`). API keys cannot manage endpoints:
those operations are not marked `x-writ-api-key`. Every change is
audited: `webhook.created`, `webhook.updated`, `webhook.deleted` and
`webhook.secret_rotated`. The audit log never holds the address or the
secret.

## Limits

At most 10 endpoints per workspace (409 `too_many_webhooks`).

## Web

Settings → Webhooks (`/app/settings/webhooks`):

- add an endpoint and copy its secret once;
- on the endpoint's page, change its address, description, events or
  personal data;
- pause or resume it, send a test event, replace its secret, or remove
  it;
- see its deliveries from the last 30 days.

## Not yet

- `WEBHOOK_SECRET_KEY` is not in Terraform (docs/before-launch.md).
- An endpoint that keeps failing is not paused on its own. Its owner is
  not told either, beyond the deliveries list.
- Failed deliveries cannot be sent again by hand.
