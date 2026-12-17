import { readFileSync } from "node:fs";
import { join } from "node:path";

import { describe, expect, it } from "vitest";

import { CONTACTS_PER_PAGE, LIST_PAGE, pageHref } from "./paging";

describe("pageHref", () => {
  it("adds the cursor and keeps the other parameters", () => {
    expect(pageHref("/en/app/contacts", new URLSearchParams("tag=t1"), "c2")).toBe("/en/app/contacts?tag=t1&after=c2");
  });

  it("drops the cursor to go back to the first page", () => {
    expect(pageHref("/en/app/contacts", new URLSearchParams("after=c2&tag=t1"), null)).toBe("/en/app/contacts?tag=t1");
    expect(pageHref("/en/app/contacts", new URLSearchParams("after=c2"), null)).toBe("/en/app/contacts");
  });
});

describe("CONTACTS_PER_PAGE", () => {
  it("shows fifteen contacts a page, as every list does", () => {
    expect(CONTACTS_PER_PAGE).toBe(15);
  });
});

// Every list in the app pages 15 at a time (the activity log, inbox,
// cases, mailings and the rest). Their loaders import server-only code,
// so they are read as text.
describe("LIST_PAGE", () => {
  const read = (p: string) => readFileSync(join(__dirname, "..", p), "utf8");
  const lists = [
    "lib/cases/cases.ts",
    "lib/inbox/inbox.ts",
    "lib/posts/posts.ts",
    "lib/email/email.ts",
    "lib/tasks/tasks.ts",
    "lib/events/server.ts",
    "lib/shifts/server.ts",
    "lib/petitions/server.ts",
    "lib/memberships/server.ts",
    "lib/payments/server.ts",
    "app/[locale]/app/forms/page.tsx",
    "app/[locale]/app/contacts/organisations/page.tsx",
    "app/[locale]/app/settings/activity/page.tsx",
    "app/[locale]/app/settings/api-keys/page.tsx",
    "app/[locale]/app/settings/breaches/page.tsx",
    "app/[locale]/app/settings/webhooks/page.tsx",
    "app/[locale]/app/admin/accounts/page.tsx",
    "app/[locale]/app/admin/activity/page.tsx",
    "app/[locale]/app/admin/errors/page.tsx",
    "app/[locale]/app/admin/jobs/page.tsx",
    "app/[locale]/app/admin/workspaces/page.tsx",
  ];

  it("is 15, the contacts list's too", () => {
    expect(LIST_PAGE).toBe(15);
    expect(CONTACTS_PER_PAGE).toBe(LIST_PAGE);
  });

  it.each(lists)("%s asks for a page of LIST_PAGE", (p) => {
    expect(read(p)).toMatch(/limit(: | = )(opts\.limit \?\? )?LIST_PAGE/);
  });
});
