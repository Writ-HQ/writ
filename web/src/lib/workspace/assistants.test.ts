import { describe, expect, it } from "vitest";

import { assistantKinds, assistantState, isAssistantKind } from "./assistants";

describe("assistants", () => {
  it("knows each assistant the API has", () => {
    expect(assistantKinds).toEqual(["compliance_check", "intake", "briefing", "case_agent", "ask"]);
    expect(isAssistantKind("intake")).toBe(true);
    expect(isAssistantKind("everything")).toBe(false);
    expect(isAssistantKind(undefined)).toBe(false);
  });

  it("shows one that is on as on, even if it can no longer be turned on", () => {
    const base = { assistant: "intake" as const, updated_at: null };
    expect(assistantState({ ...base, available: false, enabled: true })).toBe("on");
    expect(assistantState({ ...base, available: true, enabled: false })).toBe("off");
    expect(assistantState({ ...base, available: false, enabled: false })).toBe("unavailable");
  });
});
