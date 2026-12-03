import "server-only";

import { cookies } from "next/headers";
import { redirect } from "next/navigation";
import { cache } from "react";

import { routing, type Locale } from "../../i18n/routing";
import { callApi, type ApiResult } from "../api/call";
import type { ApiClient } from "../api/client";
import { apiFor } from "../api/server";
import { readAuthConfig } from "../auth/config";
import { redirectForProblem, requireSession } from "../auth/server";
import type { Session } from "../auth/session";
import { pickWorkspace, toWorkspace, WORKSPACE_COOKIE, WORKSPACE_COOKIE_MAX_AGE, type Tenant, type Workspace } from "./workspace";

// The signed-in user's workspaces and the one they are working in, read
// once per request (React's cache) by the layout and the page alike.

export type WorkspaceContext = {
  session: Session;
  api: ApiClient;
  workspaces: Workspace[];
  /** Null for someone who belongs to no workspace yet. */
  current: Workspace | null;
};

/** A page's context once it knows there is a workspace. */
export type InWorkspace = WorkspaceContext & { current: Workspace };

/** More would be a person in 500 offices: the list stops there. */
const MAX_PAGES = 5;

export const workspaceContext = cache(async (locale: Locale): Promise<WorkspaceContext> => {
  const session = await requireSession(locale);
  const api = apiFor(session);
  if (!api) redirectForProblem("not_configured", session, locale);
  const list = await listWorkspaces(api);
  if (!list.ok) redirectForProblem(list.problem, session, locale);
  const jar = await cookies();
  const workspaces = list.data.map(toWorkspace);
  return { session, api, workspaces, current: pickWorkspace(workspaces, jar.get(WORKSPACE_COOKIE)?.value) };
});

/**
 * For pages that show a workspace's data. Someone in no workspace is sent to
 * the app's home, which says what to do.
 */
export async function requireWorkspace(locale: Locale): Promise<InWorkspace> {
  const ctx = await workspaceContext(locale);
  if (!ctx.current) redirect(`/${locale}/app`);
  return ctx as InWorkspace;
}

async function listWorkspaces(api: ApiClient): Promise<ApiResult<Tenant[]>> {
  const all: Tenant[] = [];
  let cursor: string | undefined;
  for (let page = 0; page < MAX_PAGES; page++) {
    const got = await callApi(() => api.GET("/v1/tenants", { params: { query: { limit: 100, ...(cursor ? { cursor } : {}) } } }));
    if (!got.ok) return got;
    all.push(...got.data.data);
    cursor = got.data.page.next_cursor ?? undefined;
    if (!cursor) break;
  }
  return { ok: true, data: all };
}

/**
 * For server actions: the workspace context for a locale the action was
 * given, or null for one that is not a locale (the action then refuses).
 */
export async function actionWorkspace(locale: string): Promise<(InWorkspace & { locale: Locale }) | null> {
  if (!(routing.locales as readonly string[]).includes(locale)) return null;
  return { ...(await requireWorkspace(locale as Locale)), locale: locale as Locale };
}

/** Remembers the workspace; only from a server action. */
export async function rememberWorkspace(id: string): Promise<void> {
  const config = readAuthConfig();
  const secure = config.ok ? config.config.secure : true;
  (await cookies()).set(WORKSPACE_COOKIE, id, {
    httpOnly: true,
    secure,
    sameSite: "lax",
    path: "/",
    maxAge: WORKSPACE_COOKIE_MAX_AGE,
  });
}
