"use server";

import { refresh } from "next/cache";
import { redirect } from "next/navigation";
import { z } from "zod";

import { callApi } from "@/lib/api/call";
import { badInput, type ActionResult } from "@/lib/actions/result";
import { settle } from "@/lib/actions/server";
import { checkField, checkLabel, checkOptions, cleanName, isFieldKind, MAX_TAG } from "@/lib/people/fields";
import { can, roles, type Permission } from "@/lib/workspace/roles";
import { actionWorkspace } from "@/lib/workspace/server";
import { assignableRoles, invitableRoles } from "@/lib/workspace/team";
import { isTimeZone } from "@/lib/workspace/time-zone";
import { MAX_DISTRICT_QUERY, type District } from "@/lib/places/places";
import { chosenSections } from "@/lib/workspace/setup";
import { isEmailLanguage, type ChosenSection } from "@/lib/workspace/workspace";

// The Team page's changes. Each checks its input and the user's role (so
// it never sends what would be refused), then lets the API decide: it
// checks every rule again under a lock (decision 0009).

const id = z.uuid();
const role = z.enum(roles as [string, ...string[]]).transform((r) => r as (typeof roles)[number]);

export async function changeRole(locale: string, memberId: string, newRole: string): Promise<ActionResult> {
  const input = z.object({ memberId: id, role }).safeParse({ memberId, role: newRole });
  const ctx = await actionWorkspace(locale);
  if (!input.success || !ctx) return badInput;
  if (!assignableRoles(ctx.current.role).includes(input.data.role)) return { ok: false, error: "permission_denied" };
  const got = await callApi(() =>
    ctx.api.PATCH("/v1/tenants/{tenant_id}/members/{member_id}", {
      params: { path: { tenant_id: ctx.current.id, member_id: input.data.memberId } },
      body: { role: input.data.role },
    }),
  );
  const result = settle(got, ctx.session, ctx.locale, () => null);
  if (result.ok) refresh();
  return result;
}

export async function removeMember(locale: string, memberId: string): Promise<ActionResult> {
  const input = id.safeParse(memberId);
  const ctx = await actionWorkspace(locale);
  if (!input.success || !ctx) return badInput;
  const got = await callApi(() =>
    ctx.api.DELETE("/v1/tenants/{tenant_id}/members/{member_id}", { params: { path: { tenant_id: ctx.current.id, member_id: input.data } } }),
  );
  const result = settle(got, ctx.session, ctx.locale, () => null);
  if (result.ok) refresh();
  return result;
}

/** Leaves the current workspace (removing one's own membership) and opens the app's home. */
export async function leaveWorkspace(locale: string, memberId: string): Promise<ActionResult> {
  const result = await removeMember(locale, memberId);
  if (!result.ok) return result;
  redirect(`/${locale}/app`);
}

const invitation = z.object({ email: z.email().max(320), role, send_email: z.boolean() });

/**
 * Invites an address. With sendEmail, Writ emails the link (token null);
 * otherwise, or on a server that sends no email, it returns the one-time
 * token, for the page to show as a link.
 */
export async function invite(
  locale: string,
  values: { email: string; role: string; sendEmail?: boolean },
): Promise<ActionResult<{ token: string | null }>> {
  const input = invitation.safeParse({ email: values?.email?.trim(), role: values?.role, send_email: values?.sendEmail ?? true });
  const ctx = await actionWorkspace(locale);
  if (!ctx) return badInput;
  if (!input.success) return { ok: false, error: "validation_failed", fields: { email: "invalid" } };
  if (!invitableRoles(ctx.current.role).includes(input.data.role)) return { ok: false, error: "permission_denied" };
  const got = await callApi(() =>
    ctx.api.POST("/v1/tenants/{tenant_id}/invitations", { params: { path: { tenant_id: ctx.current.id } }, body: input.data }),
  );
  const result = settle(got, ctx.session, ctx.locale, (data) => ({ token: data.token ?? null }));
  if (result.ok) refresh();
  return result;
}

export async function revokeInvitation(locale: string, invitationId: string): Promise<ActionResult> {
  const input = id.safeParse(invitationId);
  const ctx = await actionWorkspace(locale);
  if (!input.success || !ctx) return badInput;
  const got = await callApi(() =>
    ctx.api.DELETE("/v1/tenants/{tenant_id}/invitations/{invitation_id}", {
      params: { path: { tenant_id: ctx.current.id, invitation_id: input.data } },
    }),
  );
  const result = settle(got, ctx.session, ctx.locale, () => null);
  if (result.ok) refresh();
  return result;
}

/** Changes the workspace's clock: owners and admins (tenant.update). */
export async function setTimeZone(locale: string, zone: string): Promise<ActionResult> {
  const ctx = await actionWorkspace(locale);
  if (!ctx || !isTimeZone(zone)) return badInput;
  if (!can(ctx.current.role, "tenant.update")) return { ok: false, error: "permission_denied" };
  const got = await callApi(() =>
    ctx.api.PATCH("/v1/tenants/{tenant_id}", { params: { path: { tenant_id: ctx.current.id } }, body: { time_zone: zone } }),
  );
  const result = settle(got, ctx.session, ctx.locale, () => null);
  if (result.ok) refresh();
  return result;
}

/**
 * The language of every email Writ sends for the workspace (decision
 * 0093): owners and admins choose English or French.
 */
export async function setEmailLanguage(locale: string, language: string): Promise<ActionResult> {
  const ctx = await actionWorkspace(locale);
  if (!ctx || !isEmailLanguage(language)) return badInput;
  if (!can(ctx.current.role, "tenant.update")) return { ok: false, error: "permission_denied" };
  const got = await callApi(() =>
    ctx.api.PATCH("/v1/tenants/{tenant_id}", { params: { path: { tenant_id: ctx.current.id } }, body: { default_locale: language } }),
  );
  const result = settle(got, ctx.session, ctx.locale, () => null);
  if (result.ok) refresh();
  return result;
}

/**
 * The workspace's own riding (decision 0075): owners and admins choose
 * it from a set of boundaries Writ has loaded, or clear it.
 */
export async function setRiding(locale: string, districtId: string | null): Promise<ActionResult> {
  const ctx = await actionWorkspace(locale);
  if (!ctx || (districtId !== null && !id.safeParse(districtId).success)) return badInput;
  if (!can(ctx.current.role, "tenant.update")) return { ok: false, error: "permission_denied" };
  const path = { params: { path: { tenant_id: ctx.current.id } } };
  const got =
    districtId === null
      ? await callApi(() => ctx.api.DELETE("/v1/tenants/{tenant_id}/riding", path))
      : await callApi(() => ctx.api.PUT("/v1/tenants/{tenant_id}/riding", { ...path, body: { district_id: districtId } }));
  const result = settle(got, ctx.session, ctx.locale, () => null);
  if (result.ok) refresh();
  return result;
}

/** The ridings of one set whose name contains the words, for choosing the workspace's riding. */
export async function findDistricts(locale: string, setId: string, query: string): Promise<ActionResult<District[]>> {
  const ctx = await actionWorkspace(locale);
  if (!ctx || !id.safeParse(setId).success || typeof query !== "string" || query.length > MAX_DISTRICT_QUERY) return badInput;
  if (!can(ctx.current.role, "tenant.update")) return { ok: false, error: "permission_denied" };
  const q = query.trim();
  const got = await callApi(() =>
    ctx.api.GET("/v1/tenants/{tenant_id}/district-sets/{set_id}/districts", {
      params: { path: { tenant_id: ctx.current.id, set_id: setId }, query: q ? { q } : {} },
    }),
  );
  return settle(got, ctx.session, ctx.locale, (page) => page.data);
}

/**
 * The sections the workspace shows in the sidebar (decision 0066): owners
 * and admins. Hiding one changes no one's access.
 */
export async function setSections(locale: string, chosen: string[]): Promise<ActionResult> {
  const ctx = await actionWorkspace(locale);
  if (!ctx || !Array.isArray(chosen) || !chosen.every((c) => (chosenSections as readonly unknown[]).includes(c)) || new Set(chosen).size !== chosen.length) return badInput;
  if (!can(ctx.current.role, "tenant.update")) return { ok: false, error: "permission_denied" };
  const got = await callApi(() =>
    ctx.api.PATCH("/v1/tenants/{tenant_id}", { params: { path: { tenant_id: ctx.current.id } }, body: { sections: chosen as ChosenSection[] } }),
  );
  const result = settle(got, ctx.session, ctx.locale, () => null);
  if (result.ok) refresh();
  return result;
}

// The workspace's custom fields and tags: owners and admins (field.manage,
// tag.manage). A name or label in use comes back as conflict, which the
// page words for itself.

async function manager(locale: string, permission: Permission) {
  const ctx = await actionWorkspace(locale);
  if (!ctx) return null;
  if (!can(ctx.current.role, permission)) return "denied" as const;
  return ctx;
}

const denied = { ok: false, error: "permission_denied" } as const;

export async function createField(locale: string, values: { label: string; kind: string; options: string[] }): Promise<ActionResult> {
  const kind = values?.kind;
  if (!isFieldKind(kind) || !Array.isArray(values.options)) return badInput;
  const label = String(values.label ?? "").trim();
  const options = kind === "choice" ? values.options.map((o) => String(o).trim()).filter(Boolean) : [];
  const problems = checkField({ label, kind, options });
  if (Object.keys(problems).length) return { ok: false, error: "validation_failed", fields: fieldProblems(problems) };
  const ctx = await manager(locale, "field.manage");
  if (!ctx) return badInput;
  if (ctx === "denied") return denied;
  const got = await callApi(() =>
    ctx.api.POST("/v1/tenants/{tenant_id}/custom-fields", {
      params: { path: { tenant_id: ctx.current.id } },
      body: { label, kind, ...(kind === "choice" ? { options } : {}) },
    }),
  );
  const result = settle(got, ctx.session, ctx.locale, () => null);
  if (result.ok) refresh();
  return result;
}

/** Renames a field, and for a choice field replaces its options. */
export async function updateField(locale: string, fieldId: string, values: { label: string; options?: string[] }): Promise<ActionResult> {
  if (!id.safeParse(fieldId).success) return badInput;
  const label = String(values?.label ?? "").trim();
  const labelProblem = checkLabel(label);
  const options = values.options?.map((o) => String(o).trim()).filter(Boolean);
  const optionsProblem = options ? checkOptions(options) : undefined;
  if (labelProblem || optionsProblem) return { ok: false, error: "validation_failed", fields: fieldProblems({ label: labelProblem, options: optionsProblem }) };
  const ctx = await manager(locale, "field.manage");
  if (!ctx) return badInput;
  if (ctx === "denied") return denied;
  const got = await callApi(() =>
    ctx.api.PATCH("/v1/tenants/{tenant_id}/custom-fields/{field_id}", {
      params: { path: { tenant_id: ctx.current.id, field_id: fieldId } },
      body: { label, ...(options ? { options } : {}) },
    }),
  );
  const result = settle(got, ctx.session, ctx.locale, () => null);
  if (result.ok) refresh();
  return result;
}

export async function deleteField(locale: string, fieldId: string): Promise<ActionResult> {
  if (!id.safeParse(fieldId).success) return badInput;
  const ctx = await manager(locale, "field.manage");
  if (!ctx) return badInput;
  if (ctx === "denied") return denied;
  const got = await callApi(() =>
    ctx.api.DELETE("/v1/tenants/{tenant_id}/custom-fields/{field_id}", { params: { path: { tenant_id: ctx.current.id, field_id: fieldId } } }),
  );
  const result = settle(got, ctx.session, ctx.locale, () => null);
  if (result.ok) refresh();
  return result;
}

/** Renames a tag on everyone who has it. */
export async function renameTag(locale: string, tagId: string, name: string): Promise<ActionResult> {
  const n = cleanName(String(name ?? ""), MAX_TAG);
  if (!id.safeParse(tagId).success) return badInput;
  if (!n) return { ok: false, error: "validation_failed", fields: { name: "invalid" } };
  const ctx = await manager(locale, "tag.manage");
  if (!ctx) return badInput;
  if (ctx === "denied") return denied;
  const got = await callApi(() =>
    ctx.api.PATCH("/v1/tenants/{tenant_id}/tags/{tag_id}", { params: { path: { tenant_id: ctx.current.id, tag_id: tagId } }, body: { name: n } }),
  );
  const result = settle(got, ctx.session, ctx.locale, () => null);
  if (result.ok) refresh();
  return result;
}

/** Deletes a tag, taking it off everyone who has it. */
export async function deleteTag(locale: string, tagId: string): Promise<ActionResult> {
  if (!id.safeParse(tagId).success) return badInput;
  const ctx = await manager(locale, "tag.manage");
  if (!ctx) return badInput;
  if (ctx === "denied") return denied;
  const got = await callApi(() =>
    ctx.api.DELETE("/v1/tenants/{tenant_id}/tags/{tag_id}", { params: { path: { tenant_id: ctx.current.id, tag_id: tagId } } }),
  );
  const result = settle(got, ctx.session, ctx.locale, () => null);
  if (result.ok) refresh();
  return result;
}

/** The API's field problem codes for a form's problems: anything wrong is "invalid", a missing value "required". */
function fieldProblems(p: { label?: string; options?: string }): Record<string, "required" | "invalid"> {
  const out: Record<string, "required" | "invalid"> = {};
  if (p.label) out.label = p.label === "required" ? "required" : "invalid";
  if (p.options) out.options = p.options === "required" ? "required" : "invalid";
  return out;
}
