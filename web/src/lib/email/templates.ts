import type { components } from "../api/schema.gen";
import { langs, versionOf, type MailingContent, type VersionFields } from "./email";

// Mail templates as the web app shows and edits them (decision 0050): a
// name and the English and French text a new mailing can start from.
// Pure, so the pages and tests share it.

export type MailTemplate = components["schemas"]["MailTemplate"];

/** At most this many per workspace; the API refuses one more (409). */
export const TEMPLATES_MAX = 100;

export type TemplateFormValues = VersionFields & { name: string };

export const emptyTemplate: TemplateFormValues = { name: "", en_subject: "", en_body: "", fr_subject: "", fr_body: "" };

export function templateToForm(t: MailTemplate): TemplateFormValues {
  return {
    name: t.name,
    en_subject: t.en?.subject ?? "",
    en_body: t.en?.body ?? "",
    fr_subject: t.fr?.subject ?? "",
    fr_body: t.fr?.body ?? "",
  };
}

/** Whether the form has at least one language written: a template needs one. */
export function hasVersion(v: VersionFields): boolean {
  return langs.some((l) => versionOf(v, l) !== null);
}

export type TemplateCreateBody = { name: string; en?: MailingContent; fr?: MailingContent };
export type TemplateUpdateBody = Partial<TemplateCreateBody> & { clear?: ("en" | "fr")[] };

/** A new template's body: what was typed, leaving out the empty language. */
export function templateCreateBody(v: TemplateFormValues): TemplateCreateBody {
  const body: TemplateCreateBody = { name: v.name.trim() };
  for (const l of langs) {
    const c = versionOf(v, l);
    if (c) body[l] = c;
  }
  return body;
}

/** An edit's body: only what changed, with an emptied language in `clear`. */
export function templateUpdateBody(v: TemplateFormValues, before: TemplateFormValues): TemplateUpdateBody {
  const body: TemplateUpdateBody = {};
  const clear: ("en" | "fr")[] = [];
  if (v.name.trim() !== before.name.trim()) body.name = v.name.trim();
  for (const l of langs) {
    const now = versionOf(v, l);
    const was = versionOf(before, l);
    if (now?.subject === was?.subject && now?.body === was?.body) continue;
    if (now) body[l] = now;
    else clear.push(l);
  }
  if (clear.length) body.clear = clear;
  return body;
}
