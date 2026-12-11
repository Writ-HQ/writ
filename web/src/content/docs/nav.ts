// The documentation's pages, in the order of the sidebar and of the
// "previous" and "next" links. Their text is in en.ts and fr.ts.

export const DOC_GROUPS = [
  { key: "start", pages: ["quickstart", "workspace", "team", "import"] },
  { key: "people", pages: ["contacts", "lists", "consent", "tasks", "casework"] },
  { key: "outreach", pages: ["email", "automatic-messages", "signup-forms", "inbox", "posts"] },
  { key: "supporters", pages: ["volunteers", "memberships", "petitions", "payments"] },
  { key: "account", pages: ["sign-in", "privacy-data", "troubleshooting"] },
] as const;

export type DocGroup = (typeof DOC_GROUPS)[number]["key"];
export type DocSlug = (typeof DOC_GROUPS)[number]["pages"][number];

export const DOC_SLUGS: DocSlug[] = DOC_GROUPS.flatMap((g) => [...g.pages]);

/** Marked "New" in the sidebar. */
export const NEW_DOCS: ReadonlySet<DocSlug> = new Set<DocSlug>(["tasks", "automatic-messages", "volunteers", "memberships", "petitions", "payments"]);

/** A page: its body is Markdown, as markdown.ts reads it. */
export type Doc = { title: string; description: string; body: string };
