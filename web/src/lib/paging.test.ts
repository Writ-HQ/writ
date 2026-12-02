import { describe, expect, it } from "vitest";

import { pageHref } from "./paging";

describe("pageHref", () => {
  it("adds the cursor and keeps the other parameters", () => {
    expect(pageHref("/en/app/contacts", new URLSearchParams("tag=t1"), "c2")).toBe("/en/app/contacts?tag=t1&after=c2");
  });

  it("drops the cursor to go back to the first page", () => {
    expect(pageHref("/en/app/contacts", new URLSearchParams("after=c2&tag=t1"), null)).toBe("/en/app/contacts?tag=t1");
    expect(pageHref("/en/app/contacts", new URLSearchParams("after=c2"), null)).toBe("/en/app/contacts");
  });
});
