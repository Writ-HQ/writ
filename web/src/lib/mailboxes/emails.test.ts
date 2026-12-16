import { describe, expect, it } from "vitest";

import { MAX_EMAIL_SUBJECT, readiness, validSubject } from "./emails";

describe("readiness", () => {
  it("follows the mailbox's state", () => {
    expect(readiness(null)).toBe("unavailable");
    expect(readiness({ available: false, mailbox: null })).toBe("unavailable");
    expect(readiness({ available: true, mailbox: null })).toBe("none");
    expect(readiness({ available: true, mailbox: { status: "working" } })).toBe("working");
    expect(readiness({ available: true, mailbox: { status: "needs_reconnect" } })).toBe("needs_reconnect");
  });
});

describe("validSubject", () => {
  it("takes one line within the limit", () => {
    expect(validSubject("About your pothole")).toBe(true);
    expect(validSubject("é".repeat(MAX_EMAIL_SUBJECT))).toBe(true);
  });

  it("refuses what the API would", () => {
    expect(validSubject("   ")).toBe(false);
    expect(validSubject("two\nlines")).toBe(false);
    expect(validSubject("x".repeat(MAX_EMAIL_SUBJECT + 1))).toBe(false);
  });
});
