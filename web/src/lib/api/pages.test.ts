import { describe, expect, it } from "vitest";

import { allPages } from "./pages";

describe("allPages", () => {
  it("follows the cursor to the end", async () => {
    const pages: Record<string, { data: number[]; page: { next_cursor: string | null } }> = {
      "": { data: [1, 2], page: { next_cursor: "b" } },
      b: { data: [3], page: { next_cursor: null } },
    };
    const seen: (string | undefined)[] = [];
    const got = await allPages(async (q) => {
      seen.push(q.cursor);
      return { ok: true, data: pages[q.cursor ?? ""]! };
    });
    expect(got).toEqual({ ok: true, data: [1, 2, 3] });
    expect(seen).toEqual([undefined, "b"]);
  });

  it("stops at the page limit", async () => {
    const got = await allPages(async () => ({ ok: true, data: { data: [1], page: { next_cursor: "again" } } }), 3);
    expect(got).toEqual({ ok: true, data: [1, 1, 1] });
  });

  it("passes a failure on", async () => {
    expect(await allPages(async () => ({ ok: false, problem: "unavailable" }))).toEqual({ ok: false, problem: "unavailable" });
  });
});
