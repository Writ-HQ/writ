"use server";

import { refresh } from "next/cache";
import { z } from "zod";

import { badInput, type ActionResult } from "@/lib/actions/result";
import { settle } from "@/lib/actions/server";
import { callApi } from "@/lib/api/call";
import { MAX_ALT, MAX_INTRO, MAX_NAME, MAX_TAGS, MAX_THANKS, MAX_TITLE } from "@/lib/forms/forms";
import { MAX_PICTURE_BYTES, pictureKind } from "@/lib/posts/pictures";
import { can } from "@/lib/workspace/roles";
import { actionWorkspace } from "@/lib/workspace/server";

// Changes to signup forms (decision 0023): owners and admins only
// (form.manage). Each checks its input's shape and the role; the API
// checks every rule again (tags exist, an open form needs the workspace's
// email settings, and so on).

const id = z.uuid();
const content = z
  .object({
    title: z.string().trim().min(1).max(MAX_TITLE),
    intro: z.string().trim().max(MAX_INTRO),
    thanks: z.string().trim().max(MAX_THANKS),
    picture_alt: z.string().trim().max(MAX_ALT),
  })
  .strict();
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

export type PictureProblem = "empty" | "too_large" | "not_picture";

/**
 * Gives a form its picture from `form` ("file"). The bytes go to the API
 * as they are; it reads their type, turns the picture upright and keeps
 * it without metadata (decision 0045).
 */
export async function setFormPicture(
  locale: string,
  formId: string,
  form: FormData,
): Promise<ActionResult | { ok: false; error: "file"; problem: PictureProblem }> {
  const file = form.get("file");
  if (!id.safeParse(formId).success || !(file instanceof File)) return badInput;
  const bytes = new Uint8Array(await file.arrayBuffer());
  const problem: PictureProblem | null =
    file.size === 0 ? "empty" : file.size > MAX_PICTURE_BYTES ? "too_large" : !pictureKind(bytes.subarray(0, 16)) ? "not_picture" : null;
  if (problem) return { ok: false, error: "file", problem };
  const ctx = await managing(locale);
  if (!ctx) return badInput;
  if (ctx === "denied") return denied;
  const got = await callApi(() =>
    ctx.api.PUT("/v1/tenants/{tenant_id}/signup-forms/{form_id}/picture", {
      params: { path: { tenant_id: ctx.current.id, form_id: formId } },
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

export async function removeFormPicture(locale: string, formId: string): Promise<ActionResult> {
  if (!id.safeParse(formId).success) return badInput;
  const ctx = await managing(locale);
  if (!ctx) return badInput;
  if (ctx === "denied") return denied;
  const got = await callApi(() =>
    ctx.api.DELETE("/v1/tenants/{tenant_id}/signup-forms/{form_id}/picture", { params: { path: { tenant_id: ctx.current.id, form_id: formId } } }),
  );
  const result = settle(got, ctx.session, ctx.locale, () => null);
  if (result.ok) refresh();
  return result;
}
