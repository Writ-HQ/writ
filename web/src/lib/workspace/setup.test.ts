import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";

import { describe, expect, it } from "vitest";

import { choicesFor, chosenSections, governmentLevels, kindOf, MAX_SETUP_INVITES, parseSetup, provinces, setupGoals, setupLocales, type SetupValues } from "./setup";

const spec = readFileSync(fileURLToPath(new URL("../../../../openapi/openapi.yaml", import.meta.url)), "utf8").split("\n");

/** A schema's enum in the contract, from its one-line `enum: [...]`. */
function contractEnum(schema: string): string[] {
  const start = spec.indexOf(`    ${schema}:`);
  expect(start, schema).toBeGreaterThan(0);
  const line = spec.slice(start).find((l) => l.startsWith("      enum: ["));
  expect(line, schema).toBeDefined();
  return line!.replace("      enum: [", "").replace("]", "").split(", ");
}

describe("the lists", () => {
  it("are the contract's", () => {
    expect([...provinces].sort()).toEqual(contractEnum("Province").sort());
    expect([...governmentLevels].sort()).toEqual(contractEnum("GovernmentLevel").sort());
    expect([...setupGoals]).toEqual(contractEnum("SetupGoal"));
    expect([...chosenSections]).toEqual(contractEnum("Section"));
    expect([...setupLocales].sort()).toEqual(contractEnum("Locale").sort());
  });
});

describe("choicesFor", () => {
  it("offers every choice when every kind is allowed", () => {
    expect(choicesFor(["office", "campaign", "advocacy", "charity", "business"])).toEqual(["office", "campaign", "group", "business"]);
  });
  it("leaves campaigns out for anyone but a platform admin", () => {
    expect(choicesFor(["office", "advocacy", "charity", "business"])).toEqual(["office", "group", "business"]);
  });
  it("offers a group only when its answer can make either kind", () => {
    expect(choicesFor(["office", "advocacy"])).toEqual(["office"]);
    expect(choicesFor([])).toEqual([]);
  });
});

describe("kindOf", () => {
  it("takes an office, a campaign or a business as it is", () => {
    expect(kindOf("office", null)).toBe("office");
    expect(kindOf("campaign", null)).toBe("campaign");
    expect(kindOf("business", null)).toBe("business");
  });

  it("makes a group a charity only when it is registered, and waits for the answer", () => {
    expect(kindOf("group", true)).toBe("charity");
    expect(kindOf("group", false)).toBe("advocacy");
    expect(kindOf("group", null)).toBeNull();
    expect(kindOf(null, null)).toBeNull();
  });
});

const good: SetupValues = {
  name: "  Example Office ",
  kind: "office",
  province: "SK",
  governmentLevel: "provincial",
  languages: ["fr", "en"],
  goals: ["newsletters", "requests"],
  items: ["tag.newsletter", "topic.housing"],
  invites: [{ email: "sam.example@example.test", role: "staff" }],
};

describe("parseSetup", () => {
  it("sends the answers in the contract's order, with the invitations apart", () => {
    expect(parseSetup(good)).toEqual({
      ok: true,
      body: {
        name: "Example Office",
        kind: "office",
        province: "SK",
        government_level: "provincial",
        setup: { goals: ["requests", "newsletters"], languages: ["en", "fr"], items: ["tag.newsletter", "topic.housing"] },
      },
      invites: [{ email: "sam.example@example.test", role: "staff" }],
    });
  });

  it("sends no level when none was chosen", () => {
    const got = parseSetup({ ...good, kind: "charity", governmentLevel: null });
    expect(got.ok && got.body.government_level).toBeUndefined();
  });

  it("refuses a level for a kind that has none", () => {
    expect(parseSetup({ ...good, kind: "business" })).toMatchObject({ ok: false, fields: { government_level: "invalid" } });
  });

  it("needs a name, a kind, a province, a language and a goal", () => {
    expect(parseSetup({ ...good, name: " ", kind: "", province: "", languages: [], goals: [] })).toEqual({
      ok: false,
      fields: { name: "required", kind: "required", province: "required", "setup.languages": "required", "setup.goals": "required" },
    });
  });

  it("refuses values the API does not know, and repeats", () => {
    expect(parseSetup({ ...good, kind: "club", province: "XX", languages: ["en", "en"], goals: ["fun"], items: ["a", "a"] })).toEqual({
      ok: false,
      fields: { kind: "invalid", province: "invalid", "setup.languages": "invalid", "setup.goals": "invalid", "setup.items": "invalid" },
    });
  });

  it("allows no items and no invitations", () => {
    expect(parseSetup({ ...good, items: [], invites: [] })).toMatchObject({ ok: true, invites: [] });
  });

  it("refuses an owner, a bad address, a repeated one or too many invitations", () => {
    expect(parseSetup({ ...good, invites: [{ email: "a@example.test", role: "owner" }] })).toMatchObject({ ok: false, fields: { "invites.0": "invalid" } });
    expect(parseSetup({ ...good, invites: [{ email: "not an address", role: "staff" }] })).toMatchObject({ ok: false, fields: { "invites.0": "invalid" } });
    expect(
      parseSetup({
        ...good,
        invites: [
          { email: "a@example.test", role: "staff" },
          { email: "A@example.test", role: "admin" },
        ],
      }),
    ).toMatchObject({ ok: false, fields: { "invites.1": "invalid" } });
    const many = Array.from({ length: MAX_SETUP_INVITES + 1 }, (_, i) => ({ email: `p${i}@example.test`, role: "staff" }));
    expect(parseSetup({ ...good, invites: many })).toMatchObject({ ok: false, fields: { invites: "invalid" } });
  });
});
