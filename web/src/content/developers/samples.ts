// Code samples for the developer guide, the same in both languages. They
// use only fictional values and read the key from the environment.

export const samples = {
  request: `curl "$WRIT_API_URL/v1/tenants/$WRIT_WORKSPACE_ID/people?limit=50" \\
  -H "Authorization: Bearer $WRIT_API_KEY"`,

  search: `curl "$WRIT_API_URL/v1/tenants/$WRIT_WORKSPACE_ID/people/search" \\
  -H "Authorization: Bearer $WRIT_API_KEY" \\
  -H "Content-Type: application/json" \\
  -d '{"query": "alex@example.org"}'`,

  pages: `const base = \`\${process.env.WRIT_API_URL}/v1/tenants/\${process.env.WRIT_WORKSPACE_ID}\`;
const headers = { Authorization: \`Bearer \${process.env.WRIT_API_KEY}\` };

let cursor = null;
do {
  const url = new URL(\`\${base}/people\`);
  url.searchParams.set("limit", "100");
  if (cursor) url.searchParams.set("cursor", cursor);

  const res = await fetch(url, { headers });
  if (res.status === 429) {
    const wait = Number(res.headers.get("Retry-After") ?? "1");
    await new Promise((r) => setTimeout(r, wait * 1000));
    continue;
  }
  if (!res.ok) throw new Error((await res.json()).code);

  const { data, page } = await res.json();
  for (const person of data) console.log(person.id);
  cursor = page.next_cursor;
} while (cursor);`,

  error: `{
  "code": "validation_failed",
  "message": "The request body is invalid.",
  "request_id": "7f3c2a1e9b",
  "details": [{ "field": "emails[0]", "code": "invalid", "message": "Not an email address." }]
}`,

  payload: `{
  "id": "0193a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a5b",
  "type": "person.created",
  "created_at": "2026-11-02T14:05:09Z",
  "workspace_id": "0193a1b2-0000-7000-8000-000000000001",
  "data": { "person_id": "0193a1b2-1111-7111-8111-111111111111" }
}`,

  verify: `import { createHmac, timingSafeEqual } from "node:crypto";

// secret is the endpoint's secret, "whsec_..."; body is the request body
// exactly as received, before any JSON parsing.
export function verify(secret, headers, body) {
  const id = headers["webhook-id"];
  const timestamp = headers["webhook-timestamp"];
  const signatures = headers["webhook-signature"] ?? "";

  // Refuse anything more than five minutes old or ahead.
  if (Math.abs(Date.now() / 1000 - Number(timestamp)) > 300) return false;

  const key = Buffer.from(secret.slice("whsec_".length), "base64");
  const expected = createHmac("sha256", key).update(\`\${id}.\${timestamp}.\${body}\`).digest();

  return signatures.split(" ").some((s) => {
    const [version, value] = s.split(",");
    if (version !== "v1" || !value) return false;
    const given = Buffer.from(value, "base64");
    return given.length === expected.length && timingSafeEqual(given, expected);
  });
}`,
} as const;

export type SampleKey = keyof typeof samples;
