import { describe, expect, it } from "vitest";

import { anyPreparing, fileName } from "./exports";

describe("fileName", () => {
  it("keeps the API's file name", () => {
    expect(fileName('attachment; filename="writ-people-2026-12-02.csv"')).toBe("writ-people-2026-12-02.csv");
  });

  it("falls back to a plain name for anything else", () => {
    expect(fileName(null)).toBe("writ-people.csv");
    expect(fileName('attachment; filename="../../etc/passwd"')).toBe("writ-people.csv");
    expect(fileName('attachment; filename="a\r\nSet-Cookie: x"')).toBe("writ-people.csv");
  });
});

describe("anyPreparing", () => {
  it("says when a file is still being written", () => {
    expect(anyPreparing([{ status: "ready" }, { status: "preparing" }])).toBe(true);
    expect(anyPreparing([{ status: "expired" }])).toBe(false);
  });
});
