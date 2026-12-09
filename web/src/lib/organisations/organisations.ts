import type { components } from "../api/schema.gen";

// Organisations, people's links to them, and relationships between people
// (decision 0049). The API checks everything again; these limits only let
// the forms say so first.

export type Organisation = components["schemas"]["Organisation"];
export type PersonOrganisation = components["schemas"]["PersonOrganisation"];
export type Relationship = components["schemas"]["Relationship"];
export type RelationshipRole = components["schemas"]["RelationshipRole"];

export const MAX_ORG_NAME = 200;
export const MAX_ORG_NOTES = 2000;
export const MAX_WEBSITE = 300;
export const MAX_ROLE = 100;

/** What the other person can be to this one, in the order the form offers. organisations.test.ts checks this is the API's list. */
export const relationshipRoles = ["partner", "parent", "child", "sibling", "relative", "caregiver", "cared_for", "friend", "colleague"] as const satisfies readonly RelationshipRole[];

export type OrganisationFormValues = { name: string; email: string; phone: string; website: string; notes: string };

export const emptyOrganisation: OrganisationFormValues = { name: "", email: "", phone: "", website: "", notes: "" };

export function toFormValues(o: Organisation): OrganisationFormValues {
  return { name: o.name, email: o.email ?? "", phone: o.phone ?? "", website: o.website ?? "", notes: o.notes };
}

/** A website as a link to show: only http and https, which is all the API keeps. */
export function websiteHref(website: string | null): string | null {
  if (!website) return null;
  try {
    const u = new URL(website);
    return u.protocol === "http:" || u.protocol === "https:" ? u.toString() : null;
  } catch {
    return null;
  }
}
