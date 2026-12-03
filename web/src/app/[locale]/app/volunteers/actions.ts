"use server";

import { refresh } from "next/cache";
import { z } from "zod";

import { callApi } from "@/lib/api/call";
import { allPages } from "@/lib/api/pages";
import { badInput, type ActionResult } from "@/lib/actions/result";
import { settle } from "@/lib/actions/server";
import { MAX_ASSIGNEES, nextAssignees, sameMembers } from "@/lib/volunteers/volunteers";
import { can } from "@/lib/workspace/roles";
import { actionWorkspace } from "@/lib/workspace/server";

// Giving a list to a volunteer, or taking it away (decision 0017). The
// API's PUT /lists/{id}/assignees replaces the list's whole set of
// assignees, so the set is worked out here from the list and the team as
// they are now, read just before the change, never from what the page
// showed: someone else may have assigned it since. The API refuses a set
// worked out from a version that has moved on (409).

const id = z.uuid();

export async function setListAccess(locale: string, listId: string, userId: string, assign: boolean): Promise<ActionResult> {
  if (!id.safeParse(listId).success || !id.safeParse(userId).success || typeof assign !== "boolean") return badInput;
  const ctx = await actionWorkspace(locale);
  if (!ctx) return badInput;
  if (!can(ctx.current.role, "list.manage")) return { ok: false, error: "permission_denied" };
  const tenant = ctx.current.id;

  // The PUT carries the version the set was worked out from. If someone
  // changes the list in between (409), work it out once more from theirs.
  for (let attempt = 0; ; attempt++) {
    const [list, team] = await Promise.all([
      callApi(() => ctx.api.GET("/v1/tenants/{tenant_id}/lists/{list_id}", { params: { path: { tenant_id: tenant, list_id: listId } } })),
      allPages((query) => callApi(() => ctx.api.GET("/v1/tenants/{tenant_id}/members", { params: { path: { tenant_id: tenant }, query } }))),
    ]);
    if (!list.ok) return settle(list, ctx.session, ctx.locale, () => null);
    if (!team.ok) return settle(team, ctx.session, ctx.locale, () => null);

    // This screen gives lists to volunteers only; anyone else is managed elsewhere.
    if (assign && !team.data.some((m) => m.user_id === userId && m.role === "volunteer")) return { ok: false, error: "not_found" };

    const current = list.data.assignees.map((a) => a.id);
    const next = nextAssignees(
      current,
      team.data.map((m) => m.user_id),
      userId,
      assign,
    );
    if (sameMembers(current, next)) {
      // Already so (someone else made the change): show the page as it is.
      refresh();
      return { ok: true, data: null };
    }
    if (next.length > MAX_ASSIGNEES) return { ok: false, error: "validation_failed" };

    const got = await callApi(() =>
      ctx.api.PUT("/v1/tenants/{tenant_id}/lists/{list_id}/assignees", {
        params: { path: { tenant_id: tenant, list_id: listId } },
        body: { user_ids: next, version: list.data.assignees_version },
      }),
    );
    if (!got.ok && got.status === 409 && attempt === 0) continue;
    const result = settle(got, ctx.session, ctx.locale, () => null);
    if (result.ok || result.error === "conflict") refresh();
    return result;
  }
}
