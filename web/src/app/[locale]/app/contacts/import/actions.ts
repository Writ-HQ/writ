"use server";

import { refresh } from "next/cache";
import { z } from "zod";

import { callApi } from "@/lib/api/call";
import { badInput, type ActionResult } from "@/lib/actions/result";
import { settle } from "@/lib/actions/server";
import { isOfficeExport, MAX_IMPORT_BYTES, targets } from "@/lib/imports/mapping";
import { consentChannels } from "@/lib/people/people";
import { can } from "@/lib/workspace/roles";
import { actionWorkspace } from "@/lib/workspace/server";

// The import's steps (decision 0019): upload, check with a mapping, commit,
// and undo. Owners and admins only (import.manage).

const id = z.uuid();

async function manager(locale: string) {
  const ctx = await actionWorkspace(locale);
  if (!ctx) return null;
  if (!can(ctx.current.role, "import.manage")) return "denied" as const;
  return ctx;
}
const denied = { ok: false, error: "permission_denied" } as const;

export type UploadProblem = "empty" | "too_large" | "office_export";

/** Uploads the CSV file in `form` ("file"). The file's bytes go to the API as they are, so it can read Windows-1252. */
export async function uploadImport(locale: string, form: FormData): Promise<ActionResult<{ id: string }> | { ok: false; error: "file"; problem: UploadProblem }> {
  const file = form.get("file");
  if (!(file instanceof File)) return badInput;
  if (file.size === 0) return { ok: false, error: "file", problem: "empty" };
  if (file.size > MAX_IMPORT_BYTES) return { ok: false, error: "file", problem: "too_large" };
  const ctx = await manager(locale);
  if (!ctx) return badInput;
  if (ctx === "denied") return denied;
  const bytes = new Uint8Array(await file.arrayBuffer());
  if (ctx.current.kind === "campaign" && isOfficeExport(new TextDecoder().decode(bytes.subarray(0, 64)))) return { ok: false, error: "file", problem: "office_export" };
  const got = await callApi(() =>
    ctx.api.POST("/v1/tenants/{tenant_id}/imports", {
      params: { path: { tenant_id: ctx.current.id } },
      // The schema types the body as text; the bytes go as they are.
      body: bytes as unknown as string,
      bodySerializer: (b: unknown) => b as BodyInit,
      headers: { "Content-Type": "text/csv" },
    }),
  );
  return settle(got, ctx.session, ctx.locale, (imp) => ({ id: imp.id }));
}

/**
 * Uploads an audience exported from Mailchimp (decision 0092): its ZIP,
 * or one of the CSVs in it, with the file's own name, which says which
 * kind of people a lone CSV holds.
 */
export async function uploadMailchimpImport(locale: string, form: FormData): Promise<ActionResult<{ id: string }> | { ok: false; error: "file"; problem: UploadProblem }> {
  const file = form.get("file");
  if (!(file instanceof File)) return badInput;
  if (file.size === 0) return { ok: false, error: "file", problem: "empty" };
  if (file.size > MAX_IMPORT_BYTES) return { ok: false, error: "file", problem: "too_large" };
  const ctx = await manager(locale);
  if (!ctx) return badInput;
  if (ctx === "denied") return denied;
  const bytes = new Uint8Array(await file.arrayBuffer());
  const got = await callApi(() =>
    ctx.api.POST("/v1/tenants/{tenant_id}/imports/mailchimp", {
      params: { path: { tenant_id: ctx.current.id }, query: { filename: file.name.slice(0, 255) } },
      // The schema types the body as text; the bytes go as they are.
      body: bytes as unknown as string,
      bodySerializer: (b: unknown) => b as BodyInit,
      headers: { "Content-Type": "application/octet-stream" },
    }),
  );
  return settle(got, ctx.session, ctx.locale, (imp) => ({ id: imp.id }));
}

const options = z
  .object({
    tag_ids: z.array(id).max(50).optional(),
    consent: z.object({ channel: z.enum(consentChannels as [string, ...string[]]), status: z.enum(["opted_in", "opted_out"]) }).optional(),
    on_duplicate: z.enum(["skip", "create"]).optional(),
  })
  .strict();

const check = z
  .object({
    mapping: z
      .array(z.object({ column: z.int().min(0).max(1000), target: z.enum(targets as [string, ...string[]]), field_id: id.optional() }).strict())
      .min(1)
      .max(200),
    options,
  })
  .strict();

/** Checks the file against a mapping; the page then shows what would be imported. */
export async function checkImport(locale: string, importId: string, input: unknown): Promise<ActionResult> {
  const c = check.safeParse(input);
  if (!id.safeParse(importId).success || !c.success) return badInput;
  const ctx = await manager(locale);
  if (!ctx) return badInput;
  if (ctx === "denied") return denied;
  const got = await callApi(() =>
    ctx.api.POST("/v1/tenants/{tenant_id}/imports/{import_id}/check", {
      params: { path: { tenant_id: ctx.current.id, import_id: importId } },
      body: c.data as never,
    }),
  );
  const result = settle(got, ctx.session, ctx.locale, () => null);
  if (result.ok) refresh();
  return result;
}

async function step(locale: string, importId: string, which: "commit" | "undo"): Promise<ActionResult> {
  if (!id.safeParse(importId).success) return badInput;
  const ctx = await manager(locale);
  if (!ctx) return badInput;
  if (ctx === "denied") return denied;
  const params = { path: { tenant_id: ctx.current.id, import_id: importId } };
  const got = await callApi(() =>
    which === "commit"
      ? ctx.api.POST("/v1/tenants/{tenant_id}/imports/{import_id}/commit", { params })
      : ctx.api.POST("/v1/tenants/{tenant_id}/imports/{import_id}/undo", { params }),
  );
  const result = settle(got, ctx.session, ctx.locale, () => null);
  if (result.ok) refresh();
  return result;
}

/** Imports the checked rows, all or none, in the background. */
export async function commitImport(locale: string, importId: string): Promise<ActionResult> {
  return step(locale, importId, "commit");
}

/** Deletes the people the import created. */
export async function undoImport(locale: string, importId: string): Promise<ActionResult> {
  return step(locale, importId, "undo");
}
