"use server";

import { refresh } from "next/cache";
import { z } from "zod";

import { badInput, type ActionResult } from "@/lib/actions/result";
import { settle } from "@/lib/actions/server";
import { callApi } from "@/lib/api/call";
import { MAX_INTRO, MAX_NAME, MAX_TAGS, MAX_TITLE } from "@/lib/forms/forms";
import { can } from "@/lib/workspace/roles";
import { actionWorkspace } from "@/lib/workspace/server";

// Changes to signup forms (decision 0023): owners and admins only
// (form.manage). Each checks its input's shape and the role; the API
// checks every rule again (tags exist, an open form needs the workspace's
// email settings, and so on).

const id = z.uuid();
const content = z.object({ title: z.string().trim().min(1).max(MAX_TITLE), intro: z.string().trim().max(MAX_INTRO) }).strict();
const fields = {
  name: z.string().trim().min(1).max(MAX_NAME),
  en: content,
  fr: content,
  ask_phone: z.boolean(),
  tag_ids: z.array(id).max(MAX_TAGS),
  status: z.enum(["open", "closed"]),
};
const create = z.object(fields).strict();
const update = z.object(fields).partial().strict();

async function managing(locale: string) {
  const ctx = await actionWorkspace(locale);
  if (!ctx) return null;
  if (!can(ctx.current.role, "form.manage")) return "denied" as const;
  return ctx;
}
const denied = { ok: false, error: "permission_denied" } as const;

export async function createForm(locale: string, body: unknown): Promise<ActionResult<{ id: string }>> {
  const b = create.safeParse(body);
  if (!b.success) return badInput;
  const ctx = await managing(locale);
  if (!ctx) return badInput;
  if (ctx === "denied") return denied;
  const got = await callApi(() => ctx.api.POST("/v1/tenants/{tenant_id}/signup-forms", { params: { path: { tenant_id: ctx.current.id } }, body: b.data }));
  return settle(got, ctx.session, ctx.locale, (f) => ({ id: f.id }));
}

export async function updateForm(locale: string, formId: string, body: unknown): Promise<ActionResult> {
  const b = update.safeParse(body);
  if (!id.safeParse(formId).success || !b.success) return badInput;
  if (Object.keys(b.data).length === 0) return { ok: true, data: null };
  const ctx = await managing(locale);
  if (!ctx) return badInput;
  if (ctx === "denied") return denied;
  const got = await callApi(() =>
    ctx.api.PATCH("/v1/tenants/{tenant_id}/signup-forms/{form_id}", { params: { path: { tenant_id: ctx.current.id, form_id: formId } }, body: b.data }),
  );
  const result = settle(got, ctx.session, ctx.locale, () => null);
  if (result.ok) refresh();
  return result;
}

export async function deleteForm(locale: string, formId: string): Promise<ActionResult> {
  if (!id.safeParse(formId).success) return badInput;
  const ctx = await managing(locale);
  if (!ctx) return badInput;
  if (ctx === "denied") return denied;
  const got = await callApi(() =>
    ctx.api.DELETE("/v1/tenants/{tenant_id}/signup-forms/{form_id}", { params: { path: { tenant_id: ctx.current.id, form_id: formId } } }),
  );
  return settle(got, ctx.session, ctx.locale, () => null);
}
