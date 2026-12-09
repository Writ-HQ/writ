"use server";

import { z } from "zod";

import { badInput, type ActionResult } from "@/lib/actions/result";
import { settle } from "@/lib/actions/server";
import { callApi } from "@/lib/api/call";
import { NOTES_MAX, TITLE_MAX } from "@/lib/tasks/tasks";
import { can } from "@/lib/workspace/roles";
import { actionWorkspace } from "@/lib/workspace/server";

// The team's tasks (decision 0055). Each checks its input's shape and the
// role; the API checks the rest, such as who a task may be for. The pages
// refresh themselves after a change.

const id = z.uuid();
const day = z.iso.date();
const fields = {
  title: z.string().trim().min(1).max(TITLE_MAX),
  notes: z.string().max(NOTES_MAX),
  person_id: id,
  assignee_id: id,
  due_on: day,
};
const create = z.object(fields).partial({ notes: true, person_id: true, assignee_id: true, due_on: true }).strict();
const update = z
  .object({ ...fields, done: z.boolean(), clear: z.array(z.enum(["person_id", "assignee_id", "due_on"])).max(3) })
  .partial()
  .strict();

async function writer(locale: string) {
  const ctx = await actionWorkspace(locale);
  if (!ctx) return null;
  if (!can(ctx.current.role, "person.write")) return "denied" as const;
  return ctx;
}
const denied = { ok: false, error: "permission_denied" } as const;

export async function addTask(locale: string, body: unknown): Promise<ActionResult> {
  const b = create.safeParse(body);
  if (!b.success) return badInput;
  const ctx = await writer(locale);
  if (!ctx) return badInput;
  if (ctx === "denied") return denied;
  const got = await callApi(() => ctx.api.POST("/v1/tenants/{tenant_id}/tasks", { params: { path: { tenant_id: ctx.current.id } }, body: b.data }));
  return settle(got, ctx.session, ctx.locale, () => null);
}

export async function changeTask(locale: string, taskId: string, body: unknown): Promise<ActionResult> {
  const b = update.safeParse(body);
  if (!id.safeParse(taskId).success || !b.success) return badInput;
  const ctx = await writer(locale);
  if (!ctx) return badInput;
  if (ctx === "denied") return denied;
  const got = await callApi(() =>
    ctx.api.PATCH("/v1/tenants/{tenant_id}/tasks/{task_id}", { params: { path: { tenant_id: ctx.current.id, task_id: taskId } }, body: b.data }),
  );
  return settle(got, ctx.session, ctx.locale, () => null);
}

export async function deleteTask(locale: string, taskId: string): Promise<ActionResult> {
  if (!id.safeParse(taskId).success) return badInput;
  const ctx = await writer(locale);
  if (!ctx) return badInput;
  if (ctx === "denied") return denied;
  const got = await callApi(() => ctx.api.DELETE("/v1/tenants/{tenant_id}/tasks/{task_id}", { params: { path: { tenant_id: ctx.current.id, task_id: taskId } } }));
  return settle(got, ctx.session, ctx.locale, () => null);
}
