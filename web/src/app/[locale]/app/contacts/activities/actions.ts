"use server";

import { z } from "zod";

import { badInput, type ActionResult } from "@/lib/actions/result";
import { settle } from "@/lib/actions/server";
import { DETAILS_MAX, SUMMARY_MAX, activityKinds, timelineSources, type TimelinePage } from "@/lib/activities/activities";
import { callApi } from "@/lib/api/call";
import { can, type Permission } from "@/lib/workspace/roles";
import { actionWorkspace } from "@/lib/workspace/server";

// Activities on a person's record and their timeline (decision 0054). Each
// checks its input's shape and the role; the API checks the rest, such as
// who may change an activity. The timeline panel reads its pages again
// itself, so nothing here refreshes the page.

const id = z.uuid();
const kind = z.enum(activityKinds as [string, ...string[]]);
const fields = {
  kind,
  summary: z.string().trim().min(1).max(SUMMARY_MAX),
  details: z.string().max(DETAILS_MAX),
  occurred_at: z.iso.datetime(),
};
const create = z.object(fields).partial({ details: true, occurred_at: true }).strict();
const update = z.object(fields).partial().strict();
const show = z.array(z.enum(timelineSources as [string, ...string[]])).max(5);

async function withRole(locale: string, permission: Permission) {
  const ctx = await actionWorkspace(locale);
  if (!ctx) return null;
  if (!can(ctx.current.role, permission)) return "denied" as const;
  return ctx;
}
const denied = { ok: false, error: "permission_denied" } as const;

export async function logActivity(locale: string, personId: string, body: unknown): Promise<ActionResult> {
  const b = create.safeParse(body);
  if (!id.safeParse(personId).success || !b.success) return badInput;
  const ctx = await withRole(locale, "person.write");
  if (!ctx) return badInput;
  if (ctx === "denied") return denied;
  const got = await callApi(() =>
    ctx.api.POST("/v1/tenants/{tenant_id}/people/{person_id}/activities", {
      params: { path: { tenant_id: ctx.current.id, person_id: personId } },
      body: b.data as never,
    }),
  );
  return settle(got, ctx.session, ctx.locale, () => null);
}

export async function changeActivity(locale: string, activityId: string, body: unknown): Promise<ActionResult> {
  const b = update.safeParse(body);
  if (!id.safeParse(activityId).success || !b.success) return badInput;
  const ctx = await withRole(locale, "person.write");
  if (!ctx) return badInput;
  if (ctx === "denied") return denied;
  const got = await callApi(() =>
    ctx.api.PATCH("/v1/tenants/{tenant_id}/activities/{activity_id}", {
      params: { path: { tenant_id: ctx.current.id, activity_id: activityId } },
      body: b.data as never,
    }),
  );
  return settle(got, ctx.session, ctx.locale, () => null);
}

export async function deleteActivity(locale: string, activityId: string): Promise<ActionResult> {
  if (!id.safeParse(activityId).success) return badInput;
  const ctx = await withRole(locale, "person.write");
  if (!ctx) return badInput;
  if (ctx === "denied") return denied;
  const got = await callApi(() =>
    ctx.api.DELETE("/v1/tenants/{tenant_id}/activities/{activity_id}", { params: { path: { tenant_id: ctx.current.id, activity_id: activityId } } }),
  );
  return settle(got, ctx.session, ctx.locale, () => null);
}

/** One page of a person's timeline. Changes nothing. */
export async function loadTimeline(locale: string, personId: string, kinds: unknown, cursor: string | null): Promise<ActionResult<TimelinePage>> {
  const s = show.safeParse(kinds);
  if (!id.safeParse(personId).success || !s.success || (cursor !== null && (typeof cursor !== "string" || cursor.length > 200))) return badInput;
  const ctx = await withRole(locale, "person.read");
  if (!ctx) return badInput;
  if (ctx === "denied") return denied;
  const query: { limit: number; show?: never; cursor?: string } = { limit: 25 };
  if (s.data.length > 0) query.show = s.data as never;
  if (cursor) query.cursor = cursor;
  const got = await callApi(() =>
    ctx.api.GET("/v1/tenants/{tenant_id}/people/{person_id}/timeline", {
      params: { path: { tenant_id: ctx.current.id, person_id: personId }, query },
    }),
  );
  return settle(got, ctx.session, ctx.locale, (page) => page);
}
