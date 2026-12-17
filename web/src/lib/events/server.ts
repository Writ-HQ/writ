import "server-only";

import type { Locale } from "../../i18n/routing";
import { callApi } from "../api/call";
import { orProblem } from "../people/server";
import { can } from "../workspace/roles";
import type { InWorkspace } from "../workspace/server";
import type { Event, PersonEvent, Rsvp, When } from "./events";
import { LIST_PAGE } from "../paging";

type Ctx = InWorkspace & { locale: Locale };

/** Whether the caller sees events: every kind of workspace has them (decision 0071). */
export function readsEvents(ctx: InWorkspace): boolean {
  return can(ctx.current.role, "event.read");
}

/** A page of events: upcoming soonest first, or past latest first; null if they could not be loaded. */
export async function loadEvents(ctx: Ctx, when: When, cursor?: string): Promise<{ data: Event[]; next: string | null } | null> {
  if (!readsEvents(ctx)) return null;
  const got = await callApi(() =>
    ctx.api.GET("/v1/tenants/{tenant_id}/events", {
      params: {
        path: { tenant_id: ctx.current.id },
        query: { when, limit: LIST_PAGE, ...(cursor ? { cursor } : {}) },
      },
    }),
  );
  const page = orProblem(got, ctx);
  return page && { data: page.data, next: page.page.next_cursor ?? null };
}

/** Everyone who answered an event; null if they could not be loaded. */
export async function loadRsvps(ctx: Ctx, eventId: string): Promise<Rsvp[] | null> {
  if (!readsEvents(ctx)) return null;
  const got = await callApi(() =>
    ctx.api.GET("/v1/tenants/{tenant_id}/events/{event_id}/rsvps", {
      params: { path: { tenant_id: ctx.current.id, event_id: eventId } },
    }),
  );
  return orProblem(got, ctx)?.data ?? null;
}

/** A person's latest answers to events; null if they could not be loaded. */
export async function loadPersonEvents(ctx: Ctx, personId: string): Promise<{ data: PersonEvent[]; more: boolean } | null> {
  if (!readsEvents(ctx) || !can(ctx.current.role, "person.read")) return null;
  const got = await callApi(() =>
    ctx.api.GET("/v1/tenants/{tenant_id}/people/{person_id}/events", {
      params: {
        path: { tenant_id: ctx.current.id, person_id: personId },
        query: { limit: 10 },
      },
    }),
  );
  const page = orProblem(got, ctx);
  return page && { data: page.data, more: !!page.page.next_cursor };
}
