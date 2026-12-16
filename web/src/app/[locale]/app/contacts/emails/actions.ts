"use server";

import { refresh } from "next/cache";
import { z } from "zod";

import { type ActionResult } from "@/lib/actions/result";
import { settle } from "@/lib/actions/server";
import { callApi } from "@/lib/api/call";
import { MAX_EMAIL_SUBJECT, MAX_EMAIL_TEXT, type EmailValues } from "@/lib/mailboxes/emails";
import { can } from "@/lib/workspace/roles";
import { actionWorkspace } from "@/lib/workspace/server";
import { isId } from "@/lib/workspace/workspace";

// One-to-one email from the writer's own mailbox (decision 0086). It is
// sent by the API's job from that mailbox, never from Writ's address.

const values = z.object({
  to: z.string().trim().min(3).max(254),
  subject: z.string().trim().min(1).max(MAX_EMAIL_SUBJECT),
  text: z.string().max(MAX_EMAIL_TEXT).refine((s) => s.trim() !== ""),
  caseId: z.string().refine(isId).optional(),
});

export type SentEmail = { status: "queued" | "waiting" | "sending" | "sent" | "failed"; sendAfter: string | null };

export async function sendEmail(locale: string, personId: string, input: EmailValues): Promise<ActionResult<SentEmail>> {
  const ctx = await actionWorkspace(locale);
  if (!ctx) return { ok: false, error: "permission_denied" };
  const role = ctx.current.role;
  if (!can(role, "person.write") || !can(role, "mailbox.manage_own") || (input.caseId && !can(role, "case.write")) || !isId(personId)) {
    return { ok: false, error: "permission_denied" };
  }
  const v = values.safeParse(input);
  if (!v.success) {
    const fields: Record<string, "invalid"> = {};
    for (const issue of v.error.issues) fields[String(issue.path[0])] = "invalid";
    return { ok: false, error: "validation_failed", fields };
  }
  const got = await callApi(() =>
    ctx.api.POST("/v1/tenants/{tenant_id}/people/{person_id}/emails", {
      params: { path: { tenant_id: ctx.current.id, person_id: personId } },
      body: { to: v.data.to, subject: v.data.subject, text: v.data.text, ...(v.data.caseId ? { case_id: v.data.caseId } : {}) },
    }),
  );
  const result = settle(got, ctx.session, ctx.locale, (e) => ({ status: e.status, sendAfter: e.send_after }));
  if (result.ok) refresh();
  return result;
}
