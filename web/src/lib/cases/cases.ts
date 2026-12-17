import type { components } from "../api/schema.gen";
import { isId } from "../workspace/workspace";
import { LIST_PAGE } from "../paging";

// Cases as the web app shows and edits them (decision 0015). Pure, so the
// list, the case page and the forms share it, and tests can check it.

type S = components["schemas"];
export type Case = S["Case"];
export type CaseStatus = S["CaseStatus"];
export type ConsentToAct = S["ConsentToAct"];
export type CaseNote = S["CaseNote"];
export type CaseEvent = S["CaseEvent"];
export type Topic = { id: string; name: string };
export type Teammate = { id: string; name: string };

export const statuses: readonly CaseStatus[] = ["open", "waiting", "closed"];
export const consentKinds: readonly ConsentToAct[] = ["none", "verbal", "written"];

// ---- The list ----

/** Which cases the list shows: open (open or waiting, the default), one status, or all. */
export type StatusFilter = "active" | CaseStatus | "all";

export type CaseFilters = {
  status: StatusFilter;
  topicId: string | null;
  /** A user id, "me", or "none" for unassigned. */
  assignee: string | null;
  attention: boolean;
  cursor: string | null;
};

const one = (v: string | string[] | undefined) => (typeof v === "string" ? v : undefined);

/** The list's filters from its URL, ignoring anything that is not an id or a known value. */
export function filtersFrom(params: Record<string, string | string[] | undefined>): CaseFilters {
  const status = one(params.status);
  const topic = one(params.topic);
  const assignee = one(params.assignee);
  const after = one(params.after);
  return {
    status: status === "all" || (statuses as readonly string[]).includes(status ?? "") ? (status as StatusFilter) : "active",
    topicId: topic && isId(topic) ? topic : null,
    assignee: assignee === "me" || assignee === "none" || (assignee && isId(assignee)) ? assignee : null,
    attention: one(params.attention) === "1",
    cursor: after && after.length <= 500 ? after : null,
  };
}

/** The API's query for the filters; `me` is the signed-in user's id. */
export function listQuery(f: CaseFilters, me: string) {
  return {
    limit: LIST_PAGE,
    ...(f.cursor ? { cursor: f.cursor } : {}),
    ...(f.status === "active" ? { closed: false } : f.status === "all" ? {} : { status: f.status }),
    ...(f.topicId ? { topic_id: f.topicId } : {}),
    ...(f.assignee === "none" ? { unassigned: true } : f.assignee ? { assignee_id: f.assignee === "me" ? me : f.assignee } : {}),
    ...(f.attention ? { needs_attention: true } : {}),
  };
}

// ---- Forms ----

/** What the case form holds: every value as typed; "" for empty. */
export type CaseFormValues = {
  summary: string;
  status: CaseStatus;
  topic_id: string;
  assignee_id: string;
  due_on: string;
  agency: string;
  agency_contact: string;
  agency_reference: string;
  consent_to_act: ConsentToAct;
  consent_to_act_on: string;
};

export const emptyCase: CaseFormValues = {
  summary: "",
  status: "open",
  topic_id: "",
  assignee_id: "",
  due_on: "",
  agency: "",
  agency_contact: "",
  agency_reference: "",
  consent_to_act: "none",
  consent_to_act_on: "",
};

export function caseToForm(c: Case): CaseFormValues {
  return {
    summary: c.summary,
    status: c.status,
    topic_id: c.topic?.id ?? "",
    assignee_id: c.assignee?.id ?? "",
    due_on: c.due_on ?? "",
    agency: c.agency ?? "",
    agency_contact: c.agency_contact ?? "",
    agency_reference: c.agency_reference ?? "",
    consent_to_act: c.consent_to_act,
    consent_to_act_on: c.consent_to_act_on ?? "",
  };
}

const optional = ["topic_id", "assignee_id", "due_on", "agency", "agency_contact", "agency_reference"] as const;
type Optional = (typeof optional)[number];

export type CaseCreateBody = { person_id: string; summary: string; consent_to_act?: ConsentToAct; consent_to_act_on?: string } & Partial<Record<Optional, string>>;
export type CaseUpdateBody = Partial<Omit<CaseCreateBody, "person_id">> & { status?: CaseStatus; clear?: Optional[] };

/** A new case's body: what was typed, leaving out what is empty. */
export function createBody(personId: string, v: CaseFormValues): CaseCreateBody {
  const body: CaseCreateBody = { person_id: personId, summary: v.summary.trim() };
  for (const k of optional) if (v[k].trim()) body[k] = v[k].trim();
  if (v.consent_to_act !== "none") {
    body.consent_to_act = v.consent_to_act;
    if (v.consent_to_act_on) body.consent_to_act_on = v.consent_to_act_on;
  }
  return body;
}

/** An edit's body: only what changed, with emptied optional fields in `clear`. */
export function updateBody(v: CaseFormValues, before: CaseFormValues): CaseUpdateBody {
  const body: CaseUpdateBody = {};
  if (v.summary.trim() !== before.summary.trim()) body.summary = v.summary.trim();
  if (v.status !== before.status) body.status = v.status;
  const clear: Optional[] = [];
  for (const k of optional) {
    const now = v[k].trim();
    if (now === before[k].trim()) continue;
    if (now) body[k] = now;
    else clear.push(k);
  }
  if (clear.length) body.clear = clear;
  if (v.consent_to_act !== before.consent_to_act || v.consent_to_act_on !== before.consent_to_act_on) {
    body.consent_to_act = v.consent_to_act;
    if (v.consent_to_act !== "none" && v.consent_to_act_on) body.consent_to_act_on = v.consent_to_act_on;
  }
  return body;
}

// ---- History ----

export type ChangeLine = { field: string; from: string | null; to: string | null };

/**
 * One history entry's changes as lines to show, with ids turned into names
 * where the page knows them. `person_id` (a merge) and `note_id` are left
 * out: the entry's action says enough.
 */
export function changeLines(e: Pick<CaseEvent, "changes">, names: { topics: readonly Topic[]; team: readonly Teammate[] }): ChangeLine[] {
  const named = (list: readonly { id: string; name: string }[], v: unknown) => (typeof v === "string" ? (list.find((x) => x.id === v)?.name ?? null) : null);
  const text = (v: unknown) => (v === null || v === undefined || v === "" ? null : String(v));
  return Object.entries(e.changes)
    .filter(([field]) => field !== "person_id" && field !== "note_id")
    .map(([field, c]) => {
      if (field === "topic_id") return { field, from: named(names.topics, c.from), to: named(names.topics, c.to) };
      if (field === "assignee_id") return { field, from: named(names.team, c.from), to: named(names.team, c.to) };
      return { field, from: text(c.from), to: text(c.to) };
    });
}
