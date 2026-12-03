import { describe, expect, it } from "vitest";

import { anyPreparing, fileLink, fileName } from "./exports";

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

describe("fileLink", () => {
  it("passes on a storage link", () => {
    const link =
      "https://writ-staging-files.s3.ca-central-1.amazonaws.com/tenants/t/exports/e.csv?X-Amz-Expires=300&X-Amz-Signature=abc";
    expect(fileLink(link)).toBe(link);
  });

  it("refuses anything else", () => {
    expect(fileLink(null)).toBeUndefined();
    expect(fileLink("/en/app")).toBeUndefined();
    expect(fileLink("http://files.example.test/a.csv")).toBeUndefined();
    expect(fileLink("javascript:alert(1)")).toBeUndefined();
    expect(fileLink("https://user:pw@files.example.test/a.csv")).toBeUndefined();
  });
});

describe("anyPreparing", () => {
  it("says when a file is still being written", () => {
    expect(anyPreparing([{ status: "ready" }, { status: "preparing" }])).toBe(true);
    expect(anyPreparing([{ status: "expired" }])).toBe(false);
  });
});
