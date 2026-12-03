"use server";

import { refresh } from "next/cache";
import { z } from "zod";

import { callApi } from "@/lib/api/call";
import { badInput, type ActionResult } from "@/lib/actions/result";
import { settle } from "@/lib/actions/server";
import { isLink, MAX_NOTE, MAX_TEXT } from "@/lib/posts/posts";
import { can, type Permission } from "@/lib/workspace/roles";
import { actionWorkspace } from "@/lib/workspace/server";

// Changes to scheduled posts (decision 0025). Each checks its input's shape
// and the role; the API checks every rule again (a connected Facebook
// Page, a time in the future, the post's state).

const id = z.uuid();
const text = z
  .string()
  .max(MAX_TEXT * 4)
  .refine((s) => s.trim() !== "" && [...s].length <= MAX_TEXT);
const link = z.string().refine(isLink);
const at = z.iso.datetime();

const create = z.object({ account_id: id, text, link: link.optional(), scheduled_for: at.optional() }).strict();
const update = z
  .object({ account_id: id, text, link, scheduled_for: at, clear: z.array(z.enum(["link", "scheduled_for"])).max(2) })
  .partial()
  .strict();
const note = z.string().trim().min(1).max(MAX_NOTE);

async function withRole(locale: string, permission: Permission) {
  const ctx = await actionWorkspace(locale);
  if (!ctx) return null;
  if (!can(ctx.current.role, permission)) return "denied" as const;
  return ctx;
}
const denied = { ok: false, error: "permission_denied" } as const;

export async function createPost(locale: string, body: unknown): Promise<ActionResult<{ id: string }>> {
  const b = create.safeParse(body);
  if (!b.success) return badInput;
  const ctx = await withRole(locale, "post.write");
  if (!ctx) return badInput;
  if (ctx === "denied") return denied;
  const got = await callApi(() => ctx.api.POST("/v1/tenants/{tenant_id}/social-posts", { params: { path: { tenant_id: ctx.current.id } }, body: b.data }));
  return settle(got, ctx.session, ctx.locale, (p) => ({ id: p.id }));
}

export async function updatePost(locale: string, postId: string, body: unknown): Promise<ActionResult> {
  const b = update.safeParse(body);
  if (!id.safeParse(postId).success || !b.success) return badInput;
  if (Object.keys(b.data).length === 0) return { ok: true, data: null };
  const ctx = await withRole(locale, "post.write");
  if (!ctx) return badInput;
  if (ctx === "denied") return denied;
  const got = await callApi(() =>
    ctx.api.PATCH("/v1/tenants/{tenant_id}/social-posts/{post_id}", { params: { path: { tenant_id: ctx.current.id, post_id: postId } }, body: b.data }),
  );
  const result = settle(got, ctx.session, ctx.locale, () => null);
  if (result.ok) refresh();
  return result;
}

export async function deletePost(locale: string, postId: string): Promise<ActionResult> {
  if (!id.safeParse(postId).success) return badInput;
  const ctx = await withRole(locale, "post.write");
  if (!ctx) return badInput;
  if (ctx === "denied") return denied;
  const got = await callApi(() =>
    ctx.api.DELETE("/v1/tenants/{tenant_id}/social-posts/{post_id}", { params: { path: { tenant_id: ctx.current.id, post_id: postId } } }),
  );
  return settle(got, ctx.session, ctx.locale, () => null);
}

/** Submitting or approving: one call on the post, with no body. */
async function move(locale: string, postId: string, step: "submit" | "approve", permission: Permission): Promise<ActionResult> {
  if (!id.safeParse(postId).success) return badInput;
  const ctx = await withRole(locale, permission);
  if (!ctx) return badInput;
  if (ctx === "denied") return denied;
  const path = { tenant_id: ctx.current.id, post_id: postId };
  const got = await callApi(() =>
    step === "submit"
      ? ctx.api.POST("/v1/tenants/{tenant_id}/social-posts/{post_id}/submit", { params: { path } })
      : ctx.api.POST("/v1/tenants/{tenant_id}/social-posts/{post_id}/approve", { params: { path } }),
  );
  const result = settle(got, ctx.session, ctx.locale, () => null);
  if (result.ok) refresh();
  return result;
}

export async function submitPost(locale: string, postId: string): Promise<ActionResult> {
  return move(locale, postId, "submit", "post.write");
}

export async function approvePost(locale: string, postId: string): Promise<ActionResult> {
  return move(locale, postId, "approve", "post.approve");
}

export async function rejectPost(locale: string, postId: string, why: string): Promise<ActionResult> {
  if (!id.safeParse(postId).success) return badInput;
  const n = note.safeParse(why);
  if (!n.success) return { ok: false, error: "validation_failed", fields: { note: "required" } };
  const ctx = await withRole(locale, "post.approve");
  if (!ctx) return badInput;
  if (ctx === "denied") return denied;
  const got = await callApi(() =>
    ctx.api.POST("/v1/tenants/{tenant_id}/social-posts/{post_id}/reject", {
      params: { path: { tenant_id: ctx.current.id, post_id: postId } },
      body: { note: n.data },
    }),
  );
  const result = settle(got, ctx.session, ctx.locale, () => null);
  if (result.ok) refresh();
  return result;
}
