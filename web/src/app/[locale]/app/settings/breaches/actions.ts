"use server";

import { z } from "zod";

import { badInput, type ActionResult } from "@/lib/actions/result";
import { settle } from "@/lib/actions/server";
import { callApi } from "@/lib/api/call";
import {
  answers,
  commissioners,
  EMAIL_MAX,
  informations,
  levels,
  NAME_MAX,
  NOTES_MAX,
  notifiedHows,
  PEOPLE_MAX,
  TEXT_MAX,
  TITLE_MAX,
} from "@/lib/breaches/breaches";
import { can, type Permission } from "@/lib/workspace/roles";
import { actionWorkspace } from "@/lib/workspace/server";

// Breach records (decision 0070). Each checks its input's shape and the
// role; the API checks the rest, such as what closing needs. The pages
// refresh themselves after a change.

const id = z.uuid();
const day = z.iso.date();

const report = z
  .object({
    title: z.string().trim().min(1).max(TITLE_MAX),
    circumstances: z.string().max(TEXT_MAX),
    discovered_on: day,
    occurred_from: day,
    occurred_to: day,
  })
  .partial({ circumstances: true, occurred_from: true, occurred_to: true })
  .strict();

const update = z
  .object({
    title: z.string().trim().min(1).max(TITLE_MAX),
    circumstances: z.string().max(TEXT_MAX),
    occurred_from: day,
    occurred_to: day,
    discovered_on: day,
    information: z.array(z.enum(informations)).max(informations.length),
    information_notes: z.string().max(NOTES_MAX),
    people_count: z.number().int().min(0).max(PEOPLE_MAX),
    people_count_exact: z.boolean(),
    export_id: id,
    encrypted: z.enum(answers),
    recovered: z.enum(answers),
    malicious: z.enum(answers),
    sensitivity: z.enum(levels),
    misuse_likelihood: z.enum(levels),
    real_risk: z.boolean(),
    assessment_notes: z.string().max(TEXT_MAX),
    steps_taken: z.string().max(TEXT_MAX),
    commissioner: z.enum(commissioners),
    commissioner_reported_on: day,
    people_notified_on: day,
    notified_how: z.array(z.enum(notifiedHows)).max(notifiedHows.length),
    contact_name: z.string().max(NAME_MAX),
    contact_email: z.string().max(EMAIL_MAX),
    clear: z
      .array(
        z.enum([
          "occurred_from",
          "occurred_to",
          "people_count",
          "export_id",
          "encrypted",
          "recovered",
          "malicious",
          "sensitivity",
          "misuse_likelihood",
          "real_risk",
          "commissioner",
          "commissioner_reported_on",
          "people_notified_on",
        ]),
      )
      .max(13),
  })
  .partial()
  .strict();

const notice = z
  .object({
    name: z.string().trim().min(1).max(200),
    en: z.object({ subject: z.string().trim().min(1).max(200), body: z.string().trim().min(1).max(50000) }),
    fr: z.object({ subject: z.string().trim().min(1).max(200), body: z.string().trim().min(1).max(50000) }),
    list_id: id.optional(),
  })
  .strict();

const denied = { ok: false, error: "permission_denied" } as const;

async function allowed(locale: string, ...permissions: Permission[]) {
  const ctx = await actionWorkspace(locale);
  if (!ctx) return null;
  if (!permissions.every((p) => can(ctx.current.role, p))) return "denied" as const;
  return ctx;
}

/** Anyone on the team reports a possible breach; it returns its id. */
export async function reportBreach(locale: string, body: unknown): Promise<ActionResult<{ id: string }>> {
  const b = report.safeParse(body);
  if (!b.success) return badInput;
  const ctx = await allowed(locale, "breach.report");
  if (!ctx) return badInput;
  if (ctx === "denied") return denied;
  const got = await callApi(() => ctx.api.POST("/v1/tenants/{tenant_id}/breaches", { params: { path: { tenant_id: ctx.current.id } }, body: b.data }));
  return settle(got, ctx.session, ctx.locale, (d) => ({ id: d.id }));
}

export async function updateBreach(locale: string, breachId: string, body: unknown): Promise<ActionResult> {
  const b = update.safeParse(body);
  if (!id.safeParse(breachId).success || !b.success) return badInput;
  const ctx = await allowed(locale, "breach.manage");
  if (!ctx) return badInput;
  if (ctx === "denied") return denied;
  const got = await callApi(() =>
    ctx.api.PATCH("/v1/tenants/{tenant_id}/breaches/{breach_id}", { params: { path: { tenant_id: ctx.current.id, breach_id: breachId } }, body: b.data }),
  );
  return settle(got, ctx.session, ctx.locale, () => null);
}

export async function closeBreach(locale: string, breachId: string): Promise<ActionResult> {
  if (!id.safeParse(breachId).success) return badInput;
  const ctx = await allowed(locale, "breach.manage");
  if (!ctx) return badInput;
  if (ctx === "denied") return denied;
  const got = await callApi(() =>
    ctx.api.POST("/v1/tenants/{tenant_id}/breaches/{breach_id}/close", { params: { path: { tenant_id: ctx.current.id, breach_id: breachId } } }),
  );
  return settle(got, ctx.session, ctx.locale, () => null);
}

export async function reopenBreach(locale: string, breachId: string): Promise<ActionResult> {
  if (!id.safeParse(breachId).success) return badInput;
  const ctx = await allowed(locale, "breach.manage");
  if (!ctx) return badInput;
  if (ctx === "denied") return denied;
  const got = await callApi(() =>
    ctx.api.POST("/v1/tenants/{tenant_id}/breaches/{breach_id}/reopen", { params: { path: { tenant_id: ctx.current.id, breach_id: breachId } } }),
  );
  return settle(got, ctx.session, ctx.locale, () => null);
}

/**
 * Starts a mailing draft from the notice to the people affected, in both
 * languages, to the export's list when there was one. It is a draft: the
 * owner reads it, chooses who gets it and sends it. A notice the law asks
 * for does not wait for consent to newsletters, so it goes to everyone
 * with an address who has not opted out.
 */
export async function draftNoticeMailing(locale: string, body: unknown): Promise<ActionResult<{ id: string }>> {
  const b = notice.safeParse(body);
  if (!b.success) return badInput;
  const ctx = await allowed(locale, "breach.manage", "mailing.write");
  if (!ctx) return badInput;
  if (ctx === "denied") return denied;
  const got = await callApi(() =>
    ctx.api.POST("/v1/tenants/{tenant_id}/mailings", { params: { path: { tenant_id: ctx.current.id } }, body: { ...b.data, require_opt_in: false } }),
  );
  return settle(got, ctx.session, ctx.locale, (d) => ({ id: d.id }));
}
