import type { components } from "../api/schema.gen";
import { fromWallClock, toWallClock } from "../posts/time";
import { inLanguage } from "../shifts/shifts";

// Petitions (decision 0068): written in English, French or both, opened
// for signing on a public page, and signed by confirming from an email.
// Pure, so tests can check it.

type S = components["schemas"];
export type Petition = S["Petition"];
export type PetitionBody = S["PetitionInput"];
export type PetitionStatus = S["PetitionStatus"];
export type Signature = S["PetitionSignature"];
export type PublicPetition = S["PublicPetition"];

/** The limits the API keeps (package petitions). */
export const TITLE_MAX = 200;
export const STATEMENT_MAX = 8000;
export const ADDRESSED_TO_MAX = 200;
export const GOAL_MAX = 10_000_000;
export const TAGS_MAX = 10;
export const NAME_MAX = 100;
export const COMMENT_MAX = 500;
export const POSTAL_CODE_MAX = 10;

export const statuses = ["draft", "open", "closed"] as const satisfies readonly PetitionStatus[];

/** The list's filter: every petition, or those of one status. */
export function statusFrom(query: Record<string, string | string[] | undefined>): PetitionStatus | null {
  const s = query.status;
  return typeof s === "string" && (statuses as readonly string[]).includes(s) ? (s as PetitionStatus) : null;
}

/** A petition's title in the reader's language, or the other one. */
export const petitionTitle = (p: { title_en: string | null; title_fr: string | null }, locale: string) => inLanguage({ en: p.title_en, fr: p.title_fr }, locale);

/** How far a petition is to its goal, from 0 to 100; null without a goal. */
export function progress(signatures: number, goal: number | null): number | null {
  if (!goal) return null;
  return Math.min(100, Math.round((signatures / goal) * 100));
}

/** A petition's form as typed. The closing time is a day and a time on the workspace's clock, or neither. */
export type PetitionForm = {
  titleEn: string;
  titleFr: string;
  statementEn: string;
  statementFr: string;
  addressedTo: string;
  goal: string;
  showCount: boolean;
  askPostalCode: boolean;
  askComment: boolean;
  tagIds: string[];
  closesOn: string;
  closesAt: string;
};

export type PetitionProblem = "title" | "statement" | "addressedTo" | "goal" | "tags" | "closes";

/** The form for a new petition, or for changing one. */
export function petitionForm(p: Petition | null, zone: string): PetitionForm {
  if (!p) {
    return {
      titleEn: "",
      titleFr: "",
      statementEn: "",
      statementFr: "",
      addressedTo: "",
      goal: "",
      showCount: true,
      askPostalCode: false,
      askComment: false,
      tagIds: [],
      closesOn: "",
      closesAt: "",
    };
  }
  const closes = p.closes_at ? toWallClock(p.closes_at, zone) : null;
  return {
    titleEn: p.title_en ?? "",
    titleFr: p.title_fr ?? "",
    statementEn: p.statement_en,
    statementFr: p.statement_fr,
    addressedTo: p.addressed_to,
    goal: p.goal === null ? "" : String(p.goal),
    showCount: p.show_count,
    askPostalCode: p.ask_postal_code,
    askComment: p.ask_comment,
    tagIds: p.tag_ids,
    closesOn: closes?.date ?? "",
    closesAt: closes?.time ?? "",
  };
}

const chars = (s: string) => [...s].length;

/**
 * Checks a petition's form before it goes to the API, which checks again.
 * A statement is needed in each language that has a title only to open the
 * petition, so a draft may be saved without one. A closing day without a
 * time closes at the end of that day.
 */
export function checkPetition(f: PetitionForm, zone: string): { ok: true; body: PetitionBody } | { ok: false; problems: Partial<Record<PetitionProblem, true>> } {
  const problems: Partial<Record<PetitionProblem, true>> = {};
  const titleEn = f.titleEn.trim();
  const titleFr = f.titleFr.trim();
  if ((!titleEn && !titleFr) || chars(titleEn) > TITLE_MAX || chars(titleFr) > TITLE_MAX) problems.title = true;
  if (chars(f.statementEn) > STATEMENT_MAX || chars(f.statementFr) > STATEMENT_MAX) problems.statement = true;
  const addressedTo = f.addressedTo.trim();
  if (chars(addressedTo) > ADDRESSED_TO_MAX || /[\n\r]/.test(addressedTo)) problems.addressedTo = true;
  const typedGoal = f.goal.trim().replace(/[\s,_]/g, "");
  let goal: number | null = null;
  if (typedGoal) {
    goal = /^\d+$/.test(typedGoal) ? Number(typedGoal) : NaN;
    if (!(goal >= 1 && goal <= GOAL_MAX)) problems.goal = true;
  }
  if (f.tagIds.length > TAGS_MAX) problems.tags = true;
  let closesAt: string | null = null;
  if (f.closesOn) {
    closesAt = fromWallClock({ date: f.closesOn, time: f.closesAt || "23:59" }, zone);
    if (!closesAt) problems.closes = true;
  } else if (f.closesAt) problems.closes = true;
  if (Object.keys(problems).length) return { ok: false, problems };
  return {
    ok: true,
    body: {
      title_en: titleEn || null,
      title_fr: titleFr || null,
      statement_en: f.statementEn.trim(),
      statement_fr: f.statementFr.trim(),
      addressed_to: addressedTo,
      goal,
      show_count: f.showCount,
      ask_postal_code: f.askPostalCode,
      ask_comment: f.askComment,
      tag_ids: f.tagIds,
      closes_at: closesAt,
    },
  };
}

/** What stops a petition from opening, as the API sees it, so the page can say so before asking. */
export type OpenProblem = "statement" | "closed";

export function openProblems(p: Pick<Petition, "title_en" | "title_fr" | "statement_en" | "statement_fr" | "closes_at">, now: Date): OpenProblem[] {
  const out: OpenProblem[] = [];
  if ((p.title_en && !p.statement_en.trim()) || (p.title_fr && !p.statement_fr.trim())) out.push("statement");
  if (p.closes_at && Date.parse(p.closes_at) <= now.getTime()) out.push("closed");
  return out;
}

/** A petition's page: /{locale}/petitions/{key}. */
export function petitionLink(origin: string, locale: string, key: string): string {
  return `${origin.replace(/\/+$/, "")}/${locale}/petitions/${encodeURIComponent(key)}`;
}

/** A petition's page made to sit inside another website: /{locale}/petitions/{key}/embed. */
export function petitionEmbedLink(origin: string, locale: string, key: string): string {
  return `${petitionLink(origin, locale, key)}/embed`;
}

/** What a team pastes into its own website to show the petition there: a frame of its embed page. */
export function petitionEmbedSnippet(origin: string, locale: string, key: string, title: string): string {
  const attr = title.replace(/&/g, "&amp;").replace(/"/g, "&quot;").replace(/</g, "&lt;").replace(/>/g, "&gt;");
  return `<iframe src="${petitionEmbedLink(origin, locale, key)}" title="${attr}" width="100%" height="900" style="border:0;max-width:560px" loading="lazy"></iframe>`;
}

/** The fields the public page can put a problem beside. */
export const SIGN_FIELDS = ["first_name", "last_name", "email", "postal_code", "comment"] as const;
export type SignField = (typeof SIGN_FIELDS)[number];

/** Reads a 422 response's details into a problem for each field on the page. */
export function signProblems(error: { details?: { field?: string; code: string }[] } | undefined): Partial<Record<SignField, "required" | "invalid">> {
  const out: Partial<Record<SignField, "required" | "invalid">> = {};
  for (const d of error?.details ?? []) {
    const field = SIGN_FIELDS.find((f) => f === d.field);
    if (field && !out[field]) out[field] = d.code === "required" ? "required" : "invalid";
  }
  return out;
}

/** The signature sheet's file name, from the day it was printed. */
export function sheetFileName(day: string): string {
  return `petition-signatures-${day}`;
}
