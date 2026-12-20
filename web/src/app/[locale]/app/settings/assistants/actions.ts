"use server";

import { refresh } from "next/cache";

import { callApi } from "@/lib/api/call";
import { badInput, type ActionResult } from "@/lib/actions/result";
import { settle } from "@/lib/actions/server";
import { isAssistantKind } from "@/lib/workspace/assistants";
import { can } from "@/lib/workspace/roles";
import { actionWorkspace } from "@/lib/workspace/server";

// Turning an AI assistant on or off (decision 0094). Owners and admins
// only; the API refuses one that is not built yet.
export async function setAssistant(locale: string, assistant: string, enabled: boolean): Promise<ActionResult> {
  const ctx = await actionWorkspace(locale);
  if (!ctx || !isAssistantKind(assistant) || typeof enabled !== "boolean") return badInput;
  if (!can(ctx.current.role, "assist.manage")) return { ok: false, error: "permission_denied" };
  const got = await callApi(() =>
    ctx.api.PUT("/v1/tenants/{tenant_id}/assistants/{assistant}", {
      params: { path: { tenant_id: ctx.current.id, assistant } },
      body: { enabled },
    }),
  );
  const result = settle(got, ctx.session, ctx.locale, () => null);
  if (result.ok) refresh();
  return result;
}
