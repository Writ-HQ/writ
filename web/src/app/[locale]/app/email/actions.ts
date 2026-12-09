"use server";

import { refresh } from "next/cache";
import { z } from "zod";

import { badInput, type ActionResult } from "@/lib/actions/result";
import { settle } from "@/lib/actions/server";
import { callApi } from "@/lib/api/call";
import { BODY_MAX, NAME_MAX, PICTURE_ALT_MAX, SUBJECT_MAX, type MailingAudience } from "@/lib/email/email";
import { MAX_PICTURE_BYTES, pictureKind } from "@/lib/posts/pictures";
import { can, type Permission } from "@/lib/workspace/roles";
import { actionWorkspace } from "@/lib/workspace/server";

// Changes to mailings and mail settings (decision 0022). Each checks its
// input's shape and the role; the API checks every rule again (a draft
// only changes while it is a draft, sending needs the mail settings, and
// so on).

const id = z.uuid();
const content = z.object({ subject: z.string().trim().min(1).max(SUBJECT_MAX), body: z.string().trim().min(1).max(BODY_MAX) }).strict();
const fields = {
  name: z.string().trim().min(1).max(NAME_MAX),
  en: content,
  fr: content,
  list_id: id,
  require_opt_in: z.boolean(),
};
const create = z.object(fields).partial().required({ name: true, require_opt_in: true }).strict();
const update = z
  .object({
    ...fields,
    clear: z.array(z.enum(["en", "fr", "list_id"])).max(3),
    picture_alt: z
      .object({ en: z.string().trim().max(PICTURE_ALT_MAX), fr: z.string().trim().max(PICTURE_ALT_MAX) })
      .partial()
      .strict(),
  })
  .partial()
  .strict();
const settings = z
  .object({
    from_name: z.string().trim().min(1).max(100),
    reply_to: z.email().max(254),
    postal_address: z.string().trim().min(1).max(300),
  })
  .strict();

async function withRole(locale: string, permission: Permission) {
  const ctx = await actionWorkspace(locale);
  if (!ctx) return null;
  if (!can(ctx.current.role, permission)) return "denied" as const;
  return ctx;
}
const denied = { ok: false, error: "permission_denied" } as const;


export async function createMailing(locale: string, body: unknown): Promise<ActionResult<{ id: string }>> {
  const b = create.safeParse(body);
  if (!b.success) return badInput;
  const ctx = await withRole(locale, "mailing.write");
  if (!ctx) return badInput;
  if (ctx === "denied") return denied;
  const got = await callApi(() => ctx.api.POST("/v1/tenants/{tenant_id}/mailings", { params: { path: { tenant_id: ctx.current.id } }, body: b.data }));
  return settle(got, ctx.session, ctx.locale, (m) => ({ id: m.id }));
}

export async function updateMailing(locale: string, mailingId: string, body: unknown): Promise<ActionResult> {
  const b = update.safeParse(body);
  if (!id.safeParse(mailingId).success || !b.success) return badInput;
  if (Object.keys(b.data).length === 0) return { ok: true, data: null };
  const ctx = await withRole(locale, "mailing.write");
  if (!ctx) return badInput;
  if (ctx === "denied") return denied;
  const got = await callApi(() =>
    ctx.api.PATCH("/v1/tenants/{tenant_id}/mailings/{mailing_id}", { params: { path: { tenant_id: ctx.current.id, mailing_id: mailingId } }, body: b.data }),
  );
  const result = settle(got, ctx.session, ctx.locale, () => null);
  if (result.ok) refresh();
  return result;
}

/**
 * Who a saved draft would go to now (decision 0031). The page asks for it
 * after it has rendered, so a slow count never holds the page up. Changes
 * nothing, so nothing is refreshed.
 */
export async function countAudience(locale: string, mailingId: string): Promise<ActionResult<MailingAudience>> {
  if (!id.safeParse(mailingId).success) return badInput;
  const ctx = await withRole(locale, "mailing.write");
  if (!ctx) return badInput;
  if (ctx === "denied") return denied;
  const got = await callApi(() =>
    ctx.api.GET("/v1/tenants/{tenant_id}/mailings/{mailing_id}/audience", { params: { path: { tenant_id: ctx.current.id, mailing_id: mailingId } } }),
  );
  return settle(got, ctx.session, ctx.locale, (a) => a);
}

export async function deleteMailing(locale: string, mailingId: string): Promise<ActionResult> {
  if (!id.safeParse(mailingId).success) return badInput;
  const ctx = await withRole(locale, "mailing.write");
  if (!ctx) return badInput;
  if (ctx === "denied") return denied;
  const got = await callApi(() =>
    ctx.api.DELETE("/v1/tenants/{tenant_id}/mailings/{mailing_id}", { params: { path: { tenant_id: ctx.current.id, mailing_id: mailingId } } }),
  );
  return settle(got, ctx.session, ctx.locale, () => null);
}

export async function testMailing(locale: string, mailingId: string): Promise<ActionResult> {
  if (!id.safeParse(mailingId).success) return badInput;
  const ctx = await withRole(locale, "mailing.write");
  if (!ctx) return badInput;
  if (ctx === "denied") return denied;
  const got = await callApi(() =>
    ctx.api.POST("/v1/tenants/{tenant_id}/mailings/{mailing_id}/test", { params: { path: { tenant_id: ctx.current.id, mailing_id: mailingId } } }),
  );
  return settle(got, ctx.session, ctx.locale, () => null);
}

export async function sendMailing(locale: string, mailingId: string): Promise<ActionResult> {
  if (!id.safeParse(mailingId).success) return badInput;
  const ctx = await withRole(locale, "mailing.send");
  if (!ctx) return badInput;
  if (ctx === "denied") return denied;
  const got = await callApi(() =>
    ctx.api.POST("/v1/tenants/{tenant_id}/mailings/{mailing_id}/send", { params: { path: { tenant_id: ctx.current.id, mailing_id: mailingId } } }),
  );
  const result = settle(got, ctx.session, ctx.locale, () => null);
  if (result.ok) refresh();
  return result;
}

export async function cancelMailing(locale: string, mailingId: string): Promise<ActionResult> {
  if (!id.safeParse(mailingId).success) return badInput;
  const ctx = await withRole(locale, "mailing.send");
  if (!ctx) return badInput;
  if (ctx === "denied") return denied;
  const got = await callApi(() =>
    ctx.api.POST("/v1/tenants/{tenant_id}/mailings/{mailing_id}/cancel", { params: { path: { tenant_id: ctx.current.id, mailing_id: mailingId } } }),
  );
  const result = settle(got, ctx.session, ctx.locale, () => null);
  if (result.ok) refresh();
  return result;
}

export type PictureProblem = "empty" | "too_large" | "not_picture";

/**
 * Gives a draft its picture from `form` ("file"). The bytes go to the API
 * as they are; it reads their type, turns the picture upright, fits it and
 * keeps it without metadata (decision 0052).
 */
export async function setMailingPicture(
  locale: string,
  mailingId: string,
  form: FormData,
): Promise<ActionResult | { ok: false; error: "file"; problem: PictureProblem }> {
  const file = form.get("file");
  if (!id.safeParse(mailingId).success || !(file instanceof File)) return badInput;
  const bytes = new Uint8Array(await file.arrayBuffer());
  const problem: PictureProblem | null =
    file.size === 0 ? "empty" : file.size > MAX_PICTURE_BYTES ? "too_large" : !pictureKind(bytes.subarray(0, 16)) ? "not_picture" : null;
  if (problem) return { ok: false, error: "file", problem };
  const ctx = await withRole(locale, "mailing.write");
  if (!ctx) return badInput;
  if (ctx === "denied") return denied;
  const got = await callApi(() =>
    ctx.api.PUT("/v1/tenants/{tenant_id}/mailings/{mailing_id}/picture", {
      params: { path: { tenant_id: ctx.current.id, mailing_id: mailingId } },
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

export async function removeMailingPicture(locale: string, mailingId: string): Promise<ActionResult> {
  if (!id.safeParse(mailingId).success) return badInput;
  const ctx = await withRole(locale, "mailing.write");
  if (!ctx) return badInput;
  if (ctx === "denied") return denied;
  const got = await callApi(() =>
    ctx.api.DELETE("/v1/tenants/{tenant_id}/mailings/{mailing_id}/picture", { params: { path: { tenant_id: ctx.current.id, mailing_id: mailingId } } }),
  );
  const result = settle(got, ctx.session, ctx.locale, () => null);
  if (result.ok) refresh();
  return result;
}

export async function saveMailSettings(locale: string, body: unknown): Promise<ActionResult> {
  const b = settings.safeParse(body);
  if (!b.success) return badInput;
  const ctx = await withRole(locale, "mail_settings.manage");
  if (!ctx) return badInput;
  if (ctx === "denied") return denied;
  const got = await callApi(() => ctx.api.PUT("/v1/tenants/{tenant_id}/mail-settings", { params: { path: { tenant_id: ctx.current.id } }, body: b.data }));
  const result = settle(got, ctx.session, ctx.locale, () => null);
  if (result.ok) refresh();
  return result;
}
