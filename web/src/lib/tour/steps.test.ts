import { describe, expect, it } from "vitest";

import { visibleSections } from "../../components/dashboard/sections";
import { can } from "../workspace/roles";
import { tourSteps } from "./steps";

const stepsFor = (role: "owner" | "admin" | "staff" | "volunteer", packs: ("political" | "nonprofit" | "petitions" | "payments")[] = []) =>
  tourSteps(
    visibleSections(role, packs).map((s) => s.key),
    can(role, "member.manage"),
  ).map((s) => s.key);

describe("the welcome tour's steps", () => {
  it("shows an owner everything they can use, and inviting the team", () => {
    expect(stepsFor("owner", ["nonprofit"])).toEqual(["welcome", "contacts", "casework", "social", "outreach", "volunteering", "settingsTeam"]);
  });

  it("shows staff their work and their own settings", () => {
    const steps = stepsFor("staff");
    expect(steps).toContain("casework");
    expect(steps.at(-1)).toBe("settings");
  });

  it("shows a volunteer only what a volunteer can open", () => {
    const shown = visibleSections("volunteer", []).map((s) => s.key);
    const steps = tourSteps(shown, can("volunteer", "member.manage"));
    expect(steps.map((s) => s.key)).not.toContain("casework");
    expect(steps.map((s) => s.key)).not.toContain("outreach");
    for (const step of steps) if (step.section) expect(shown).toContain(step.section);
  });

  it("leaves out sections a workspace chose to hide", () => {
    const shown = visibleSections("owner", [], ["casework", "tasks"]).map((s) => s.key);
    expect(tourSteps(shown, true).map((s) => s.key)).toEqual(["welcome", "contacts", "casework", "settingsTeam"]);
  });

  it("always starts with the welcome and highlights nothing for it", () => {
    expect(tourSteps([], false)).toEqual([{ key: "welcome", section: null }]);
  });
});
