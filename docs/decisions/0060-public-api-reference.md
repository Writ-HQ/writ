# 0060: The public API reference and developer guide

Date: 2026-12-10

Part 3 of issue #128. API keys (decision 0056) and webhooks (decision
0059) are no use to a developer who cannot find out what to call or how
to check a signature. The full spec is no answer: it is the contract
between the API and Writ's own web app, it describes operations a key can
never call, and the interactive docs at /docs are off in production.

## What is served

- **GET /v1/openapi.json**, public (`security: []`), in every
  environment. Package `apispec` builds it once from the spec embedded in
  the server (`oapi.Spec`), so it always matches the running API:
  - the operations marked `x-writ-api-key: true`, without the mark;
  - the components they refer to, followed transitively, plus
    `WebhookPayload` and `WebhookEventType`, which no operation returns
    but every webhook receiver needs;
  - the tags those operations use;
  - the introduction's sections on API keys, webhooks, errors, packs,
    rate limits, request IDs, pagination and naming, after a short
    introduction of its own. The sections on signing in and on the
    probes are left out. One sentence about the mark is reworded, and
    the build fails if that sentence changes in the spec;
  - one server, `/`, and the bearer scheme described as an API key.
- **/[locale]/developers** in the web app, public, in English and French:
  how to get a key, make a request, what a key can do, pages, errors and
  limits, and webhooks with a payload and a Node.js signature check. It
  links to the reference when `NEXT_PUBLIC_API_URL` is set. The text is in
  /web/src/content/developers (one file per language, a test keeps them
  in step); the code samples are shared and use fictional values only.
- The API keys page now shows the workspace ID, which every address
  needs, and links to the guide; the webhooks page links to its webhooks
  section. The site footer links to the guide.

## Why this way

- **Filtered at run time, not a second file.** A second, hand-kept spec
  would drift. The marks already decide what a key may call, and tests pin
  them to the router, so the reference follows from them: a test checks
  that it holds exactly the marked operations and that every reference in
  it resolves, and another that the route lists exactly the operations
  the router lets a key through to.
- **JSON at a versioned path.** Tools that read OpenAPI take JSON, and the
  document describes /v1.
- **Public.** It contains nothing that is not already in the open-source
  contract, and nothing about any workspace. Requests without a token are
  limited by address like every other public operation.
- **Guide in the web app, not generated from the spec.** The things a
  developer gets wrong (signatures, retries, cursors, rate limits) need
  prose and examples in both languages; the reference covers each
  operation's details.

## Not done

- A hosted interactive explorer in production. The reference loads into
  any OpenAPI tool; /docs stays for development.
- Client libraries. They can be generated from the reference.
- A changelog of the public API. Until the pilot, the reference changes
  with each release; before launch, changes to marked operations need a
  policy (see /docs/before-launch.md).

Update, 2026-12-11: the developer guide (/[locale]/developers) and the
links to it are removed. The reference at /v1/openapi.json stays.
