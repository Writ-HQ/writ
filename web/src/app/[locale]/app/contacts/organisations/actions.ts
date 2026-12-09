"use server";

import { refresh } from "next/cache";
import { z } from "zod";

import { callApi } from "@/lib/api/call";
import { badInput, type ActionResult } from "@/lib/actions/result";
import { settle } from "@/lib/actions/server";
import { MAX_ORG_NAME, MAX_ORG_NOTES, MAX_ROLE, MAX_WEBSITE, relationshipRoles, type Organisation } from "@/lib/organisations/organisations";
import { can, type Permission } from "@/lib/workspace/roles";
import { actionWorkspace } from "@/lib/workspace/server";

// Organisations, people's links to them, and relationships (decision
// 0049). Each checks its input's shape and the role, then lets the API
// decide the rest.

const id = z.uuid();
const role = z.string().trim().max(MAX_ROLE);
const organisation = z
  .object({
    name: z.string().trim().min(1).max(MAX_ORG_NAME),
    email: z.string().trim().max(320),
    phone: z.string().trim().max(40),
    website: z.string().trim().max(MAX_WEBSITE),
    notes: z.string().max(MAX_ORG_NOTES),
  })
  .strict();

const denied = { ok: false, error: "permission_denied" } as const;

async function withRole(locale: string, permission: Permission) {
  const ctx = await actionWorkspace(locale);
  if (!ctx) return null;
  if (!can(ctx.current.role, permission)) return "denied" as const;
  return ctx;
}

export async function createOrganisation(locale: string, input: unknown): Promise<ActionResult<{ id: string }>> {
  const o = organisation.safeParse(input);
  if (!o.success) return badInput;
  const ctx = await withRole(locale, "person.write");
  if (!ctx) return badInput;
  if (ctx === "denied") return denied;
  const got = await callApi(() => ctx.api.POST("/v1/tenants/{tenant_id}/organisations", { params: { path: { tenant_id: ctx.current.id } }, body: o.data }));
  return settle(got, ctx.session, ctx.locale, (org) => ({ id: org.id }));
}

export async function updateOrganisation(locale: string, organisationId: string, input: unknown): Promise<ActionResult<{ id: string }>> {
  const o = organisation.safeParse(input);
  if (!id.safeParse(organisationId).success || !o.success) return badInput;
  const ctx = await withRole(locale, "person.write");
  if (!ctx) return badInput;
  if (ctx === "denied") return denied;
  const got = await callApi(() =>
    ctx.api.PUT("/v1/tenants/{tenant_id}/organisations/{organisation_id}", {
      params: { path: { tenant_id: ctx.current.id, organisation_id: organisationId } },
      body: o.data,
    }),
  );
  return settle(got, ctx.session, ctx.locale, (org) => ({ id: org.id }));
}

/** Deletes an organisation; everyone linked to it is unlinked. */
export async function deleteOrganisation(locale: string, organisationId: string): Promise<ActionResult> {
  if (!id.safeParse(organisationId).success) return badInput;
  const ctx = await withRole(locale, "person.delete");
  if (!ctx) return badInput;
  if (ctx === "denied") return denied;
  const got = await callApi(() =>
    ctx.api.DELETE("/v1/tenants/{tenant_id}/organisations/{organisation_id}", {
      params: { path: { tenant_id: ctx.current.id, organisation_id: organisationId } },
    }),
  );
  return settle(got, ctx.session, ctx.locale, () => null);
}

/** Finds organisations by name. The text goes to the API in a body, never a URL. */
export async function searchOrganisations(locale: string, query: string): Promise<ActionResult<Organisation[]>> {
  const q = z.string().trim().min(1).max(200).safeParse(query);
  if (!q.success) return badInput;
  const ctx = await withRole(locale, "person.read");
  if (!ctx) return badInput;
  if (ctx === "denied") return denied;
  const got = await callApi(() =>
    ctx.api.POST("/v1/tenants/{tenant_id}/organisations/search", { params: { path: { tenant_id: ctx.current.id } }, body: { query: q.data, limit: 50 } }),
  );
  return settle(got, ctx.session, ctx.locale, (list) => list.data);
}

export async function linkOrganisation(locale: string, personId: string, organisationId: string, roleText: string): Promise<ActionResult> {
  const r = role.safeParse(roleText);
  if (!id.safeParse(personId).success || !id.safeParse(organisationId).success || !r.success) return badInput;
  const ctx = await withRole(locale, "person.write");
  if (!ctx) return badInput;
  if (ctx === "denied") return denied;
  const got = await callApi(() =>
    ctx.api.POST("/v1/tenants/{tenant_id}/people/{person_id}/organisations", {
      params: { path: { tenant_id: ctx.current.id, person_id: personId } },
      body: { organisation_id: organisationId, role: r.data },
    }),
  );
  const result = settle(got, ctx.session, ctx.locale, () => null);
  if (result.ok) refresh();
  return result;
}

export async function unlinkOrganisation(locale: string, personId: string, linkId: string): Promise<ActionResult> {
  if (!id.safeParse(personId).success || !id.safeParse(linkId).success) return badInput;
  const ctx = await withRole(locale, "person.write");
  if (!ctx) return badInput;
  if (ctx === "denied") return denied;
  const got = await callApi(() =>
    ctx.api.DELETE("/v1/tenants/{tenant_id}/people/{person_id}/organisations/{link_id}", {
      params: { path: { tenant_id: ctx.current.id, person_id: personId, link_id: linkId } },
    }),
  );
  const result = settle(got, ctx.session, ctx.locale, () => null);
  if (result.ok) refresh();
  return result;
}

export async function addRelationship(locale: string, personId: string, otherId: string, relation: string): Promise<ActionResult> {
  const r = z.enum(relationshipRoles).safeParse(relation);
  if (!id.safeParse(personId).success || !id.safeParse(otherId).success || !r.success) return badInput;
  const ctx = await withRole(locale, "person.write");
  if (!ctx) return badInput;
  if (ctx === "denied") return denied;
  const got = await callApi(() =>
    ctx.api.POST("/v1/tenants/{tenant_id}/people/{person_id}/relationships", {
      params: { path: { tenant_id: ctx.current.id, person_id: personId } },
      body: { person_id: otherId, role: r.data },
    }),
  );
  const result = settle(got, ctx.session, ctx.locale, () => null);
  if (result.ok) refresh();
  return result;
}

export async function removeRelationship(locale: string, personId: string, relationshipId: string): Promise<ActionResult> {
  if (!id.safeParse(personId).success || !id.safeParse(relationshipId).success) return badInput;
  const ctx = await withRole(locale, "person.write");
  if (!ctx) return badInput;
  if (ctx === "denied") return denied;
  const got = await callApi(() =>
    ctx.api.DELETE("/v1/tenants/{tenant_id}/people/{person_id}/relationships/{relationship_id}", {
      params: { path: { tenant_id: ctx.current.id, person_id: personId, relationship_id: relationshipId } },
    }),
  );
  const result = settle(got, ctx.session, ctx.locale, () => null);
  if (result.ok) refresh();
  return result;
}
