import { describe, expect, it } from "vitest";

import en from "../../../messages/en.json";
import fr from "../../../messages/fr.json";
import { errorText, type ErrorTranslator } from "./errors";
import type { ActionError } from "./result";

function translator(messages: Record<string, string>) {
  const t = (key: string) => messages[key] ?? `missing:${key}`;
  t.has = (key: string) => key in messages;
  return t as unknown as ErrorTranslator;
}

describe("errorText", () => {
  it("words a known code", () => {
    expect(errorText(translator(en.App.errors), "last_owner")).toBe(en.App.errors.last_owner);
  });

  it("falls back to the general message for a code it does not know", () => {
    expect(errorText(translator(en.App.errors), "some_new_code" as ActionError)).toBe(en.App.errors.failed);
  });

  it("has words in both languages for every code an action can return", () => {
    const codes: ActionError[] = [
      "unavailable", "failed", "bad_input", "permission_denied", "not_found", "conflict", "last_owner",
      "already_member", "too_many_invitations", "validation_failed", "rate_limited", "person_erased",
    ];
    for (const code of codes) {
      expect(en.App.errors).toHaveProperty(code);
      expect(fr.App.errors).toHaveProperty(code);
    }
  });
});
