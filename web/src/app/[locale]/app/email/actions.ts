"use server";

import { refresh } from "next/cache";
import { z } from "zod";

import { badInput, type ActionResult } from "@/lib/actions/result";
import { settle } from "@/lib/actions/server";
import { callApi } from "@/lib/api/call";
import { AUTO_BODY_MAX, AUTO_SUBJECT_MAX, automaticKinds } from "@/lib/email/automatic";
import { cleanDomain, cleanLocalPart } from "@/lib/email/sending-domain";
import { BODY_MAX, NAME_MAX, PICTURE_ALT_MAX, SUBJECT_MAX, TEST_SHARES, type MailingAudience } from "@/lib/email/email";
import { MAX_PICTURE_BYTES, pictureKind } from "@/lib/posts/pictures";
import { can, type Permission } from "@/lib/workspace/roles";
import { actionWorkspace } from "@/lib/workspace/server";

// Changes to mailings and mail settings (decision 0022). Each checks its
// input's shape and the role; the API checks every rule again (a draft
// only changes while it is a draft, sending needs the mail settings, and
// so on).

const id = z.uuid();
const content = z
  .object({
    subject: z.string().trim().min(1).max(SUBJECT_MAX),
    body: z.string().trim().min(1).max(BODY_MAX),
  })
  .strict();
const subjectB = z.string().trim().min(1).max(SUBJECT_MAX).nullable();
const fields = {
  name: z.string().trim().min(1).max(NAME_MAX),
  en: content,
  fr: content,
  list_id: id,
  require_opt_in: z.boolean(),
  ab_test: z
    .object({
      subject_en: subjectB,
      subject_fr: subjectB,
      share: z.union(TEST_SHARES.map((n) => z.literal(n))),
      wait_hours: z.number().int().min(1).max(24),
    })
    .strict(),
};
const create = z.object(fields).partial().required({ name: true, require_opt_in: true }).strict();
const templateFields = { name: fields.name, en: content, fr: content };
const createTemplateBody = z.object(templateFields).partial().required({ name: true }).strict();
const updateTemplateBody = z
  .object({ ...templateFields, clear: z.array(z.enum(["en", "fr"])).max(2) })
  .partial()
  .strict();
const update = z
  .object({
    ...fields,
    clear: z.array(z.enum(["en", "fr", "list_id", "ab_test"])).max(4),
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

/** Sends a draft now; true when a trial workspace's large first mailing went for review instead (decision 0067). */
export async function sendMailing(locale: string, mailingId: string): Promise<ActionResult<boolean>> {
  if (!id.safeParse(mailingId).success) return badInput;
  const ctx = await withRole(locale, "mailing.send");
  if (!ctx) return badInput;
  if (ctx === "denied") return denied;
  const got = await callApi(() =>
    ctx.api.POST("/v1/tenants/{tenant_id}/mailings/{mailing_id}/send", { params: { path: { tenant_id: ctx.current.id, mailing_id: mailingId } } }),
  );
  const result = settle(got, ctx.session, ctx.locale, (m) => m.status === "in_review");
  if (result.ok) refresh();
  return result;
}

export async function cancelMailing(locale: string, mailingId: string): Promise<ActionResult> {
  if (!id.safeParse(mailingId).success) return badInput;
  const ctx = await withRole(locale, "mailing.send");
  if (!ctx) return badInput;
  if (ctx === "denied") return denied;
  const got = await callApi(() =>
    ctx.api.POST("/v1/tenants/{tenant_id}/mailings/{mailing_id}/cancel", {
      params: { path: { tenant_id: ctx.current.id, mailing_id: mailingId } },
    }),
  );
  const result = settle(got, ctx.session, ctx.locale, () => null);
  if (result.ok) refresh();
  return result;
}

/** Sends the rest of a testing mailing the chosen subject (decision 0061). Owners and admins. */
export async function chooseWinner(locale: string, mailingId: string, variant: unknown): Promise<ActionResult> {
  const v = z.enum(["a", "b"]).safeParse(variant);
  if (!id.safeParse(mailingId).success || !v.success) return badInput;
  const ctx = await withRole(locale, "mailing.send");
  if (!ctx) return badInput;
  if (ctx === "denied") return denied;
  const got = await callApi(() =>
    ctx.api.POST("/v1/tenants/{tenant_id}/mailings/{mailing_id}/winner", {
      params: { path: { tenant_id: ctx.current.id, mailing_id: mailingId } },
      body: { variant: v.data },
    }),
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

const automaticContent = z.object({ subject: z.string().trim().min(1).max(AUTO_SUBJECT_MAX), body: z.string().trim().min(1).max(AUTO_BODY_MAX) }).strict();
const automatic = z.object({ enabled: z.boolean(), en: automaticContent, fr: automaticContent, birthday_field_id: id }).partial().required({ enabled: true }).strict();

/** Turns a switch on or off and sets what it sends (decision 0051). */
export async function saveAutomatic(locale: string, kind: string, body: unknown): Promise<ActionResult> {
  const k = z.enum(automaticKinds).safeParse(kind);
  const b = automatic.safeParse(body);
  if (!k.success || !b.success) return badInput;
  const ctx = await withRole(locale, "mail_settings.manage");
  if (!ctx) return badInput;
  if (ctx === "denied") return denied;
  const got = await callApi(() =>
    ctx.api.PUT("/v1/tenants/{tenant_id}/automatic-messages/{kind}", { params: { path: { tenant_id: ctx.current.id, kind: k.data } }, body: b.data }),
  );
  const result = settle(got, ctx.session, ctx.locale, () => null);
  if (result.ok) refresh();
  return result;
}

// ---- Templates (decision 0050) ----

export async function createTemplate(locale: string, body: unknown): Promise<ActionResult<{ id: string }>> {
  const b = createTemplateBody.safeParse(body);
  if (!b.success) return badInput;
  const ctx = await withRole(locale, "mailing.write");
  if (!ctx) return badInput;
  if (ctx === "denied") return denied;
  const got = await callApi(() => ctx.api.POST("/v1/tenants/{tenant_id}/mail-templates", { params: { path: { tenant_id: ctx.current.id } }, body: b.data }));
  return settle(got, ctx.session, ctx.locale, (t) => ({ id: t.id }));
}

export async function updateTemplate(locale: string, templateId: string, body: unknown): Promise<ActionResult> {
  const b = updateTemplateBody.safeParse(body);
  if (!id.safeParse(templateId).success || !b.success) return badInput;
  if (Object.keys(b.data).length === 0) return { ok: true, data: null };
  const ctx = await withRole(locale, "mailing.write");
  if (!ctx) return badInput;
  if (ctx === "denied") return denied;
  const got = await callApi(() =>
    ctx.api.PATCH("/v1/tenants/{tenant_id}/mail-templates/{template_id}", {
      params: { path: { tenant_id: ctx.current.id, template_id: templateId } },
      body: b.data,
    }),
  );
  const result = settle(got, ctx.session, ctx.locale, () => null);
  if (result.ok) refresh();
  return result;
}

export async function deleteTemplate(locale: string, templateId: string): Promise<ActionResult> {
  if (!id.safeParse(templateId).success) return badInput;
  const ctx = await withRole(locale, "mailing.write");
  if (!ctx) return badInput;
  if (ctx === "denied") return denied;
  const got = await callApi(() =>
    ctx.api.DELETE("/v1/tenants/{tenant_id}/mail-templates/{template_id}", { params: { path: { tenant_id: ctx.current.id, template_id: templateId } } }),
  );
  const result = settle(got, ctx.session, ctx.locale, () => null);
  if (result.ok) refresh();
  return result;
}

/** Saves a mailing's text, as it is saved, as a new template named name. */
export async function saveAsTemplate(locale: string, mailingId: string, name: unknown): Promise<ActionResult<{ id: string }>> {
  const n = fields.name.safeParse(name);
  if (!id.safeParse(mailingId).success || !n.success) return badInput;
  const ctx = await withRole(locale, "mailing.write");
  if (!ctx) return badInput;
  if (ctx === "denied") return denied;
  const got = await callApi(() =>
    ctx.api.POST("/v1/tenants/{tenant_id}/mail-templates", { params: { path: { tenant_id: ctx.current.id } }, body: { name: n.data, mailing_id: mailingId } }),
  );
  return settle(got, ctx.session, ctx.locale, (t) => ({ id: t.id }));
}

/**
 * Starts a draft from a template: the API copies the template's text into
 * it. The draft is named after the template, and goes to everyone with
 * opt-in required until changed.
 */
export async function startFromTemplate(locale: string, templateId: string, name: unknown): Promise<ActionResult<{ id: string }>> {
  const n = fields.name.safeParse(name);
  if (!id.safeParse(templateId).success || !n.success) return badInput;
  const ctx = await withRole(locale, "mailing.write");
  if (!ctx) return badInput;
  if (ctx === "denied") return denied;
  const got = await callApi(() =>
    ctx.api.POST("/v1/tenants/{tenant_id}/mailings", {
      params: { path: { tenant_id: ctx.current.id } },
      body: { name: n.data, require_opt_in: true, template_id: templateId },
    }),
  );
  return settle(got, ctx.session, ctx.locale, (m) => ({ id: m.id }));
}

// ---- Scheduling (decision 0058) ----

export async function scheduleMailing(locale: string, mailingId: string, sendAt: unknown): Promise<ActionResult> {
  const at = z.iso.datetime({ offset: true }).safeParse(sendAt);
  if (!id.safeParse(mailingId).success || !at.success) return badInput;
  const ctx = await withRole(locale, "mailing.send");
  if (!ctx) return badInput;
  if (ctx === "denied") return denied;
  const got = await callApi(() =>
    ctx.api.POST("/v1/tenants/{tenant_id}/mailings/{mailing_id}/schedule", {
      params: { path: { tenant_id: ctx.current.id, mailing_id: mailingId } },
      body: { send_at: at.data },
    }),
  );
  const result = settle(got, ctx.session, ctx.locale, () => null);
  if (result.ok) refresh();
  return result;
}

export async function unscheduleMailing(locale: string, mailingId: string): Promise<ActionResult> {
  if (!id.safeParse(mailingId).success) return badInput;
  const ctx = await withRole(locale, "mailing.send");
  if (!ctx) return badInput;
  if (ctx === "denied") return denied;
  const got = await callApi(() =>
    ctx.api.POST("/v1/tenants/{tenant_id}/mailings/{mailing_id}/unschedule", { params: { path: { tenant_id: ctx.current.id, mailing_id: mailingId } } }),
  );
  const result = settle(got, ctx.session, ctx.locale, () => null);
  if (result.ok) refresh();
  return result;
}

// ---- The sending domain (decision 0091) ----

const domainBody = z.object({ domain: z.string().max(300), local_part: z.string().max(100) }).strict();
const localPartBody = z.object({ local_part: z.string().max(100) }).strict();

export async function addSendingDomain(locale: string, body: unknown): Promise<ActionResult> {
  const b = domainBody.safeParse(body);
  if (!b.success) return badInput;
  const domain = cleanDomain(b.data.domain);
  const local_part = cleanLocalPart(b.data.local_part);
  if (!domain || !local_part) return { ok: false, error: "validation_failed", fields: { ...(domain ? {} : { domain: "invalid" }), ...(local_part ? {} : { local_part: "invalid" }) } };
  const ctx = await withRole(locale, "mail_settings.manage");
  if (!ctx) return badInput;
  if (ctx === "denied") return denied;
  const got = await callApi(() =>
    ctx.api.POST("/v1/tenants/{tenant_id}/sending-domain", { params: { path: { tenant_id: ctx.current.id } }, body: { domain, local_part } }),
  );
  const result = settle(got, ctx.session, ctx.locale, () => null);
  if (result.ok) refresh();
  return result;
}

export async function changeSendingAddress(locale: string, body: unknown): Promise<ActionResult> {
  const b = localPartBody.safeParse(body);
  if (!b.success) return badInput;
  const local_part = cleanLocalPart(b.data.local_part);
  if (!local_part) return { ok: false, error: "validation_failed", fields: { local_part: "invalid" } };
  const ctx = await withRole(locale, "mail_settings.manage");
  if (!ctx) return badInput;
  if (ctx === "denied") return denied;
  const got = await callApi(() =>
    ctx.api.PATCH("/v1/tenants/{tenant_id}/sending-domain", { params: { path: { tenant_id: ctx.current.id } }, body: { local_part } }),
  );
  const result = settle(got, ctx.session, ctx.locale, () => null);
  if (result.ok) refresh();
  return result;
}

export async function removeSendingDomain(locale: string): Promise<ActionResult> {
  const ctx = await withRole(locale, "mail_settings.manage");
  if (!ctx) return badInput;
  if (ctx === "denied") return denied;
  const got = await callApi(() => ctx.api.DELETE("/v1/tenants/{tenant_id}/sending-domain", { params: { path: { tenant_id: ctx.current.id } } }));
  const result = settle(got, ctx.session, ctx.locale, () => null);
  if (result.ok) refresh();
  return result;
}

/** Asks the compliance check (decision 0095) to read a draft as it is now; the result arrives as a suggestion. */
export async function checkCompliance(locale: string, mailingId: string): Promise<ActionResult<string>> {
  if (!id.safeParse(mailingId).success) return badInput;
  const ctx = await withRole(locale, "mailing.write");
  if (!ctx) return badInput;
  if (ctx === "denied") return denied;
  const got = await callApi(() =>
    ctx.api.POST("/v1/tenants/{tenant_id}/mailings/{mailing_id}/compliance-check", { params: { path: { tenant_id: ctx.current.id, mailing_id: mailingId } } }),
  );
  return settle(got, ctx.session, ctx.locale, (q) => q.requested_at);
}

/** Puts a compliance check away once it has been read. */
export async function dismissCheck(locale: string, suggestionId: string): Promise<ActionResult> {
  if (!id.safeParse(suggestionId).success) return badInput;
  const ctx = await withRole(locale, "mailing.write");
  if (!ctx) return badInput;
  if (ctx === "denied") return denied;
  const got = await callApi(() =>
    ctx.api.POST("/v1/tenants/{tenant_id}/suggestions/{suggestion_id}/dismiss", { params: { path: { tenant_id: ctx.current.id, suggestion_id: suggestionId } } }),
  );
  const result = settle(got, ctx.session, ctx.locale, () => null);
  if (result.ok) refresh();
  return result;
}
