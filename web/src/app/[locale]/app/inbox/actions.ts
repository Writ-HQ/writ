"use server";

import { randomBytes } from "node:crypto";

import { refresh } from "next/cache";
import { cookies } from "next/headers";
import { z } from "zod";

import { badInput, type ActionResult } from "@/lib/actions/result";
import { settle } from "@/lib/actions/server";
import { callApi } from "@/lib/api/call";
import { readAuthConfig } from "@/lib/auth/config";
import {
  checkState,
  MAX_REPLY,
  CONNECT_WHAT,
  type ConnectWhat,
  connectWhatOf,
  instagramOffered,
  META_STATE_COOKIE,
  META_STATE_MAX_AGE,
  metaLoginUrl,
  readMetaConnect,
  redirectUriFor,
  standInReturnUrl,
  stateCookieValue,
  type SocialAccount,
  type TakenAccount,
} from "@/lib/inbox/inbox";
import { can, type Permission } from "@/lib/workspace/roles";
import { actionWorkspace } from "@/lib/workspace/server";

// Changes to the inbox (decision 0024). Each checks its input's shape and
// the role; the API checks everything again. Message text is personal
// data: it goes to the API and nowhere else, and is never logged.

const id = z.uuid();

async function withRole(locale: string, permission: Permission) {
  const ctx = await actionWorkspace(locale);
  if (!ctx) return null;
  if (!can(ctx.current.role, permission)) return "denied" as const;
  return ctx;
}
const denied = { ok: false, error: "permission_denied" } as const;

const change = z
  .object({ status: z.enum(["open", "done"]), unread: z.boolean(), person_id: id, clear: z.array(z.literal("person_id")).max(1) })
  .partial()
  .strict();

/** Marks a conversation done or open, read or unread, or links it to a person (or, with clear, unlinks). */
export async function updateThread(locale: string, threadId: string, body: unknown): Promise<ActionResult> {
  const b = change.safeParse(body);
  if (!id.safeParse(threadId).success || !b.success) return badInput;
  if (Object.keys(b.data).length === 0) return { ok: true, data: null };
  const ctx = await withRole(locale, "inbox.reply");
  if (!ctx) return badInput;
  if (ctx === "denied") return denied;
  const got = await callApi(() =>
    ctx.api.PATCH("/v1/tenants/{tenant_id}/social-threads/{thread_id}", { params: { path: { tenant_id: ctx.current.id, thread_id: threadId } }, body: b.data }),
  );
  const result = settle(got, ctx.session, ctx.locale, () => null);
  if (result.ok) refresh();
  return result;
}

/** Sends a reply, queued by the API and sent through Meta in the background. */
export async function reply(locale: string, threadId: string, text: string): Promise<ActionResult> {
  const body = z.string().trim().min(1).max(MAX_REPLY).safeParse(text);
  if (!id.safeParse(threadId).success || !body.success) return badInput;
  const ctx = await withRole(locale, "inbox.reply");
  if (!ctx) return badInput;
  if (ctx === "denied") return denied;
  const got = await callApi(() =>
    ctx.api.POST("/v1/tenants/{tenant_id}/social-threads/{thread_id}/messages", {
      params: { path: { tenant_id: ctx.current.id, thread_id: threadId } },
      body: { text: body.data },
    }),
  );
  const result = settle(got, ctx.session, ctx.locale, () => null);
  if (result.ok) refresh();
  return result;
}

/**
 * Replies publicly to one of the person's comments (decision 0035), queued
 * by the API and sent through Meta in the background.
 */
export async function replyToComment(locale: string, threadId: string, commentId: string, text: string): Promise<ActionResult> {
  const body = z.string().trim().min(1).max(MAX_REPLY).safeParse(text);
  if (!id.safeParse(threadId).success || !id.safeParse(commentId).success || !body.success) return badInput;
  const ctx = await withRole(locale, "inbox.reply");
  if (!ctx) return badInput;
  if (ctx === "denied") return denied;
  const got = await callApi(() =>
    ctx.api.POST("/v1/tenants/{tenant_id}/social-threads/{thread_id}/comments", {
      params: { path: { tenant_id: ctx.current.id, thread_id: threadId } },
      body: { reply_to: commentId, text: body.data },
    }),
  );
  const result = settle(got, ctx.session, ctx.locale, () => null);
  if (result.ok) refresh();
  return result;
}

const moderation = z.enum(["hide", "unhide", "delete"]);

/**
 * Hides, shows again or deletes one of the person's comments on Meta, in
 * the background. Hiding and showing are for whoever replies; deleting for
 * owners and admins.
 */
export async function moderateComment(locale: string, threadId: string, commentId: string, action: string): Promise<ActionResult> {
  const a = moderation.safeParse(action);
  if (!id.safeParse(threadId).success || !id.safeParse(commentId).success || !a.success) return badInput;
  const ctx = await withRole(locale, a.data === "delete" ? "social.manage" : "inbox.reply");
  if (!ctx) return badInput;
  if (ctx === "denied") return denied;
  const got = await callApi(() =>
    ctx.api.POST("/v1/tenants/{tenant_id}/social-threads/{thread_id}/comments/{comment_id}/moderation", {
      params: { path: { tenant_id: ctx.current.id, thread_id: threadId, comment_id: commentId } },
      body: { action: a.data },
    }),
  );
  const result = settle(got, ctx.session, ctx.locale, () => null);
  if (result.ok) refresh();
  return result;
}

/** Deletes a conversation for good, for someone who asked to be forgotten. */
export async function deleteThread(locale: string, threadId: string): Promise<ActionResult> {
  if (!id.safeParse(threadId).success) return badInput;
  const ctx = await withRole(locale, "social.manage");
  if (!ctx) return badInput;
  if (ctx === "denied") return denied;
  const got = await callApi(() =>
    ctx.api.DELETE("/v1/tenants/{tenant_id}/social-threads/{thread_id}", { params: { path: { tenant_id: ctx.current.id, thread_id: threadId } } }),
  );
  return settle(got, ctx.session, ctx.locale, () => null);
}

/** Disconnects a Page or Instagram account. Its conversations stay. */
export async function disconnectAccount(locale: string, accountId: string): Promise<ActionResult> {
  if (!id.safeParse(accountId).success) return badInput;
  const ctx = await withRole(locale, "social.manage");
  if (!ctx) return badInput;
  if (ctx === "denied") return denied;
  const got = await callApi(() =>
    ctx.api.DELETE("/v1/tenants/{tenant_id}/social-accounts/{account_id}", { params: { path: { tenant_id: ctx.current.id, account_id: accountId } } }),
  );
  const result = settle(got, ctx.session, ctx.locale, () => null);
  if (result.ok) refresh();
  return result;
}

/**
 * Starts signing in with Meta: remembers a random state for this browser
 * and workspace, and returns where to send the person. With the stand-in
 * there is no Meta, so the address is the finishing page with a made-up code.
 */
export async function startConnect(locale: string, what: ConnectWhat): Promise<ActionResult<{ url: string }>> {
  if (!z.enum(CONNECT_WHAT).safeParse(what).success) return badInput;
  const ctx = await withRole(locale, "social.manage");
  if (!ctx) return badInput;
  if (ctx === "denied") return denied;
  const meta = readMetaConnect(process.env);
  const auth = readAuthConfig();
  if (meta.mode === "off" || (what === "facebook_instagram" && !instagramOffered(process.env)))
    return { ok: false, error: "provider_not_configured" };
  if (!auth.ok) return { ok: false, error: "service_unavailable" };
  const state = randomBytes(24).toString("base64url");
  (await cookies()).set(META_STATE_COOKIE, stateCookieValue(state, ctx.current.id, what), {
    httpOnly: true,
    secure: auth.config.secure,
    // Lax: the cookie must come back on Meta's top-level redirect to us.
    sameSite: "lax",
    path: `/${ctx.locale}/app/inbox`,
    maxAge: META_STATE_MAX_AGE,
  });
  const redirectUri = redirectUriFor(auth.config.appUrl, ctx.locale);
  const url = meta.mode === "meta" ? metaLoginUrl(meta.appId, redirectUri, state, what) : standInReturnUrl(redirectUri, state, `standin-${randomBytes(6).toString("hex")}`);
  return { ok: true, data: { url } };
}

export type Connected = { connected: Pick<SocialAccount, "id" | "platform" | "name">[]; taken: TakenAccount[] };

/**
 * Finishes signing in with Meta: checks the state against this browser's,
 * once, and sends the API the code Meta gave, with the same redirect URI.
 */
export async function finishConnect(locale: string, input: { code: string; state: string }): Promise<ActionResult<Connected>> {
  const b = z.object({ code: z.string().min(1).max(2000), state: z.string().min(1).max(200) }).strict().safeParse(input);
  if (!b.success) return badInput;
  const ctx = await withRole(locale, "social.manage");
  if (!ctx) return badInput;
  if (ctx === "denied") return denied;
  const jar = await cookies();
  const cookie = jar.get(META_STATE_COOKIE)?.value;
  // One use only, whatever happens next.
  jar.set(META_STATE_COOKIE, "", { path: `/${ctx.locale}/app/inbox`, maxAge: 0 });
  const check = checkState(cookie, b.data.state, ctx.current.id);
  if (check !== "ok") return { ok: false, error: check === "other_workspace" ? "conflict" : "bad_input" };
  const auth = readAuthConfig();
  if (!auth.ok) return { ok: false, error: "service_unavailable" };
  // Not retried: Meta's code works once, and a 503 may come after Writ used it.
  const got = await callApi(
    () =>
      ctx.api.POST("/v1/tenants/{tenant_id}/social-accounts/connect", {
        params: { path: { tenant_id: ctx.current.id } },
        body: { code: b.data.code, redirect_uri: redirectUriFor(auth.config.appUrl, ctx.locale), facebook_only: connectWhatOf(cookie) === "facebook" },
      }),
    { delays: [] },
  );
  return settle(got, ctx.session, ctx.locale, (r) => ({
    connected: r.connected.map(({ id, platform, name }) => ({ id, platform, name })),
    taken: r.taken,
  }));
}
