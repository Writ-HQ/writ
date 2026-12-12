import type { components } from "../api/schema.gen";
import type { FieldProblem } from "../actions/result";
import { MAX_WORKSPACE_NAME, type WorkspaceKind } from "./create";
import type { Role } from "./roles";
import type { ChosenSection } from "./workspace";

// Setting up a new workspace one question at a time (decision 0066): what
// kind it is, its name and province, its languages, what it wants to do
// first, and who to invite. The API decides what the answers make (POST
// /v1/workspace-setup/preview); this only gathers them and checks them
// before they are sent.

export type SetupGoal = components["schemas"]["SetupGoal"];
export type Province = components["schemas"]["Province"];
export type GovernmentLevel = components["schemas"]["GovernmentLevel"];
export type SetupLocale = components["schemas"]["Locale"];
export type StarterItem = components["schemas"]["StarterItem"];
export type SetupPreview = components["schemas"]["WorkspaceSetupPreview"];
export type CreateTenantBody = components["schemas"]["CreateTenantRequest"];

/** Canada's provinces and territories, in the order the form lists them. setup.test.ts checks this is the API's list. */
export const provinces = ["AB", "BC", "MB", "NB", "NL", "NS", "NT", "NU", "ON", "PE", "QC", "SK", "YT"] as const satisfies readonly Province[];

/** Levels of government, for offices and campaigns. */
export const governmentLevels = ["federal", "provincial", "municipal"] as const satisfies readonly GovernmentLevel[];

/** The languages a workspace may work in. */
export const setupLocales = ["en", "fr"] as const satisfies readonly SetupLocale[];

/** The goals, in the order the API offers them. */
export const setupGoals = ["requests", "newsletters", "social", "signups", "volunteers", "payments"] as const satisfies readonly SetupGoal[];

/** The sections a workspace may show or hide, in sidebar order. */
export const chosenSections = [
  "map",
  "casework",
  "tasks",
  "inbox",
  "replies",
  "posts",
  "email",
  "forms",
  "events",
  "petitions",
  "payments",
  "memberships",
  "shifts",
  "volunteers",
] as const satisfies readonly ChosenSection[];

/**
 * The first question's answers. A group is asked next whether it is a
 * registered charity: yes is kind charity, no is advocacy.
 */
export const kindChoices = ["office", "campaign", "group", "business"] as const;
export type KindChoice = (typeof kindChoices)[number];

/**
 * The first question's choices that make a kind the user may create (GET
 * /v1/me's workspace_kinds; campaigns only for platform admins, decision
 * 0067). A group needs both the charity and the advocacy kind, as its
 * charity answer picks between them.
 */
export function choicesFor(kinds: readonly string[]): KindChoice[] {
  return kindChoices.filter((c) => (c === "group" ? kinds.includes("charity") && kinds.includes("advocacy") : kinds.includes(c)));
}

/** Whether a kind is asked for its level of government. */
export function hasLevel(kind: WorkspaceKind | null): boolean {
  return kind === "office" || kind === "campaign";
}

/**
 * The kind the first question's answers make, or null until they are
 * complete: a group needs its charity answer.
 */
export function kindOf(choice: KindChoice | null, registeredCharity: boolean | null): WorkspaceKind | null {
  switch (choice) {
    case "office":
    case "campaign":
    case "business":
      return choice;
    case "group":
      return registeredCharity === null ? null : registeredCharity ? "charity" : "advocacy";
    default:
      return null;
  }
}

/** The screens, in order. */
export const setupSteps = ["kind", "confirm", "details", "languages", "goals", "team", "summary"] as const;
export type SetupStep = (typeof setupSteps)[number];

/** The roles a new workspace's owner may invite with. */
export const setupInviteRoles = ["admin", "staff", "volunteer"] as const satisfies readonly Role[];
export type SetupInviteRole = (typeof setupInviteRoles)[number];

/** At most this many people are invited while setting up; more from Settings. */
export const MAX_SETUP_INVITES = 10;

export type SetupInvite = { email: string; role: SetupInviteRole };

export type SetupValues = {
  name?: unknown;
  kind?: unknown;
  province?: unknown;
  governmentLevel?: unknown;
  languages?: unknown;
  goals?: unknown;
  items?: unknown;
  invites?: unknown;
};

const EMAIL = /^[^\s@]+@[^\s@]+$/;

/**
 * The request body and the invitations for what the screens gathered, or
 * each field's problem. The API checks everything again; this catches
 * what the screens should not have let through.
 */
export function parseSetup(
  values: SetupValues | null | undefined,
): { ok: true; body: CreateTenantBody; invites: SetupInvite[] } | { ok: false; fields: Record<string, FieldProblem> } {
  const fields: Record<string, FieldProblem> = {};

  const name = typeof values?.name === "string" ? values.name.trim() : "";
  if (!name) fields.name = "required";
  else if ([...name].length > MAX_WORKSPACE_NAME) fields.name = "invalid";

  const kind = values?.kind;
  const kinds: readonly unknown[] = ["office", "campaign", "advocacy", "charity", "business"];
  if (!kinds.includes(kind)) fields.kind = kind === undefined || kind === null || kind === "" ? "required" : "invalid";

  const province = values?.province;
  if (!(provinces as readonly unknown[]).includes(province)) fields.province = province === undefined || province === null || province === "" ? "required" : "invalid";

  const level = values?.governmentLevel;
  const noLevel = level === undefined || level === null || level === "";
  // A level only for a kind that has one; a bad kind is its own problem.
  const levelFits = !kinds.includes(kind) || hasLevel(kind as WorkspaceKind);
  if (!noLevel && (!(governmentLevels as readonly unknown[]).includes(level) || !levelFits)) fields.government_level = "invalid";

  const languages = distinct(values?.languages, setupLocales);
  if (!languages) fields["setup.languages"] = "invalid";
  else if (languages.length === 0) fields["setup.languages"] = "required";

  const goals = distinct(values?.goals, setupGoals);
  if (!goals) fields["setup.goals"] = "invalid";
  else if (goals.length === 0) fields["setup.goals"] = "required";

  const items = Array.isArray(values?.items) && values.items.every((i) => typeof i === "string" && i.length > 0 && i.length <= 100) ? (values.items as string[]) : null;
  if (!items || new Set(items).size !== items.length) fields["setup.items"] = "invalid";

  const invites: SetupInvite[] = [];
  const raw = values?.invites ?? [];
  if (!Array.isArray(raw) || raw.length > MAX_SETUP_INVITES) fields.invites = "invalid";
  else {
    const seen = new Set<string>();
    raw.forEach((v: unknown, i) => {
      const email = typeof (v as SetupInvite)?.email === "string" ? (v as SetupInvite).email.trim() : "";
      const role = (v as SetupInvite)?.role;
      if (!email || email.length > 320 || !EMAIL.test(email) || seen.has(email.toLowerCase())) fields[`invites.${i}`] = "invalid";
      else if (!(setupInviteRoles as readonly unknown[]).includes(role)) fields[`invites.${i}`] = "invalid";
      else {
        seen.add(email.toLowerCase());
        invites.push({ email, role });
      }
    });
  }

  if (Object.keys(fields).length) return { ok: false, fields };
  return {
    ok: true,
    body: {
      name,
      kind: kind as WorkspaceKind,
      province: province as Province,
      ...(noLevel ? {} : { government_level: level as GovernmentLevel }),
      setup: { goals: goals!, languages: languages!, items: items! },
    },
    invites,
  };
}

/** The values, if every one is allowed and none repeats; in the allowed order. */
function distinct<T extends string>(value: unknown, allowed: readonly T[]): T[] | null {
  if (!Array.isArray(value)) return null;
  if (!value.every((v) => (allowed as readonly unknown[]).includes(v))) return null;
  if (new Set(value).size !== value.length) return null;
  return allowed.filter((a) => value.includes(a));
}
