"use server";

import { refresh } from "next/cache";
import { z } from "zod";

import { badInput, type ActionResult } from "@/lib/actions/result";
import { settle } from "@/lib/actions/server";
import { callApi } from "@/lib/api/call";
import { DESCRIPTION_MAX, MINUTES_MAX, NAME_MAX, NOTE_MAX, PLACE_MAX, SHIFT_SKILLS_MAX, SKILLS_MAX, slots, SPOTS_MAX, TITLE_MAX } from "@/lib/shifts/shifts";
import { hasShifts } from "@/lib/shifts/server";
import { can, type Permission } from "@/lib/workspace/roles";
import { actionWorkspace } from "@/lib/workspace/server";

// Volunteer shifts (decision 0063): skills and deleting shifts are owners'
// and admins' (shift.manage); owners, admins and staff make shifts, sign
// people up, mark their places and log hours (shift.write). The API checks
// both again. Every change refreshes the page it was made from, except
// making and deleting a shift, after which the page moves on.

async function workspaceFor(locale: string, permission: Permission) {
  const ctx = await actionWorkspace(locale);
  if (!ctx || !hasShifts(ctx)) return { ctx: null, refused: badInput };
  if (!can(ctx.current.role, permission)) return { ctx: null, refused: { ok: false, error: "permission_denied" } as const };
  return { ctx, refused: null };
}

const id = z.uuid();
const name = z.string().min(1).max(NAME_MAX).nullable();
const skillBody = z
  .object({ name_en: name, name_fr: name })
  .strict()
  .refine((b) => b.name_en !== null || b.name_fr !== null);

/** Adds a skill. */
export async function createSkill(locale: string, input: unknown): Promise<ActionResult> {
  const b = skillBody.safeParse(input);
  if (!b.success) return badInput;
  const { ctx, refused } = await workspaceFor(locale, "shift.manage");
  if (!ctx) return refused;
  const got = await callApi(() => ctx.api.POST("/v1/tenants/{tenant_id}/volunteer-skills", { params: { path: { tenant_id: ctx.current.id } }, body: b.data }));
  const result = settle(got, ctx.session, ctx.locale, () => null);
  if (result.ok) refresh();
  return result;
}

const skillUpdate = z.object({ id, archived: z.boolean(), body: skillBody }).strict();

/** Renames a skill, or archives it (or brings it back). */
export async function updateSkill(locale: string, input: unknown): Promise<ActionResult> {
  const b = skillUpdate.safeParse(input);
  if (!b.success) return badInput;
  const { ctx, refused } = await workspaceFor(locale, "shift.manage");
  if (!ctx) return refused;
  const got = await callApi(() =>
    ctx.api.PUT("/v1/tenants/{tenant_id}/volunteer-skills/{skill_id}", {
      params: { path: { tenant_id: ctx.current.id, skill_id: b.data.id } },
      body: { ...b.data.body, archived: b.data.archived },
    }),
  );
  const result = settle(got, ctx.session, ctx.locale, () => null);
  if (result.ok) refresh();
  return result;
}

const title = z.string().min(1).max(TITLE_MAX).nullable();
const description = z.string().max(DESCRIPTION_MAX);
const shiftBody = z
  .object({
    title_en: title,
    title_fr: title,
    description_en: description,
    description_fr: description,
    place: z.string().max(PLACE_MAX),
    starts_at: z.iso.datetime(),
    ends_at: z.iso.datetime(),
    spots: z.number().int().min(1).max(SPOTS_MAX),
    skill_ids: z.array(id).max(SHIFT_SKILLS_MAX),
    public: z.boolean(),
  })
  .strict()
  .refine((b) => b.title_en !== null || b.title_fr !== null);

/** Makes a shift; returns its id. */
export async function createShift(locale: string, input: unknown): Promise<ActionResult<{ id: string }>> {
  const b = shiftBody.safeParse(input);
  if (!b.success) return badInput;
  const { ctx, refused } = await workspaceFor(locale, "shift.write");
  if (!ctx) return refused;
  const got = await callApi(() => ctx.api.POST("/v1/tenants/{tenant_id}/shifts", { params: { path: { tenant_id: ctx.current.id } }, body: b.data }));
  return settle(got, ctx.session, ctx.locale, (s) => ({ id: s.id }));
}

/** Changes a shift. */
export async function updateShift(locale: string, shiftId: string, input: unknown): Promise<ActionResult> {
  const b = shiftBody.safeParse(input);
  if (!b.success || !id.safeParse(shiftId).success) return badInput;
  const { ctx, refused } = await workspaceFor(locale, "shift.write");
  if (!ctx) return refused;
  const got = await callApi(() =>
    ctx.api.PUT("/v1/tenants/{tenant_id}/shifts/{shift_id}", { params: { path: { tenant_id: ctx.current.id, shift_id: shiftId } }, body: b.data }),
  );
  const result = settle(got, ctx.session, ctx.locale, () => null);
  if (result.ok) refresh();
  return result;
}

/** Deletes a shift; hours given on it stay the volunteers'. */
export async function deleteShift(locale: string, shiftId: string): Promise<ActionResult> {
  if (!id.safeParse(shiftId).success) return badInput;
  const { ctx, refused } = await workspaceFor(locale, "shift.manage");
  if (!ctx) return refused;
  const got = await callApi(() => ctx.api.DELETE("/v1/tenants/{tenant_id}/shifts/{shift_id}", { params: { path: { tenant_id: ctx.current.id, shift_id: shiftId } } }));
  return settle(got, ctx.session, ctx.locale, () => null);
}

/** Signs a person up for a shift. */
export async function signUp(locale: string, shiftId: string, personId: string): Promise<ActionResult> {
  if (!id.safeParse(shiftId).success || !id.safeParse(personId).success) return badInput;
  const { ctx, refused } = await workspaceFor(locale, "shift.write");
  if (!ctx) return refused;
  const got = await callApi(() =>
    ctx.api.POST("/v1/tenants/{tenant_id}/shifts/{shift_id}/signups", {
      params: { path: { tenant_id: ctx.current.id, shift_id: shiftId } },
      body: { person_id: personId },
    }),
  );
  const result = settle(got, ctx.session, ctx.locale, () => null);
  if (result.ok) refresh();
  return result;
}

const status = z.enum(["confirmed", "cancelled", "attended", "no_show"]);

/** Cancels a place, takes it up again, or marks it attended or a no-show. */
export async function setSignupStatus(locale: string, shiftId: string, signupId: string, to: unknown): Promise<ActionResult> {
  const s = status.safeParse(to);
  if (!s.success || !id.safeParse(shiftId).success || !id.safeParse(signupId).success) return badInput;
  const { ctx, refused } = await workspaceFor(locale, "shift.write");
  if (!ctx) return refused;
  const got = await callApi(() =>
    ctx.api.PATCH("/v1/tenants/{tenant_id}/shifts/{shift_id}/signups/{signup_id}", {
      params: { path: { tenant_id: ctx.current.id, shift_id: shiftId, signup_id: signupId } },
      body: { status: s.data },
    }),
  );
  const result = settle(got, ctx.session, ctx.locale, () => null);
  if (result.ok) refresh();
  return result;
}

const volunteeringBody = z.object({ skill_ids: z.array(id).max(SKILLS_MAX), availability: z.array(z.enum(slots as [string, ...string[]])).max(slots.length) }).strict();

/** Sets a person's skills and when they are usually free. */
export async function setVolunteering(locale: string, personId: string, input: unknown): Promise<ActionResult> {
  const b = volunteeringBody.safeParse(input);
  if (!b.success || !id.safeParse(personId).success) return badInput;
  const { ctx, refused } = await workspaceFor(locale, "shift.write");
  if (!ctx) return refused;
  const got = await callApi(() =>
    ctx.api.PUT("/v1/tenants/{tenant_id}/people/{person_id}/volunteering", {
      params: { path: { tenant_id: ctx.current.id, person_id: personId } },
      body: { skill_ids: b.data.skill_ids, availability: b.data.availability as typeof slots[number][] },
    }),
  );
  const result = settle(got, ctx.session, ctx.locale, () => null);
  if (result.ok) refresh();
  return result;
}

const hoursBody = z.object({ worked_on: z.iso.date(), minutes: z.number().int().min(1).max(MINUTES_MAX), note: z.string().max(NOTE_MAX) }).strict();

/** Logs hours a person gave, by hand. */
export async function logHours(locale: string, personId: string, input: unknown): Promise<ActionResult> {
  const b = hoursBody.safeParse(input);
  if (!b.success || !id.safeParse(personId).success) return badInput;
  const { ctx, refused } = await workspaceFor(locale, "shift.write");
  if (!ctx) return refused;
  const got = await callApi(() =>
    ctx.api.POST("/v1/tenants/{tenant_id}/volunteer-hours", { params: { path: { tenant_id: ctx.current.id } }, body: { ...b.data, person_id: personId } }),
  );
  const result = settle(got, ctx.session, ctx.locale, () => null);
  if (result.ok) refresh();
  return result;
}

/** Changes hours, logged by hand or from a shift. */
export async function changeHours(locale: string, hoursId: string, input: unknown): Promise<ActionResult> {
  const b = hoursBody.safeParse(input);
  if (!b.success || !id.safeParse(hoursId).success) return badInput;
  const { ctx, refused } = await workspaceFor(locale, "shift.write");
  if (!ctx) return refused;
  const got = await callApi(() =>
    ctx.api.PATCH("/v1/tenants/{tenant_id}/volunteer-hours/{hours_id}", { params: { path: { tenant_id: ctx.current.id, hours_id: hoursId } }, body: b.data }),
  );
  const result = settle(got, ctx.session, ctx.locale, () => null);
  if (result.ok) refresh();
  return result;
}

/** Deletes hours logged by hand. */
export async function deleteHours(locale: string, hoursId: string): Promise<ActionResult> {
  if (!id.safeParse(hoursId).success) return badInput;
  const { ctx, refused } = await workspaceFor(locale, "shift.write");
  if (!ctx) return refused;
  const got = await callApi(() =>
    ctx.api.DELETE("/v1/tenants/{tenant_id}/volunteer-hours/{hours_id}", { params: { path: { tenant_id: ctx.current.id, hours_id: hoursId } } }),
  );
  const result = settle(got, ctx.session, ctx.locale, () => null);
  if (result.ok) refresh();
  return result;
}
