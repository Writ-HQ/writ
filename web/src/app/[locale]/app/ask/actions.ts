"use server";

import { refresh } from "next/cache";
import { z } from "zod";

import { badInput, type ActionResult } from "@/lib/actions/result";
import { settle } from "@/lib/actions/server";
import { callApi } from "@/lib/api/call";
import { QUESTION_MAX } from "@/lib/ask/ask";
import { validSubject } from "@/lib/mailboxes/emails";
import { can } from "@/lib/workspace/roles";
import { actionWorkspace } from "@/lib/workspace/server";

// Asking Writ (decision 0102). The question goes in the body and never in
// a URL; the answer is written by a job, and the page reads it.

const asked = z.string().trim().min(1).max(QUESTION_MAX);
const denied = { ok: false, error: "permission_denied" } as const;

/** Asks a question: in a conversation, or in a new one when it is null. Resolves to the conversation's id. */
export async function askQuestion(locale: string, conversationId: string | null, question: string): Promise<ActionResult<string>> {
  const q = asked.safeParse(question);
  if (!q.success || (conversationId !== null && !z.uuid().safeParse(conversationId).success)) return badInput;
  const ctx = await actionWorkspace(locale);
  if (!ctx) return badInput;
  if (!can(ctx.current.role, "case.read")) return denied;
  const body = { question: q.data };
  const got = await callApi(() =>
    conversationId === null
      ? ctx.api.POST("/v1/tenants/{tenant_id}/ask", { params: { path: { tenant_id: ctx.current.id } }, body })
      : ctx.api.POST("/v1/tenants/{tenant_id}/ask/{conversation_id}/messages", {
          params: { path: { tenant_id: ctx.current.id, conversation_id: conversationId } },
          body,
        }),
  );
  const result = settle(got, ctx.session, ctx.locale, (c) => c.id);
  if (result.ok && conversationId !== null) refresh();
  return result;
}

const approval = z
  .array(z.object({ id: z.uuid(), text: z.string().trim().min(1).max(10000), subject: z.string().trim().refine(validSubject).optional(), assignee_id: z.uuid().optional(), due_on: z.iso.date().nullable().optional() }))
  .min(1)
  .max(25);

/** Does the items of a plan, as the reader left them (decision 0103). What became of each is on the page. */
export async function approvePlan(locale: string, conversationId: string, messageId: string, items: unknown): Promise<ActionResult> {
  const sent = approval.safeParse(items);
  if (!sent.success || !z.uuid().safeParse(conversationId).success || !z.uuid().safeParse(messageId).success) return badInput;
  const ctx = await actionWorkspace(locale);
  if (!ctx) return badInput;
  if (!can(ctx.current.role, "case.read")) return denied;
  const got = await callApi(() =>
    ctx.api.POST("/v1/tenants/{tenant_id}/ask/{conversation_id}/messages/{message_id}/approve", {
      params: { path: { tenant_id: ctx.current.id, conversation_id: conversationId, message_id: messageId } },
      body: { items: sent.data },
    }),
  );
  const result = settle(got, ctx.session, ctx.locale, () => null);
  refresh();
  return result;
}
