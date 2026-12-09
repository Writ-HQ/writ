import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";

import { describe, expect, it } from "vitest";

import { automaticKinds, toAutomaticInput, toFormValues, type AutomaticFormValues } from "./automatic";

const spec = readFileSync(fileURLToPath(new URL("../../../../openapi/openapi.yaml", import.meta.url)), "utf8").split("\n");

const empty: AutomaticFormValues = { enabled: false, enSubject: "", enBody: "", frSubject: "", frBody: "", fieldId: "" };

describe("automatic kinds", () => {
  it("are the contract's", () => {
    const start = spec.indexOf("    AutomaticKind:");
    const line = spec.slice(start).find((l) => l.startsWith("      enum: ["));
    expect(line).toBeDefined();
    expect([...automaticKinds].sort()).toEqual(line!.replace("      enum: [", "").replace("]", "").split(", ").sort());
  });
});

describe("toAutomaticInput", () => {
  it("leaves out a language not written, and trims", () => {
    expect(toAutomaticInput("welcome", { ...empty, enabled: true, frSubject: " Bienvenue ", frBody: "Bonjour {first_name}" })).toEqual({
      ok: true,
      input: { enabled: true, fr: { subject: "Bienvenue", body: "Bonjour {first_name}" } },
    });
  });

  it("says what is missing", () => {
    expect(toAutomaticInput("welcome", { ...empty, enSubject: "Hello" })).toEqual({ ok: false, problems: { enBody: "bodyMissing" } });
    expect(toAutomaticInput("welcome", { ...empty, enabled: true })).toEqual({ ok: false, problems: { enSubject: "noLanguage" } });
    expect(toAutomaticInput("birthday", { ...empty, enabled: true, enSubject: "Hi", enBody: "Happy birthday" })).toEqual({
      ok: false,
      problems: { fieldId: "noField" },
    });
  });

  it("lets a switch be off with nothing written", () => {
    expect(toAutomaticInput("birthday", empty)).toEqual({ ok: true, input: { enabled: false } });
  });

  it("sends the case reminder only on or off", () => {
    expect(toAutomaticInput("case_quiet", { ...empty, enabled: true, enSubject: "ignored" })).toEqual({ ok: true, input: { enabled: true } });
  });
});

describe("toFormValues", () => {
  it("turns a switch never saved into an empty form", () => {
    expect(
      toFormValues({ kind: "birthday", enabled: false, en: null, fr: null, birthday_field_id: null, sent_last_30_days: 0, updated_at: null }),
    ).toEqual(empty);
  });
});
