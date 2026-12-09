"use server";

import { refresh } from "next/cache";
import { z } from "zod";

import { callApi } from "@/lib/api/call";
import { badInput, type ActionResult } from "@/lib/actions/result";
import { settle } from "@/lib/actions/server";
import { expiresAt, isKeyRole, isLifetime, keyRoles, MAX_KEY_NAME } from "@/lib/workspace/api-keys";
import { can } from "@/lib/workspace/roles";
import { actionWorkspace } from "@/lib/workspace/server";

// Making and revoking API keys (decision 0056). The secret comes back once,
// from making the key, and goes straight to the page that shows it: it is
// never logged or kept.

const newKey = z.object({
  name: z.string().trim().min(1).max(MAX_KEY_NAME),
  role: z.string().refine(isKeyRole),
  days: z.number().refine(isLifetime),
});

export async function createApiKey(
  locale: string,
  values: { name: string; role: string; days: number },
): Promise<ActionResult<{ token: string; prefix: string }>> {
  const ctx = await actionWorkspace(locale);
  if (!ctx) return badInput;
  const input = newKey.safeParse(values);
  if (!input.success) return { ok: false, error: "validation_failed", fields: { name: "invalid" } };
  const role = input.data.role;
  if (!isKeyRole(role) || !isLifetime(input.data.days)) return badInput;
  if (!can(ctx.current.role, "api_key.manage") || !keyRoles(ctx.current.role).includes(role)) return { ok: false, error: "permission_denied" };
  const expires = expiresAt(input.data.days, new Date());
  const got = await callApi(() =>
    ctx.api.POST("/v1/tenants/{tenant_id}/api-keys", {
      params: { path: { tenant_id: ctx.current.id } },
      body: { name: input.data.name, role, ...(expires ? { expires_at: expires } : {}) },
    }),
  );
  const result = settle(got, ctx.session, ctx.locale, (data) => ({ token: data.token, prefix: data.prefix }));
  if (result.ok) refresh();
  return result;
}

export async function revokeApiKey(locale: string, keyId: string): Promise<ActionResult> {
  const input = z.uuid().safeParse(keyId);
  const ctx = await actionWorkspace(locale);
  if (!input.success || !ctx) return badInput;
  if (!can(ctx.current.role, "api_key.manage")) return { ok: false, error: "permission_denied" };
  const got = await callApi(() =>
    ctx.api.DELETE("/v1/tenants/{tenant_id}/api-keys/{api_key_id}", { params: { path: { tenant_id: ctx.current.id, api_key_id: input.data } } }),
  );
  const result = settle(got, ctx.session, ctx.locale, () => null);
  if (result.ok) refresh();
  return result;
}
