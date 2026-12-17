import { describe, expect, it } from "vitest";

import { DEFAULT_TIME_ZONE } from "./time-zone";
import { toWorkspace, type Tenant } from "./workspace";

const tenant: Tenant = {
  id: "0190c8a2-1111-7000-8000-000000000001",
  name: "Example Office",
  slug: "example-office-a1b2",
  kind: "office",
  packs: [],
  default_locale: "en",
  time_zone: "America/Regina",
  checklist_hidden: false,
  billing: { status: "comped", trial_ends_at: null, grace_ends_at: null, read_only: false },
  sections: null,
  province: null,
  government_level: null,
  role: "staff",
  created_at: "2026-12-01T15:00:00Z",
  updated_at: "2026-12-01T15:00:00Z",
};

describe("toWorkspace", () => {
  it("takes the tenant's time zone", () => {
    expect(toWorkspace(tenant).timeZone).toBe("America/Regina");
  });

  it("is on Eastern time when an older API sends no time zone", () => {
    const older: Partial<Tenant> = { ...tenant };
    delete older.time_zone;
    expect(toWorkspace(older as Tenant).timeZone).toBe(DEFAULT_TIME_ZONE);
    expect(DEFAULT_TIME_ZONE).toBe("America/Toronto");
  });

  it("writes email in the tenant's language, English unless it chose French", () => {
    expect(toWorkspace(tenant).emailLanguage).toBe("en");
    expect(toWorkspace({ ...tenant, default_locale: "fr" }).emailLanguage).toBe("fr");
    const older: Partial<Tenant> = { ...tenant };
    delete older.default_locale;
    expect(toWorkspace(older as Tenant).emailLanguage).toBe("en");
  });

  it("says whether the getting-started checklist is hidden", () => {
    expect(toWorkspace(tenant).checklistHidden).toBe(false);
    expect(
      toWorkspace({ ...tenant, checklist_hidden: true }).checklistHidden,
    ).toBe(true);
    const older: Partial<Tenant> = { ...tenant };
    delete older.checklist_hidden;
    expect(toWorkspace(older as Tenant).checklistHidden).toBe(false);
  });

  it("takes the tenant's packs", () => {
    expect(
      toWorkspace({
        ...tenant,
        kind: "charity",
        packs: ["nonprofit", "charity_receipts"],
      }).packs,
    ).toEqual(["nonprofit", "charity_receipts"]);
    expect(toWorkspace(tenant).packs).toEqual([]);
  });

  it("has no packs when an older API sends none", () => {
    const older: Partial<Tenant> = { ...tenant, kind: "campaign" };
    delete older.packs;
    expect(toWorkspace(older as Tenant).packs).toEqual([]);
  });

  it("is on Eastern time for a zone this app does not list", () => {
    expect(
      toWorkspace({
        ...tenant,
        time_zone: "Europe/Paris" as Tenant["time_zone"],
      }).timeZone,
    ).toBe(DEFAULT_TIME_ZONE);
  });
});
