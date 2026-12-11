import type { DevGuide } from "./types";

export const en: DevGuide = {
  title: "Developers",
  description: "Connect your own tools to Writ with API keys and webhooks.",
  intro: [
    "Writ has an API for your own tools: a script that adds people from another system, a dashboard that counts open cases, a sync that keeps a mailing tool up to date. A tool calls the API with one of the workspace's API keys, and Writ can tell it when something changes with webhooks.",
    "Requests go to {apiUrl}. Every answer is JSON, and every time is in UTC.",
  ],
  contents: "On this page",
  sections: [
    {
      id: "keys",
      title: "Get a key",
      body: [
        "Owners and admins make keys in Settings, API keys. Give each key the name of the tool that will use it, a role (admin, staff or volunteer, never more than your own) and how long it should last. Writ shows the key once: copy it into the place your tool keeps secrets. The same page shows the workspace ID that every address needs.",
        {
          list: [
            "A key acts as the person who made it, with the key's role or that person's current role, whichever is lower. It stops working when they leave the workspace.",
            "A key works only in its own workspace. Any other workspace ID answers `404`.",
            "Revoke a key in Settings, API keys, and it stops at once. A workspace has 25 keys in use at most.",
            "Everything done with a key is in the workspace's activity log.",
          ],
        },
      ],
    },
    {
      id: "requests",
      title: "Make a request",
      body: [
        "Send the key as a bearer token in the `Authorization` header. The workspace ID goes in the path of every request.",
        { code: "request" },
        "Searches send their text in the body of a `POST`, never in the address, so that names and email addresses stay out of logs.",
        { code: "search" },
      ],
    },
    {
      id: "access",
      title: "What a key can do",
      body: [
        "A key can work with the day-to-day data of the workspace. It cannot manage the team, other keys, imports, exports or settings, and it cannot send mail. Anything outside the reference answers `403` with code `permission_denied`.",
        {
          table: {
            head: ["Data", "A key can"],
            rows: [
              ["People", "List, search, read, add, change, delete and restore them; read and record consent; move them to a household; link them to organisations and to each other; see the mailings they were sent"],
              ["Tags, custom fields, lists", "Read tags and add new ones; read custom fields; read lists and the people on them"],
              ["Organisations", "List, search, read, add and change them, and see their people"],
              ["Cases", "List, read, open and change cases; read and add notes; read the history; read the topics"],
              ["Signup forms, mailings", "Read them"],
            ],
          },
        },
        "What a key may do also depends on its role, just as for a person: a volunteer's key sees only the lists assigned to its maker.",
      ],
    },
    {
      id: "pages",
      title: "Pages of results",
      body: [
        "Lists come a page at a time. Ask for up to 100 items with `limit`. The answer has `data`, the items, and `page`; pass `page.next_cursor` as `cursor` to get the next page, until it is `null`. Cursors are opaque and short-lived: do not build or store them.",
        { code: "pages" },
      ],
    },
    {
      id: "errors",
      title: "Errors and limits",
      body: [
        "Every error has the same body. Use `code` to decide what to do: it never changes. `message` is for you, in English, and `request_id` helps Writ's support find the request.",
        { code: "error" },
        {
          table: {
            head: ["Status", "Code", "What to do"],
            rows: [
              ["400, 422", "`bad_request`, `validation_failed`", "Fix the request; `details` names the fields"],
              ["401", "`unauthenticated`", "The key is wrong, revoked or expired: make another"],
              ["403", "`permission_denied`", "The key's role or the API does not allow this"],
              ["404", "`not_found`", "Nothing at that address in this workspace"],
              ["409", "`conflict`", "Read the record again and retry"],
              ["429", "`rate_limited`", "Wait as many seconds as `Retry-After` says"],
              ["500, 503", "`internal_error`, `service_unavailable`", "Retry later, waiting longer each time"],
            ],
          },
        },
        "Each key has its own rate limit. A tool that waits as `Retry-After` asks will not lose requests.",
      ],
    },
    {
      id: "webhooks",
      title: "Webhooks",
      body: [
        "A webhook tells your tool when something happens, so it does not have to ask again and again. Owners and admins add an endpoint in Settings, Webhooks: an `https` address and the events to send. A workspace has 10 endpoints at most. Writ shows the endpoint's secret, `whsec_...`, when it is added and when you replace it with New secret.",
        {
          list: [
            "`person.created`, `person.updated`, `person.deleted`, `person.restored`, `person.merged`",
            "`consent.changed`, `signup.confirmed`",
            "`case.opened`, `case.updated`, `case.closed`",
            "`membership.started`, `membership.renewed`, `membership.cancelled`",
            "`petition.signed`",
          ],
        },
        "Writ sends each event as a JSON `POST`. It carries ids only. If the endpoint is set to include personal data, person, membership and petition events also carry the person, as the API returns them; case events never do. The Send test event button sends a `webhook.test` event.",
        { code: "payload" },
        "Every request is signed as the Standard Webhooks specification describes, so most webhook libraries can check it. Check it before you trust the body: compute the HMAC-SHA256 of `webhook-id`, `webhook-timestamp` and the body, joined with dots, under the secret, and compare it with `webhook-signature`.",
        { code: "verify" },
        {
          list: [
            "Answer with any `2xx` within 10 seconds, then do the work. Anything else is a failure.",
            "A failed delivery is tried again after 1 minute, 5 minutes, 15 minutes, 1 hour, 3 hours, 6 hours and 12 hours: eight attempts in all, over about a day.",
            "`webhook-id` is the same on every attempt. Keep the ids you have handled and ignore a repeat.",
            "Events may arrive out of order. Use `created_at`, or read the record from the API, to know the latest state.",
            "Writ does not follow redirects and refuses addresses on private networks.",
            "The endpoint's page in Settings lists recent deliveries and why any failed.",
          ],
        },
      ],
    },
    {
      id: "reference",
      title: "Reference",
      body: [
        "The reference describes every operation a key may call, with its parameters, answers and errors. It is an OpenAPI 3.1 document, so you can open it in an API client or generate a client library from it.",
      ],
    },
  ],
  reference: "Open the reference (OpenAPI, JSON)",
  apiUrlUnknown: "the address of your Writ API",
};
