import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";

import { describe, expect, it } from "vitest";

import { relationshipRoles, toFormValues, websiteHref } from "./organisations";

const spec = readFileSync(fileURLToPath(new URL("../../../../openapi/openapi.yaml", import.meta.url)), "utf8").split("\n");

describe("relationship roles", () => {
  it("are the contract's", () => {
    const start = spec.indexOf("    RelationshipRole:");
    const line = spec.slice(start).find((l) => l.startsWith("      enum: ["));
    expect(line).toBeDefined();
    const contract = line!.replace("      enum: [", "").replace("]", "").split(", ");
    expect([...relationshipRoles].sort()).toEqual(contract.sort());
  });
});

describe("websiteHref", () => {
  it("links only http and https", () => {
    expect(websiteHref("https://foodbank.example.ca")).toBe("https://foodbank.example.ca/");
    expect(websiteHref("javascript:alert(1)")).toBeNull();
    expect(websiteHref("not a url")).toBeNull();
    expect(websiteHref(null)).toBeNull();
  });
});

describe("toFormValues", () => {
  it("turns missing details into empty fields", () => {
    expect(
      toFormValues({ id: "x", name: "Example Club", email: null, phone: "+16135550100", website: null, notes: "", created_at: "", updated_at: "" }),
    ).toEqual({ name: "Example Club", email: "", phone: "+16135550100", website: "", notes: "" });
  });
});
