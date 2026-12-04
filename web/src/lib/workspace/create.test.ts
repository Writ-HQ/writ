import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";

import { describe, expect, it } from "vitest";

import { MAX_WORKSPACE_NAME, parseNewWorkspace, workspaceKinds } from "./create";
import { timeZones } from "./time-zone";

const read = (path: string) => readFileSync(fileURLToPath(new URL(path, import.meta.url)), "utf8");

describe("workspace kinds", () => {
  it("are the contract's", () => {
    const lines = read("../../../../openapi/openapi.yaml").split("\n");
    const start = lines.indexOf("    TenantKind:");
    expect(start).toBeGreaterThan(0);
    const line = lines.slice(start).find((l) => l.startsWith("      enum: ["));
    expect(line).toBeDefined();
    const contract = line!.replace("      enum: [", "").replace("]", "").split(", ");
    expect([...workspaceKinds].sort()).toEqual(contract.sort());
  });
});

describe("parseNewWorkspace", () => {
  it("sends the zone chosen, for each of Canada's zones", () => {
    for (const zone of timeZones) {
      expect(parseNewWorkspace({ name: "Example Office", kind: "office", timeZone: zone })).toEqual({
        ok: true,
        body: { name: "Example Office", kind: "office", time_zone: zone },
      });
    }
  });

  it("uses Eastern time when no zone is chosen", () => {
    for (const timeZone of [undefined, null, ""]) {
      const got = parseNewWorkspace({ name: "Example Campaign", kind: "campaign", timeZone });
      expect(got).toEqual({ ok: true, body: { name: "Example Campaign", kind: "campaign", time_zone: "America/Toronto" } });
    }
  });

  it("refuses a zone that is not one of Canada's", () => {
    for (const timeZone of ["Europe/Paris", "america/regina", "America/Dawson_Creek", 42]) {
      expect(parseNewWorkspace({ name: "Example Office", kind: "office", timeZone })).toEqual({ ok: false, fields: { time_zone: "invalid" } });
    }
  });

  it("trims the name and requires one, up to the API's length", () => {
    const got = parseNewWorkspace({ name: "  Example Advocacy Group  ", kind: "advocacy", timeZone: "America/St_Johns" });
    expect(got.ok && got.body.name).toBe("Example Advocacy Group");
    expect(parseNewWorkspace({ name: "   ", kind: "office" })).toEqual({ ok: false, fields: { name: "required" } });
    expect(parseNewWorkspace({ kind: "office" })).toEqual({ ok: false, fields: { name: "required" } });
    // Characters, not UTF-16 units: 200 accented letters are allowed.
    expect(parseNewWorkspace({ name: "é".repeat(MAX_WORKSPACE_NAME), kind: "office" }).ok).toBe(true);
    expect(parseNewWorkspace({ name: "😀".repeat(MAX_WORKSPACE_NAME), kind: "office" }).ok).toBe(true);
    expect(parseNewWorkspace({ name: "x".repeat(MAX_WORKSPACE_NAME + 1), kind: "office" })).toEqual({ ok: false, fields: { name: "invalid" } });
  });

  it("requires one of the kinds", () => {
    expect(parseNewWorkspace({ name: "Example Office" })).toEqual({ ok: false, fields: { kind: "required" } });
    expect(parseNewWorkspace({ name: "Example Office", kind: "party" })).toEqual({ ok: false, fields: { kind: "invalid" } });
    expect(parseNewWorkspace({ name: "Example Office", kind: "Office" })).toEqual({ ok: false, fields: { kind: "invalid" } });
  });

  it("reports every problem at once", () => {
    expect(parseNewWorkspace({ name: "", kind: "party", timeZone: "UTC" })).toEqual({
      ok: false,
      fields: { name: "required", kind: "invalid", time_zone: "invalid" },
    });
    expect(parseNewWorkspace(null)).toEqual({ ok: false, fields: { name: "required", kind: "required" } });
  });
});
