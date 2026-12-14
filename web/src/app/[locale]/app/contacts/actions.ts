"use server";

import { refresh } from "next/cache";
import { z } from "zod";

import { callApi } from "@/lib/api/call";
import { badInput, type ActionResult } from "@/lib/actions/result";
import { settle } from "@/lib/actions/server";
import { CONTACTS_PER_PAGE } from "@/lib/paging";
import { consentChannels, consentStatuses, languages, phoneKinds, recordableSources, toRow, type PersonRow, type Tag } from "@/lib/people/people";
import { can, type Permission } from "@/lib/workspace/roles";
import { actionWorkspace } from "@/lib/workspace/server";
import { todayIn } from "@/lib/workspace/time-zone";

// Changes to people (decision 0012 and those after it). Each checks its
// input's shape and the role, then lets the API decide the rest: it
// validates every value again and answers with field-level problems.

const id = z.uuid();
const language = z.enum(languages as [string, ...string[]]);
const text = (max: number) => z.string().max(max);

const personBody = z
  .object({
    first_name: text(100),
    last_name: text(100),
    language,
    emails: z.array(text(320)).max(5),
    phones: z.array(z.object({ number: text(40), kind: z.enum(phoneKinds as [string, ...string[]]).optional() })).max(5),
    tag_ids: z.array(id).max(50),
    fields: z.record(id, z.union([z.string().max(1000), z.number(), z.boolean(), z.null()])),
  })
  .partial()
  .strict();

const address = z
  .object({
    line1: text(200).min(1),
    line2: text(200).optional(),
    city: text(100).min(1),
    region: text(100).optional(),
    postal_code: text(20).optional(),
    country: z.string().regex(/^[A-Z]{2}$/).optional(),
  })
  .strict();

async function withRole(locale: string, permission: Permission) {
  const ctx = await actionWorkspace(locale);
  if (!ctx) return null;
  if (!can(ctx.current.role, permission)) return "denied" as const;
  return ctx;
}

const denied = { ok: false, error: "permission_denied" } as const;

export type SearchResult = { rows: PersonRow[]; nextCursor: string | null };

/** Searches by name, email or phone. The text goes to the API in a body, never a URL. */
export async function searchPeople(locale: string, input: { query: string; tagId?: string; language?: string; cursor?: string }): Promise<ActionResult<SearchResult>> {
  const parsed = z
    .object({ query: z.string().trim().min(1).max(200), tagId: id.optional(), language: language.optional(), cursor: z.string().max(500).optional() })
    .safeParse(input);
  if (!parsed.success) return badInput;
  const ctx = await withRole(locale, "person.read");
  if (!ctx) return badInput;
  if (ctx === "denied") return denied;
  const { query, tagId, language: lang, cursor } = parsed.data;
  const got = await callApi(() =>
    ctx.api.POST("/v1/tenants/{tenant_id}/people/search", {
      params: { path: { tenant_id: ctx.current.id } },
      body: { query, limit: CONTACTS_PER_PAGE, ...(tagId ? { tag_id: tagId } : {}), ...(lang ? { language: lang as "en" } : {}), ...(cursor ? { cursor } : {}) },
    }),
  );
  return settle(got, ctx.session, ctx.locale, (list) => ({ rows: list.data.map(toRow), nextCursor: list.page.next_cursor ?? null }));
}

export async function createPerson(locale: string, body: unknown, where: unknown): Promise<ActionResult<{ id: string }>> {
  const b = personBody.safeParse(body);
  const a = where === null ? { success: true as const, data: undefined } : address.safeParse(where);
  if (!b.success || !a.success) return badInput;
  const ctx = await withRole(locale, "person.write");
  if (!ctx) return badInput;
  if (ctx === "denied") return denied;
  const got = await callApi(() =>
    ctx.api.POST("/v1/tenants/{tenant_id}/people", {
      params: { path: { tenant_id: ctx.current.id } },
      body: { ...(b.data as object), ...(a.data ? { address: a.data } : {}) },
    }),
  );
  return settle(got, ctx.session, ctx.locale, (p) => ({ id: p.id }));
}

export async function updatePerson(locale: string, personId: string, body: unknown): Promise<ActionResult> {
  const b = personBody.safeParse(body);
  if (!id.safeParse(personId).success || !b.success) return badInput;
  if (Object.keys(b.data).length === 0) return { ok: true, data: null };
  const ctx = await withRole(locale, "person.write");
  if (!ctx) return badInput;
  if (ctx === "denied") return denied;
  const got = await callApi(() =>
    ctx.api.PATCH("/v1/tenants/{tenant_id}/people/{person_id}", {
      params: { path: { tenant_id: ctx.current.id, person_id: personId } },
      body: b.data as object,
    }),
  );
  const result = settle(got, ctx.session, ctx.locale, () => null);
  if (result.ok) refresh();
  return result;
}

export async function deletePerson(locale: string, personId: string): Promise<ActionResult> {
  if (!id.safeParse(personId).success) return badInput;
  const ctx = await withRole(locale, "person.delete");
  if (!ctx) return badInput;
  if (ctx === "denied") return denied;
  const got = await callApi(() =>
    ctx.api.DELETE("/v1/tenants/{tenant_id}/people/{person_id}", { params: { path: { tenant_id: ctx.current.id, person_id: personId } } }),
  );
  return settle(got, ctx.session, ctx.locale, () => null);
}

export async function restorePerson(locale: string, personId: string): Promise<ActionResult> {
  if (!id.safeParse(personId).success) return badInput;
  const ctx = await withRole(locale, "person.delete");
  if (!ctx) return badInput;
  if (ctx === "denied") return denied;
  const got = await callApi(() =>
    ctx.api.POST("/v1/tenants/{tenant_id}/people/{person_id}/restore", { params: { path: { tenant_id: ctx.current.id, person_id: personId } } }),
  );
  const result = settle(got, ctx.session, ctx.locale, () => null);
  if (result.ok) refresh();
  return result;
}

const consent = z
  .object({
    channel: z.enum(consentChannels as [string, ...string[]]),
    status: z.enum(consentStatuses as [string, ...string[]]),
    source: z.enum(recordableSources as [string, ...string[]]),
    note: text(500).optional(),
    /** A day, YYYY-MM-DD; the API takes a moment, so it is sent as noon UTC that day. */
    on: z.iso.date().optional(),
  })
  .strict();

export async function recordConsent(locale: string, personId: string, input: unknown): Promise<ActionResult> {
  const c = consent.safeParse(input);
  if (!id.safeParse(personId).success || !c.success) return badInput;
  const ctx = await withRole(locale, "person.write");
  if (!ctx) return badInput;
  if (ctx === "denied") return denied;
  const { channel, status, source, note, on } = c.data;
  const got = await callApi(() =>
    ctx.api.POST("/v1/tenants/{tenant_id}/people/{person_id}/consent", {
      params: { path: { tenant_id: ctx.current.id, person_id: personId } },
      body: {
        channel: channel as "email",
        status: status as "opted_in",
        source: source as "in_person",
        ...(note?.trim() ? { note: note.trim() } : {}),
        // Today (on the workspace's clock) is sent as now; an earlier day as its noon UTC.
        ...(on && on !== todayIn(ctx.current.timeZone) ? { occurred_at: `${on}T12:00:00Z` } : {}),
      },
    }),
  );
  const result = settle(got, ctx.session, ctx.locale, () => null);
  if (result.ok) refresh();
  return result;
}

/** Moves one person to an address (their own household there). */
export async function movePerson(locale: string, personId: string, where: unknown): Promise<ActionResult> {
  const a = address.safeParse(where);
  if (!id.safeParse(personId).success || !a.success) return badInput;
  const ctx = await withRole(locale, "person.write");
  if (!ctx) return badInput;
  if (ctx === "denied") return denied;
  const got = await callApi(() =>
    ctx.api.PUT("/v1/tenants/{tenant_id}/people/{person_id}/household", {
      params: { path: { tenant_id: ctx.current.id, person_id: personId } },
      body: { address: a.data },
    }),
  );
  const result = settle(got, ctx.session, ctx.locale, () => null);
  if (result.ok) refresh();
  return result;
}

/** Changes a household's address: everyone in it moves. */
export async function moveHousehold(locale: string, householdId: string, where: unknown): Promise<ActionResult> {
  const a = address.safeParse(where);
  if (!id.safeParse(householdId).success || !a.success) return badInput;
  const ctx = await withRole(locale, "person.write");
  if (!ctx) return badInput;
  if (ctx === "denied") return denied;
  const got = await callApi(() =>
    ctx.api.PATCH("/v1/tenants/{tenant_id}/households/{household_id}", {
      params: { path: { tenant_id: ctx.current.id, household_id: householdId } },
      body: { address: a.data },
    }),
  );
  const result = settle(got, ctx.session, ctx.locale, () => null);
  if (result.ok) refresh();
  return result;
}

/** Merges `duplicateId` into `keepId`: the duplicate's details and history move over, and it is deleted for good. */
export async function mergePeople(locale: string, keepId: string, duplicateId: string): Promise<ActionResult> {
  if (!id.safeParse(keepId).success || !id.safeParse(duplicateId).success || keepId === duplicateId) return badInput;
  const ctx = await withRole(locale, "person.write");
  if (!ctx) return badInput;
  if (ctx === "denied") return denied;
  const got = await callApi(() =>
    ctx.api.POST("/v1/tenants/{tenant_id}/people/{person_id}/merge", {
      params: { path: { tenant_id: ctx.current.id, person_id: keepId } },
      body: { duplicate_id: duplicateId },
    }),
  );
  const result = settle(got, ctx.session, ctx.locale, () => null);
  if (result.ok) refresh();
  return result;
}

export async function createTag(locale: string, name: string): Promise<ActionResult<Tag>> {
  const n = z.string().trim().min(1).max(50).safeParse(name);
  if (!n.success) return { ok: false, error: "validation_failed", fields: { name: "invalid" } };
  const ctx = await withRole(locale, "tag.manage");
  if (!ctx) return badInput;
  if (ctx === "denied") return denied;
  const got = await callApi(() => ctx.api.POST("/v1/tenants/{tenant_id}/tags", { params: { path: { tenant_id: ctx.current.id } }, body: { name: n.data } }));
  return settle(got, ctx.session, ctx.locale, (t) => ({ id: t.id, name: t.name }));
}
