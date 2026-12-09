import { describe, expect, it } from "vitest";

import { DEFAULT_TIME_ZONE } from "./time-zone";
import { toWorkspace, type Tenant } from "./workspace";

const tenant: Tenant = {
  id: "0190c8a2-1111-7000-8000-000000000001",
  name: "Example Office",
  slug: "example-office-a1b2",
  kind: "office",
  default_locale: "en",
  time_zone: "America/Regina",
  checklist_hidden: false,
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

  it("says whether the getting-started checklist is hidden", () => {
    expect(toWorkspace(tenant).checklistHidden).toBe(false);
    expect(toWorkspace({ ...tenant, checklist_hidden: true }).checklistHidden).toBe(true);
    const older: Partial<Tenant> = { ...tenant };
    delete older.checklist_hidden;
    expect(toWorkspace(older as Tenant).checklistHidden).toBe(false);
  });

  it("is on Eastern time for a zone this app does not list", () => {
    expect(toWorkspace({ ...tenant, time_zone: "Europe/Paris" as Tenant["time_zone"] }).timeZone).toBe(DEFAULT_TIME_ZONE);
  });
});
