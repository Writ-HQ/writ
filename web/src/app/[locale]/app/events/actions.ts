"use server";

import { refresh } from "next/cache";
import { z } from "zod";

import { badInput, type ActionResult } from "@/lib/actions/result";
import { settle } from "@/lib/actions/server";
import { callApi } from "@/lib/api/call";
import { CAPACITY_MAX, DESCRIPTION_MAX, PLACE_MAX, TITLE_MAX, URL_MAX } from "@/lib/events/events";
import { can, type Permission } from "@/lib/workspace/roles";
import { actionWorkspace } from "@/lib/workspace/server";

// Events (decision 0071): owners, admins and staff add, change and cancel
// events, add people and check them in (event.write); owners and admins
// delete them (event.manage). The API checks both again. Every change
// refreshes the page it was made from, except adding and deleting an
// event, after which the page moves on.

async function workspaceFor(locale: string, permission: Permission) {
  const ctx = await actionWorkspace(locale);
  if (!ctx) return { ctx: null, refused: badInput };
  if (!can(ctx.current.role, permission))
    return {
      ctx: null,
      refused: { ok: false, error: "permission_denied" } as const,
    };
  return { ctx, refused: null };
}

const id = z.uuid();
const title = z.string().min(1).max(TITLE_MAX).nullable();
const description = z.string().max(DESCRIPTION_MAX);
const eventBody = z
  .object({
    title_en: title,
    title_fr: title,
    description_en: description,
    description_fr: description,
    place: z.string().max(PLACE_MAX),
    online_url: z.string().max(URL_MAX),
    starts_at: z.iso.datetime(),
    ends_at: z.iso.datetime(),
    capacity: z.number().int().min(1).max(CAPACITY_MAX).nullable(),
    public: z.boolean(),
  })
  .strict()
  .refine((b) => b.title_en !== null || b.title_fr !== null);

/** Adds an event; returns its id. */
export async function createEvent(locale: string, input: unknown): Promise<ActionResult<{ id: string }>> {
  const b = eventBody.safeParse(input);
  if (!b.success) return badInput;
  const { ctx, refused } = await workspaceFor(locale, "event.write");
  if (!ctx) return refused;
  const got = await callApi(() =>
    ctx.api.POST("/v1/tenants/{tenant_id}/events", {
      params: { path: { tenant_id: ctx.current.id } },
      body: b.data,
    }),
  );
  return settle(got, ctx.session, ctx.locale, (e) => ({ id: e.id }));
}

/** Changes an event. */
export async function updateEvent(locale: string, eventId: string, input: unknown): Promise<ActionResult> {
  const b = eventBody.safeParse(input);
  if (!b.success || !id.safeParse(eventId).success) return badInput;
  const { ctx, refused } = await workspaceFor(locale, "event.write");
  if (!ctx) return refused;
  const got = await callApi(() =>
    ctx.api.PUT("/v1/tenants/{tenant_id}/events/{event_id}", {
      params: { path: { tenant_id: ctx.current.id, event_id: eventId } },
      body: b.data,
    }),
  );
  const result = settle(got, ctx.session, ctx.locale, () => null);
  if (result.ok) refresh();
  return result;
}

/** Cancels an event; with notify, those going and waitlisted are emailed. */
export async function cancelEvent(locale: string, eventId: string, notify: unknown): Promise<ActionResult> {
  if (!id.safeParse(eventId).success || typeof notify !== "boolean") return badInput;
  const { ctx, refused } = await workspaceFor(locale, "event.write");
  if (!ctx) return refused;
  const got = await callApi(() =>
    ctx.api.POST("/v1/tenants/{tenant_id}/events/{event_id}/cancel", {
      params: { path: { tenant_id: ctx.current.id, event_id: eventId } },
      body: { notify },
    }),
  );
  const result = settle(got, ctx.session, ctx.locale, () => null);
  if (result.ok) refresh();
  return result;
}

/** Deletes an event: its page and links stop working. */
export async function deleteEvent(locale: string, eventId: string): Promise<ActionResult> {
  if (!id.safeParse(eventId).success) return badInput;
  const { ctx, refused } = await workspaceFor(locale, "event.manage");
  if (!ctx) return refused;
  const got = await callApi(() =>
    ctx.api.DELETE("/v1/tenants/{tenant_id}/events/{event_id}", {
      params: { path: { tenant_id: ctx.current.id, event_id: eventId } },
    }),
  );
  return settle(got, ctx.session, ctx.locale, () => null);
}

/** Puts a person on an event: going, or on the waitlist when it is full and waitlist is true. */
export async function addToEvent(locale: string, eventId: string, personId: string, waitlist: unknown): Promise<ActionResult> {
  if (!id.safeParse(eventId).success || !id.safeParse(personId).success || typeof waitlist !== "boolean") return badInput;
  const { ctx, refused } = await workspaceFor(locale, "event.write");
  if (!ctx) return refused;
  const got = await callApi(() =>
    ctx.api.POST("/v1/tenants/{tenant_id}/events/{event_id}/rsvps", {
      params: { path: { tenant_id: ctx.current.id, event_id: eventId } },
      body: { person_id: personId, waitlist },
    }),
  );
  const result = settle(got, ctx.session, ctx.locale, () => null);
  if (result.ok) refresh();
  return result;
}

const status = z.enum(["going", "waitlisted", "cancelled", "attended", "no_show"]);

/** Checks someone in, marks a no-show, cancels, or moves them on or off the waitlist. */
export async function setRsvpStatus(locale: string, eventId: string, rsvpId: string, to: unknown): Promise<ActionResult> {
  const s = status.safeParse(to);
  if (!s.success || !id.safeParse(eventId).success || !id.safeParse(rsvpId).success) return badInput;
  const { ctx, refused } = await workspaceFor(locale, "event.write");
  if (!ctx) return refused;
  const got = await callApi(() =>
    ctx.api.PATCH("/v1/tenants/{tenant_id}/events/{event_id}/rsvps/{rsvp_id}", {
      params: {
        path: { tenant_id: ctx.current.id, event_id: eventId, rsvp_id: rsvpId },
      },
      body: { status: s.data },
    }),
  );
  const result = settle(got, ctx.session, ctx.locale, () => null);
  if (result.ok) refresh();
  return result;
}
