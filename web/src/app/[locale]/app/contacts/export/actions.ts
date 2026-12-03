"use server";

import { refresh } from "next/cache";
import { z } from "zod";

import { callApi } from "@/lib/api/call";
import { badInput, type ActionResult } from "@/lib/actions/result";
import { settle } from "@/lib/actions/server";
import { can } from "@/lib/workspace/roles";
import { actionWorkspace } from "@/lib/workspace/server";

// Asking for an export (decision 0020): everyone or one list, in English
// or French. Owners and admins only; the file is written in the background.

const input = z.object({ listId: z.uuid().nullable(), language: z.enum(["en", "fr"]) }).strict();

export async function createExport(locale: string, values: unknown): Promise<ActionResult> {
  const v = input.safeParse(values);
  if (!v.success) return badInput;
  const ctx = await actionWorkspace(locale);
  if (!ctx) return badInput;
  if (!can(ctx.current.role, "export.manage")) return { ok: false, error: "permission_denied" };
  const got = await callApi(() =>
    ctx.api.POST("/v1/tenants/{tenant_id}/exports", {
      params: { path: { tenant_id: ctx.current.id } },
      body: { list_id: v.data.listId, language: v.data.language },
    }),
  );
  const result = settle(got, ctx.session, ctx.locale, () => null);
  if (result.ok) refresh();
  return result;
}
