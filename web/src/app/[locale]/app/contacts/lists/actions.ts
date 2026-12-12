"use server";

import { refresh } from "next/cache";
import { z } from "zod";

import { callApi, type ApiResult } from "@/lib/api/call";
import { badInput, type ActionResult } from "@/lib/actions/result";
import { settle } from "@/lib/actions/server";
import type { Session } from "@/lib/auth/session";
import type { Locale } from "@/i18n/routing";
import { MAX_CITY, MAX_FILTER_FIELDS, MAX_FILTER_TAGS, MAX_NAME, MAX_POSTAL_PREFIX } from "@/lib/lists/lists";
import { consentChannels, consentStatuses, languages } from "@/lib/people/people";
import { can } from "@/lib/workspace/roles";
import { actionWorkspace } from "@/lib/workspace/server";

// Making, changing and deleting lists (decision 0017). Each checks the
// input's shape and the role (list.manage), then lets the API decide the
// rest: it checks that tags and fields are the workspace's own and live,
// and that each field value suits its field.

const id = z.uuid();
const name = z.string().trim().min(1).max(MAX_NAME);
const filter = z
  .object({
    tag_ids: z.array(id).max(MAX_FILTER_TAGS),
    language: z.enum(languages as ["en", "fr", "unknown"]),
    consent: z.object({ channel: z.enum(consentChannels as ["email"]), status: z.enum(consentStatuses as ["opted_in"]) }).strict(),
    city: z.string().max(MAX_CITY * 4),
    postal_prefix: z.string().regex(new RegExp(`^[A-Z0-9]{1,${MAX_POSTAL_PREFIX}}$`)),
    district_id: id,
    fields: z
      .array(z.object({ field_id: id, value: z.union([z.string().max(1000), z.number(), z.boolean()]) }).strict())
      .max(MAX_FILTER_FIELDS),
    has_email: z.boolean(),
    has_phone: z.boolean(),
  })
  .partial()
  .strict();

const denied = { ok: false, error: "permission_denied" } as const;

async function manager(locale: string) {
  const ctx = await actionWorkspace(locale);
  if (!ctx) return null;
  if (!can(ctx.current.role, "list.manage")) return "denied" as const;
  return ctx;
}

/**
 * The API answers 409 for a name another list already has (ignoring case).
 * The form checks the name's length itself, so it shows this as a problem
 * with the name.
 */
function nameTaken<T, U>(got: ApiResult<T>, session: Session, locale: Locale, map: (data: T) => U): ActionResult<U> {
  if (!got.ok && got.status === 409) return { ok: false, error: "validation_failed", fields: { name: "invalid" } };
  return settle(got, session, locale, map);
}

export async function createList(locale: string, input: { name: unknown; filter: unknown }): Promise<ActionResult<{ id: string }>> {
  const n = name.safeParse(input?.name);
  const f = filter.safeParse(input?.filter);
  if (!n.success || !f.success) return badInput;
  const ctx = await manager(locale);
  if (!ctx) return badInput;
  if (ctx === "denied") return denied;
  const got = await callApi(() =>
    ctx.api.POST("/v1/tenants/{tenant_id}/lists", { params: { path: { tenant_id: ctx.current.id } }, body: { name: n.data, filter: f.data } }),
  );
  return nameTaken(got, ctx.session, ctx.locale, (l) => ({ id: l.id }));
}

/** Renames a list, replaces its filter whole, or both; leave out what stays. */
export async function updateList(locale: string, listId: string, input: { name?: unknown; filter?: unknown }): Promise<ActionResult> {
  const n = input?.name === undefined ? null : name.safeParse(input.name);
  const f = input?.filter === undefined ? null : filter.safeParse(input.filter);
  if (!id.safeParse(listId).success || (n && !n.success) || (f && !f.success) || (!n && !f)) return badInput;
  const ctx = await manager(locale);
  if (!ctx) return badInput;
  if (ctx === "denied") return denied;
  const got = await callApi(() =>
    ctx.api.PATCH("/v1/tenants/{tenant_id}/lists/{list_id}", {
      params: { path: { tenant_id: ctx.current.id, list_id: listId } },
      body: { ...(n?.success ? { name: n.data } : {}), ...(f?.success ? { filter: f.data } : {}) },
    }),
  );
  const result = nameTaken(got, ctx.session, ctx.locale, () => null);
  if (result.ok) refresh();
  return result;
}

/** Deletes a list. Nobody's details change; members given it lose access through it. */
export async function deleteList(locale: string, listId: string): Promise<ActionResult> {
  if (!id.safeParse(listId).success) return badInput;
  const ctx = await manager(locale);
  if (!ctx) return badInput;
  if (ctx === "denied") return denied;
  const got = await callApi(() =>
    ctx.api.DELETE("/v1/tenants/{tenant_id}/lists/{list_id}", { params: { path: { tenant_id: ctx.current.id, list_id: listId } } }),
  );
  return settle(got, ctx.session, ctx.locale, () => null);
}
