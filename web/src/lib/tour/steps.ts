import type { SectionKey } from "../../components/dashboard/sections";

// The welcome tour's steps (shown once per person, the first time they open
// a workspace). Each step but the first is about some sections; a step is
// left out when the person sees none of them, so the tour never points at
// something their role, the workspace's packs or its chosen sections hide.
// The sidebar decides what is shown (visibleSections), and this follows it.

export type TourStepKey = "welcome" | "contacts" | "casework" | "social" | "outreach" | "volunteering" | "settings" | "settingsTeam";

export type TourStep = {
  key: TourStepKey;
  /** The section the step highlights in the sidebar; none for the welcome. */
  section: SectionKey | null;
};

/** The steps in order, each with the sections it is about. */
const STEPS: readonly { key: Exclude<TourStepKey, "settingsTeam">; sections: readonly SectionKey[] }[] = [
  { key: "welcome", sections: [] },
  { key: "contacts", sections: ["contacts"] },
  { key: "casework", sections: ["casework", "tasks"] },
  { key: "social", sections: ["inbox", "replies", "posts"] },
  { key: "outreach", sections: ["email", "forms", "events", "petitions", "payments", "memberships"] },
  { key: "volunteering", sections: ["shifts", "volunteers"] },
  { key: "settings", sections: ["settings"] },
];

/**
 * The steps for someone who sees these sections. Settings talks about
 * inviting the team to those who may (member.manage), and about their own
 * profile to everyone else.
 */
export function tourSteps(shown: readonly SectionKey[], canInvite: boolean): TourStep[] {
  const steps: TourStep[] = [];
  for (const step of STEPS) {
    if (step.sections.length === 0) {
      steps.push({ key: step.key, section: null });
      continue;
    }
    const first = step.sections.find((s) => shown.includes(s));
    if (!first) continue;
    steps.push({ key: step.key === "settings" && canInvite ? "settingsTeam" : step.key, section: first });
  }
  return steps;
}
