import "server-only";

import type { Locale } from "../../i18n/routing";
import { callApi } from "../api/call";
import { orProblem } from "../people/server";
import { can } from "../workspace/roles";
import type { InWorkspace } from "../workspace/server";
import type { Hours, Shift, Signup, Skill, Volunteering, When } from "./shifts";
import { LIST_PAGE } from "../paging";

type Ctx = InWorkspace & { locale: Locale };

/** Whether the workspace has volunteer shifts at all: its kind's pack (decision 0048). */
export function hasShifts(ctx: InWorkspace): boolean {
  return ctx.current.packs.includes("nonprofit");
}

/** Whether the caller sees shifts and volunteering: the pack and shift.read. */
export function readsShifts(ctx: InWorkspace): boolean {
  return hasShifts(ctx) && can(ctx.current.role, "shift.read");
}

/** Every skill, archived ones too; null if they could not be loaded. */
export async function loadSkills(ctx: Ctx): Promise<Skill[] | null> {
  if (!readsShifts(ctx)) return null;
  const got = await callApi(() => ctx.api.GET("/v1/tenants/{tenant_id}/volunteer-skills", { params: { path: { tenant_id: ctx.current.id } } }));
  return orProblem(got, ctx)?.data ?? null;
}

/** A page of shifts: upcoming soonest first, or past latest first; null if they could not be loaded. */
export async function loadShifts(ctx: Ctx, when: When, cursor?: string): Promise<{ data: Shift[]; next: string | null } | null> {
  if (!readsShifts(ctx)) return null;
  const got = await callApi(() =>
    ctx.api.GET("/v1/tenants/{tenant_id}/shifts", {
      params: { path: { tenant_id: ctx.current.id }, query: { when, limit: LIST_PAGE, ...(cursor ? { cursor } : {}) } },
    }),
  );
  const page = orProblem(got, ctx);
  return page && { data: page.data, next: page.page.next_cursor ?? null };
}

/** A shift's places; null if they could not be loaded. */
export async function loadSignups(ctx: Ctx, shiftId: string): Promise<Signup[] | null> {
  if (!readsShifts(ctx)) return null;
  const got = await callApi(() =>
    ctx.api.GET("/v1/tenants/{tenant_id}/shifts/{shift_id}/signups", { params: { path: { tenant_id: ctx.current.id, shift_id: shiftId } } }),
  );
  return orProblem(got, ctx)?.data ?? null;
}

/** A person as a volunteer, and their latest hours; null if they could not be loaded. */
export async function loadVolunteering(ctx: Ctx, personId: string): Promise<{ volunteering: Volunteering; hours: Hours[]; more: boolean } | null> {
  if (!readsShifts(ctx)) return null;
  const path = { tenant_id: ctx.current.id, person_id: personId };
  const [v, h] = await Promise.all([
    callApi(() => ctx.api.GET("/v1/tenants/{tenant_id}/people/{person_id}/volunteering", { params: { path } })),
    callApi(() => ctx.api.GET("/v1/tenants/{tenant_id}/people/{person_id}/volunteer-hours", { params: { path, query: { limit: 20 } } })),
  ]);
  const volunteering = orProblem(v, ctx);
  const hours = orProblem(h, ctx);
  return volunteering && hours && { volunteering, hours: hours.data, more: !!hours.page.next_cursor };
}

/** A page of a person's hours, latest first; null if they could not be loaded. */
export async function loadHours(ctx: Ctx, personId: string, cursor?: string): Promise<{ data: Hours[]; next: string | null } | null> {
  if (!readsShifts(ctx)) return null;
  const got = await callApi(() =>
    ctx.api.GET("/v1/tenants/{tenant_id}/people/{person_id}/volunteer-hours", {
      params: { path: { tenant_id: ctx.current.id, person_id: personId }, query: { limit: LIST_PAGE, ...(cursor ? { cursor } : {}) } },
    }),
  );
  const page = orProblem(got, ctx);
  return page && { data: page.data, next: page.page.next_cursor ?? null };
}
