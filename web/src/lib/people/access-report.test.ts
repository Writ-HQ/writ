import { describe, expect, it } from "vitest";

import { collect, reportFileName } from "./access-report";

describe("collect", () => {
  it("reads every page", async () => {
    const pages: Record<string, { data: number[]; next: string | null }> = {
      start: { data: [1, 2], next: "b" },
      b: { data: [3], next: "c" },
      c: { data: [4], next: null },
    };
    const seen: (string | undefined)[] = [];
    const got = await collect<number>(async (cursor) => {
      seen.push(cursor);
      const p = pages[cursor ?? "start"]!;
      return { ok: true, data: { data: p.data, page: { next_cursor: p.next } } };
    });
    expect(got).toEqual({ ok: true, items: [1, 2, 3, 4], complete: true });
    expect(seen).toEqual([undefined, "b", "c"]);
  });

  it("says when it stopped early", async () => {
    const got = await collect<number>(async () => ({ ok: true, data: { data: [1], page: { next_cursor: "more" } } }), 3);
    expect(got).toEqual({ ok: true, items: [1, 1, 1], complete: false });
  });

  it("fails as a whole when a page fails", async () => {
    let n = 0;
    const got = await collect<number>(async () => {
      n++;
      if (n === 2) return { ok: false, status: 500, problem: "unavailable" } as never;
      return { ok: true, data: { data: [n], page: { next_cursor: "x" } } };
    });
    expect(got).toEqual({ ok: false });
  });
});

describe("reportFileName", () => {
  it("names the date, not the person", () => {
    expect(reportFileName("2026-12-09")).toBe("access-report-2026-12-09");
  });
});
