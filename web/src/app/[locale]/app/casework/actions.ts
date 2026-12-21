"use server";

import { refresh } from "next/cache";
import { z } from "zod";

import { callApi } from "@/lib/api/call";
import { badInput, type ActionResult } from "@/lib/actions/result";
import { settle } from "@/lib/actions/server";
import { consentKinds, statuses } from "@/lib/cases/cases";
import { documentProblem, MAX_DOCUMENT_NAME, type DocumentProblem } from "@/lib/cases/documents";
import { can, type Permission } from "@/lib/workspace/roles";
import { actionWorkspace } from "@/lib/workspace/server";

// Changes to cases (decision 0015). Each checks its input's shape and the
// role; the API checks every rule again (the assignee works on cases, a
// date of consent is not in the future, and so on).

const id = z.uuid();
const day = z.iso.date();
const optional = ["topic_id", "assignee_id", "due_on", "agency", "agency_contact", "agency_reference"] as const;

const fields = {
  summary: z.string().trim().min(1).max(200),
  topic_id: id,
  assignee_id: id,
  due_on: day,
  agency: z.string().max(100),
  agency_contact: z.string().max(200),
  agency_reference: z.string().max(100),
  consent_to_act: z.enum(consentKinds as [string, ...string[]]),
  consent_to_act_on: day,
};

const create = z.object({ person_id: id, ...fields }).partial().required({ person_id: true, summary: true }).strict();
const update = z
  .object({ ...fields, status: z.enum(statuses as [string, ...string[]]), clear: z.array(z.enum(optional)).max(optional.length) })
  .partial()
  .strict();

async function withRole(locale: string, permission: Permission) {
  const ctx = await actionWorkspace(locale);
  if (!ctx) return null;
  if (!can(ctx.current.role, permission)) return "denied" as const;
  return ctx;
}
const denied = { ok: false, error: "permission_denied" } as const;

export async function createCase(locale: string, body: unknown): Promise<ActionResult<{ id: string }>> {
  const b = create.safeParse(body);
  if (!b.success) return badInput;
  const ctx = await withRole(locale, "case.write");
  if (!ctx) return badInput;
  if (ctx === "denied") return denied;
  const got = await callApi(() => ctx.api.POST("/v1/tenants/{tenant_id}/cases", { params: { path: { tenant_id: ctx.current.id } }, body: b.data as never }));
  return settle(got, ctx.session, ctx.locale, (c) => ({ id: c.id }));
}

export async function updateCase(locale: string, caseId: string, body: unknown): Promise<ActionResult> {
  const b = update.safeParse(body);
  if (!id.safeParse(caseId).success || !b.success) return badInput;
  if (Object.keys(b.data).length === 0) return { ok: true, data: null };
  const ctx = await withRole(locale, "case.write");
  if (!ctx) return badInput;
  if (ctx === "denied") return denied;
  const got = await callApi(() =>
    ctx.api.PATCH("/v1/tenants/{tenant_id}/cases/{case_id}", { params: { path: { tenant_id: ctx.current.id, case_id: caseId } }, body: b.data as never }),
  );
  const result = settle(got, ctx.session, ctx.locale, () => null);
  if (result.ok) refresh();
  return result;
}

export async function addNote(locale: string, caseId: string, text: string): Promise<ActionResult> {
  const body = z.string().trim().min(1).max(10_000).safeParse(text);
  if (!id.safeParse(caseId).success || !body.success) return badInput;
  const ctx = await withRole(locale, "case.write");
  if (!ctx) return badInput;
  if (ctx === "denied") return denied;
  const got = await callApi(() =>
    ctx.api.POST("/v1/tenants/{tenant_id}/cases/{case_id}/notes", { params: { path: { tenant_id: ctx.current.id, case_id: caseId } }, body: { body: body.data } }),
  );
  const result = settle(got, ctx.session, ctx.locale, () => null);
  if (result.ok) refresh();
  return result;
}

export async function deleteCase(locale: string, caseId: string): Promise<ActionResult> {
  if (!id.safeParse(caseId).success) return badInput;
  const ctx = await withRole(locale, "case.delete");
  if (!ctx) return badInput;
  if (ctx === "denied") return denied;
  const got = await callApi(() => ctx.api.DELETE("/v1/tenants/{tenant_id}/cases/{case_id}", { params: { path: { tenant_id: ctx.current.id, case_id: caseId } } }));
  return settle(got, ctx.session, ctx.locale, () => null);
}

export async function restoreCase(locale: string, caseId: string): Promise<ActionResult> {
  if (!id.safeParse(caseId).success) return badInput;
  const ctx = await withRole(locale, "case.delete");
  if (!ctx) return badInput;
  if (ctx === "denied") return denied;
  const got = await callApi(() =>
    ctx.api.POST("/v1/tenants/{tenant_id}/cases/{case_id}/restore", { params: { path: { tenant_id: ctx.current.id, case_id: caseId } } }),
  );
  const result = settle(got, ctx.session, ctx.locale, () => null);
  if (result.ok) refresh();
  return result;
}

export async function createTopic(locale: string, name: string): Promise<ActionResult> {
  const n = z.string().trim().min(1).max(60).safeParse(name);
  if (!n.success) return { ok: false, error: "validation_failed", fields: { name: "invalid" } };
  const ctx = await withRole(locale, "topic.manage");
  if (!ctx) return badInput;
  if (ctx === "denied") return denied;
  const got = await callApi(() => ctx.api.POST("/v1/tenants/{tenant_id}/case-topics", { params: { path: { tenant_id: ctx.current.id } }, body: { name: n.data } }));
  const result = settle(got, ctx.session, ctx.locale, () => null);
  if (result.ok) refresh();
  return result;
}

/** Renames a topic on every case filed under it: owners and admins. */
export async function renameTopic(locale: string, topicId: string, name: string): Promise<ActionResult> {
  if (!id.safeParse(topicId).success) return badInput;
  const n = z.string().trim().min(1).max(60).safeParse(name);
  if (!n.success) return { ok: false, error: "validation_failed", fields: { name: "invalid" } };
  const ctx = await withRole(locale, "topic.manage");
  if (!ctx) return badInput;
  if (ctx === "denied") return denied;
  const got = await callApi(() =>
    ctx.api.PATCH("/v1/tenants/{tenant_id}/case-topics/{topic_id}", {
      params: { path: { tenant_id: ctx.current.id, topic_id: topicId } },
      body: { name: n.data },
    }),
  );
  const result = settle(got, ctx.session, ctx.locale, () => null);
  if (result.ok) refresh();
  return result;
}

export async function deleteTopic(locale: string, topicId: string): Promise<ActionResult> {
  if (!id.safeParse(topicId).success) return badInput;
  const ctx = await withRole(locale, "topic.manage");
  if (!ctx) return badInput;
  if (ctx === "denied") return denied;
  const got = await callApi(() =>
    ctx.api.DELETE("/v1/tenants/{tenant_id}/case-topics/{topic_id}", { params: { path: { tenant_id: ctx.current.id, topic_id: topicId } } }),
  );
  const result = settle(got, ctx.session, ctx.locale, () => null);
  if (result.ok) refresh();
  return result;
}

/**
 * Adds the file in `form` ("file") to a case, named `name`. Its bytes go
 * to the API as they are: the API reads its type from them and keeps it
 * closed until the malware scan passes (decision 0036).
 */
export async function uploadDocument(
  locale: string,
  caseId: string,
  name: string,
  form: FormData,
): Promise<ActionResult | { ok: false; error: "file"; problem: DocumentProblem }> {
  const file = form.get("file");
  const n = z.string().trim().min(1).max(MAX_DOCUMENT_NAME * 4).refine((s) => [...s].length <= MAX_DOCUMENT_NAME).safeParse(name);
  if (!(file instanceof File) || !id.safeParse(caseId).success || !n.success) return badInput;
  const bytes = new Uint8Array(await file.arrayBuffer());
  const problem = documentProblem(file.size, bytes.subarray(0, 16));
  if (problem) return { ok: false, error: "file", problem };
  const ctx = await withRole(locale, "case.write");
  if (!ctx) return badInput;
  if (ctx === "denied") return denied;
  const got = await callApi(() =>
    ctx.api.POST("/v1/tenants/{tenant_id}/cases/{case_id}/documents", {
      params: { path: { tenant_id: ctx.current.id, case_id: caseId }, query: { name: n.data } },
      // The schema types the body as text; the bytes go as they are.
      body: bytes as unknown as string,
      bodySerializer: (b: unknown) => b as BodyInit,
      headers: { "Content-Type": "application/octet-stream" },
    }),
  );
  const result = settle(got, ctx.session, ctx.locale, () => null);
  if (result.ok) refresh();
  return result;
}

export async function deleteDocument(locale: string, caseId: string, documentId: string): Promise<ActionResult> {
  if (!id.safeParse(caseId).success || !id.safeParse(documentId).success) return badInput;
  const ctx = await withRole(locale, "case.delete");
  if (!ctx) return badInput;
  if (ctx === "denied") return denied;
  const got = await callApi(() =>
    ctx.api.DELETE("/v1/tenants/{tenant_id}/cases/{case_id}/documents/{document_id}", {
      params: { path: { tenant_id: ctx.current.id, case_id: caseId, document_id: documentId } },
    }),
  );
  const result = settle(got, ctx.session, ctx.locale, () => null);
  if (result.ok) refresh();
  return result;
}

// Email forwarded to cases (decision 0037).

export async function rotateMailbox(locale: string): Promise<ActionResult<{ address: string }>> {
  const ctx = await withRole(locale, "mail_settings.manage");
  if (!ctx) return badInput;
  if (ctx === "denied") return denied;
  const got = await callApi(() => ctx.api.POST("/v1/tenants/{tenant_id}/case-mailbox/rotate", { params: { path: { tenant_id: ctx.current.id } } }));
  const result = settle(got, ctx.session, ctx.locale, (m) => ({ address: m.address }));
  if (result.ok) refresh();
  return result;
}

export async function fileEmail(locale: string, emailId: string, caseNumber: number): Promise<ActionResult<{ caseId: string }>> {
  if (!id.safeParse(emailId).success || !z.number().int().min(1).max(999_999_999_999).safeParse(caseNumber).success) return badInput;
  const ctx = await withRole(locale, "case.write");
  if (!ctx) return badInput;
  if (ctx === "denied") return denied;
  const got = await callApi(() =>
    ctx.api.POST("/v1/tenants/{tenant_id}/case-emails/{email_id}/file", {
      params: { path: { tenant_id: ctx.current.id, email_id: emailId } },
      body: { case_number: caseNumber },
    }),
  );
  const result = settle(got, ctx.session, ctx.locale, (e) => ({ caseId: e.case?.id ?? "" }));
  if (result.ok) refresh();
  return result;
}

export async function deleteEmail(locale: string, emailId: string): Promise<ActionResult> {
  if (!id.safeParse(emailId).success) return badInput;
  const ctx = await withRole(locale, "case.delete");
  if (!ctx) return badInput;
  if (ctx === "denied") return denied;
  const got = await callApi(() =>
    ctx.api.DELETE("/v1/tenants/{tenant_id}/case-emails/{email_id}", { params: { path: { tenant_id: ctx.current.id, email_id: emailId } } }),
  );
  const result = settle(got, ctx.session, ctx.locale, () => null);
  if (result.ok) refresh();
  return result;
}

/** Asks the intake assistant to read an email waiting to be filed (decision 0096). */
export async function askIntake(locale: string, emailId: string): Promise<ActionResult<string>> {
  if (!id.safeParse(emailId).success) return badInput;
  const ctx = await withRole(locale, "case.write");
  if (!ctx) return badInput;
  if (ctx === "denied") return denied;
  const got = await callApi(() =>
    ctx.api.POST("/v1/tenants/{tenant_id}/case-emails/{email_id}/intake", { params: { path: { tenant_id: ctx.current.id, email_id: emailId } } }),
  );
  return settle(got, ctx.session, ctx.locale, (q) => q.requested_at);
}

/** Does what the intake assistant proposed: the person, the case, and filing the email. */
export async function approveIntake(locale: string, suggestionId: string, summary: string): Promise<ActionResult<{ caseId: string }>> {
  const trimmed = summary.trim();
  if (!id.safeParse(suggestionId).success || trimmed.length > 200) return badInput;
  const ctx = await withRole(locale, "case.write");
  if (!ctx) return badInput;
  if (ctx === "denied") return denied;
  const got = await callApi(() =>
    ctx.api.POST("/v1/tenants/{tenant_id}/suggestions/{suggestion_id}/approve", {
      params: { path: { tenant_id: ctx.current.id, suggestion_id: suggestionId } },
      body: trimmed ? { summary: trimmed } : {},
    }),
  );
  const result = settle(got, ctx.session, ctx.locale, (a) => ({ caseId: a.case_id ?? "" }));
  if (result.ok) refresh();
  return result;
}

/** Puts the intake assistant's proposal away. */
export async function dismissIntake(locale: string, suggestionId: string): Promise<ActionResult> {
  if (!id.safeParse(suggestionId).success) return badInput;
  const ctx = await withRole(locale, "case.write");
  if (!ctx) return badInput;
  if (ctx === "denied") return denied;
  const got = await callApi(() =>
    ctx.api.POST("/v1/tenants/{tenant_id}/suggestions/{suggestion_id}/dismiss", { params: { path: { tenant_id: ctx.current.id, suggestion_id: suggestionId } } }),
  );
  const result = settle(got, ctx.session, ctx.locale, () => null);
  if (result.ok) refresh();
  return result;
}

// Agencies (decision 0098): owners and admins keep the list the case
// agent writes to.
const agencyInput = z
  .object({ name: z.string().trim().min(1).max(100), email: z.string().trim().min(3).max(254), response_days: z.number().int().min(1).max(90) })
  .strict();

export type AgencyFields = z.input<typeof agencyInput>;

/** Adds an agency: owners and admins. */
export async function createAgency(locale: string, input: AgencyFields): Promise<ActionResult> {
  const a = agencyInput.safeParse(input);
  if (!a.success) return { ok: false, error: "validation_failed" };
  const ctx = await withRole(locale, "topic.manage");
  if (!ctx) return badInput;
  if (ctx === "denied") return denied;
  const got = await callApi(() => ctx.api.POST("/v1/tenants/{tenant_id}/agencies", { params: { path: { tenant_id: ctx.current.id } }, body: a.data }));
  const result = settle(got, ctx.session, ctx.locale, () => null);
  if (result.ok) refresh();
  return result;
}

/** Changes an agency: owners and admins. */
export async function updateAgency(locale: string, agencyId: string, input: AgencyFields): Promise<ActionResult> {
  const a = agencyInput.safeParse(input);
  if (!id.safeParse(agencyId).success) return badInput;
  if (!a.success) return { ok: false, error: "validation_failed" };
  const ctx = await withRole(locale, "topic.manage");
  if (!ctx) return badInput;
  if (ctx === "denied") return denied;
  const got = await callApi(() =>
    ctx.api.PUT("/v1/tenants/{tenant_id}/agencies/{agency_id}", { params: { path: { tenant_id: ctx.current.id, agency_id: agencyId } }, body: a.data }),
  );
  const result = settle(got, ctx.session, ctx.locale, () => null);
  if (result.ok) refresh();
  return result;
}

/** Takes an agency off the list: owners and admins. */
export async function deleteAgency(locale: string, agencyId: string): Promise<ActionResult> {
  if (!id.safeParse(agencyId).success) return badInput;
  const ctx = await withRole(locale, "topic.manage");
  if (!ctx) return badInput;
  if (ctx === "denied") return denied;
  const got = await callApi(() =>
    ctx.api.DELETE("/v1/tenants/{tenant_id}/agencies/{agency_id}", { params: { path: { tenant_id: ctx.current.id, agency_id: agencyId } } }),
  );
  const result = settle(got, ctx.session, ctx.locale, () => null);
  if (result.ok) refresh();
  return result;
}

/** Starts, pauses or stops the case agent on a case (decision 0098). */
export async function setCaseAgent(locale: string, caseId: string, state: "active" | "paused" | "stopped"): Promise<ActionResult> {
  if (!id.safeParse(caseId).success || !["active", "paused", "stopped"].includes(state)) return badInput;
  const ctx = await withRole(locale, "case.write");
  if (!ctx) return badInput;
  if (ctx === "denied") return denied;
  const got = await callApi(() =>
    ctx.api.PUT("/v1/tenants/{tenant_id}/cases/{case_id}/agent", { params: { path: { tenant_id: ctx.current.id, case_id: caseId } }, body: { state } }),
  );
  const result = settle(got, ctx.session, ctx.locale, () => null);
  if (result.ok) refresh();
  return result;
}

const stepEdits = z
  .object({ subject: z.string().trim().max(200), text: z.string().trim().max(4000), note: z.string().trim().max(2000) })
  .partial()
  .strict();

export type StepEdits = z.input<typeof stepEdits>;

/** Does the case agent's step, with the person's changes. */
export async function approveStep(locale: string, suggestionId: string, edits: StepEdits): Promise<ActionResult> {
  const e = stepEdits.safeParse(edits);
  if (!id.safeParse(suggestionId).success || !e.success) return badInput;
  const body = Object.fromEntries(Object.entries(e.data).filter(([, v]) => v));
  const ctx = await withRole(locale, "case.write");
  if (!ctx) return badInput;
  if (ctx === "denied") return denied;
  const got = await callApi(() =>
    ctx.api.POST("/v1/tenants/{tenant_id}/suggestions/{suggestion_id}/approve", {
      params: { path: { tenant_id: ctx.current.id, suggestion_id: suggestionId } },
      body,
    }),
  );
  const result = settle(got, ctx.session, ctx.locale, () => null);
  if (result.ok) refresh();
  return result;
}
