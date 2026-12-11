import { describe, expect, it } from "vitest";

import { forgetInvitation, keepInvitation, keptInvitation } from "./invitation";

const token = "a".repeat(43);

function storage() {
  const kept = new Map<string, string>();
  return () => ({ getItem: (k: string) => kept.get(k) ?? null, setItem: (k: string, v: string) => void kept.set(k, v), removeItem: (k: string) => void kept.delete(k) });
}

describe("the invitation kept for this tab", () => {
  it("is kept until forgotten", () => {
    const store = storage();
    expect(keptInvitation(store)).toBeNull();
    keepInvitation(token, store);
    expect(keptInvitation(store)).toBe(token);
    forgetInvitation(store);
    expect(keptInvitation(store)).toBeNull();
  });

  it("is a token or nothing", () => {
    const store = storage();
    keepInvitation("not a token", store);
    expect(keptInvitation(store)).toBeNull();
  });

  it("does without storage", () => {
    const refused = () => {
      throw new Error("refused");
    };
    keepInvitation(token, refused);
    forgetInvitation(refused);
    expect(keptInvitation(refused)).toBeNull();
  });
});
