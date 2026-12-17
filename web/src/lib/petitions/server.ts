import "server-only";

import type { Locale } from "../../i18n/routing";
import { callApi } from "../api/call";
import { orProblem } from "../people/server";
import { can } from "../workspace/roles";
import type { InWorkspace } from "../workspace/server";
import type { Petition, PetitionStatus, Signature } from "./petitions";
import { LIST_PAGE } from "../paging";

type Ctx = InWorkspace & { locale: Locale };

/** Whether the workspace has petitions at all: its kind's pack (decision 0068). */
export function hasPetitions(ctx: InWorkspace): boolean {
  return ctx.current.packs.includes("petitions");
}

/** Whether the caller sees petitions: the pack and petition.read. */
export function readsPetitions(ctx: InWorkspace): boolean {
  return hasPetitions(ctx) && can(ctx.current.role, "petition.read");
}

/** A page of petitions, newest first, of one status or all; null if they could not be loaded. */
export async function loadPetitions(ctx: Ctx, status: PetitionStatus | null, cursor?: string): Promise<{ data: Petition[]; next: string | null } | null> {
  if (!readsPetitions(ctx)) return null;
  const got = await callApi(() =>
    ctx.api.GET("/v1/tenants/{tenant_id}/petitions", {
      params: { path: { tenant_id: ctx.current.id }, query: { limit: LIST_PAGE, ...(status ? { status } : {}), ...(cursor ? { cursor } : {}) } },
    }),
  );
  const page = orProblem(got, ctx);
  return page && { data: page.data, next: page.page.next_cursor ?? null };
}

/** A page of a petition's confirmed signatures, newest first; null if they could not be loaded. */
export async function loadSignatures(ctx: Ctx, petitionId: string, cursor?: string): Promise<{ data: Signature[]; next: string | null } | null> {
  if (!readsPetitions(ctx)) return null;
  const got = await callApi(() =>
    ctx.api.GET("/v1/tenants/{tenant_id}/petitions/{petition_id}/signatures", {
      params: { path: { tenant_id: ctx.current.id, petition_id: petitionId }, query: { limit: LIST_PAGE, ...(cursor ? { cursor } : {}) } },
    }),
  );
  const page = orProblem(got, ctx);
  return page && { data: page.data, next: page.page.next_cursor ?? null };
}
