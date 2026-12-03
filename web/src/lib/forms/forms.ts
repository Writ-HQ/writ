import type { components } from "../api/schema.gen";

// Signup forms as the team's screens show and edit them (decision 0023).
// Pure, so the list, the form's page and the editor share it, and tests
// can check it.

type S = components["schemas"];
export type SignupForm = S["SignupForm"];
export type SignupFormStatus = S["SignupFormStatus"];
export type CreateSignupFormBody = S["CreateSignupFormRequest"];
export type UpdateSignupFormBody = S["UpdateSignupFormRequest"];

export const statuses: readonly SignupFormStatus[] = ["open", "closed"];

/** The API's limits (openapi.yaml, SignupFormContent and CreateSignupFormRequest). */
export const MAX_NAME = 200;
export const MAX_TITLE = 200;
export const MAX_INTRO = 2000;
export const MAX_TAGS = 20;

/** What the editor holds: one field per input. */
export type FormValues = {
  name: string;
  title_en: string;
  intro_en: string;
  title_fr: string;
  intro_fr: string;
  ask_phone: boolean;
  tag_ids: string[];
  status: SignupFormStatus;
};

/**
 * A new form's starting values. An open form needs the workspace's email
 * settings (409 mail_settings_required), so without them a new form starts
 * closed.
 */
export function emptyForm(mailReady: boolean): FormValues {
  return { name: "", title_en: "", intro_en: "", title_fr: "", intro_fr: "", ask_phone: false, tag_ids: [], status: mailReady ? "open" : "closed" };
}

export function formToValues(f: SignupForm): FormValues {
  return {
    name: f.name,
    title_en: f.en.title,
    intro_en: f.en.intro ?? "",
    title_fr: f.fr.title,
    intro_fr: f.fr.intro ?? "",
    ask_phone: f.ask_phone,
    tag_ids: [...f.tag_ids],
    status: f.status,
  };
}

const content = (title: string, intro: string) => ({ title: title.trim(), intro: intro.trim() });

export function createBody(v: FormValues): CreateSignupFormBody {
  return {
    name: v.name.trim(),
    en: content(v.title_en, v.intro_en),
    fr: content(v.title_fr, v.intro_fr),
    ask_phone: v.ask_phone,
    tag_ids: [...new Set(v.tag_ids)],
    status: v.status,
  };
}

const sameSet = (a: string[], b: string[]) => {
  const x = new Set(a);
  const y = new Set(b);
  return x.size === y.size && [...x].every((id) => y.has(id));
};

/** Only what changed. A language's text is sent whole (title and intro) when either changed. */
export function updateBody(v: FormValues, before: FormValues): UpdateSignupFormBody {
  const body: UpdateSignupFormBody = {};
  if (v.name.trim() !== before.name.trim()) body.name = v.name.trim();
  if (v.title_en.trim() !== before.title_en.trim() || v.intro_en.trim() !== before.intro_en.trim()) body.en = content(v.title_en, v.intro_en);
  if (v.title_fr.trim() !== before.title_fr.trim() || v.intro_fr.trim() !== before.intro_fr.trim()) body.fr = content(v.title_fr, v.intro_fr);
  if (v.ask_phone !== before.ask_phone) body.ask_phone = v.ask_phone;
  if (!sameSet(v.tag_ids, before.tag_ids)) body.tag_ids = [...new Set(v.tag_ids)];
  if (v.status !== before.status) body.status = v.status;
  return body;
}

/** A form's public page: /{locale}/forms/{key} on this web app. */
export function formLink(origin: string, locale: string, key: string): string {
  return `${origin.replace(/\/+$/, "")}/${locale}/forms/${encodeURIComponent(key)}`;
}

/** The form's title in the reader's language, falling back to the other. */
export function formTitle(f: Pick<SignupForm, "en" | "fr">, locale: string): string {
  return (locale === "fr" ? f.fr.title || f.en.title : f.en.title || f.fr.title) ?? "";
}

/** Tag names for a form's tag ids, in the order given; ids of tags since deleted are left out. */
export function tagNames(ids: readonly string[], tags: readonly { id: string; name: string }[]): string[] {
  const byId = new Map(tags.map((t) => [t.id, t.name]));
  return ids.flatMap((id) => {
    const name = byId.get(id);
    return name ? [name] : [];
  });
}

/** The list's cursor from its URL, if it looks like one. */
export function cursorFrom(after: string | string[] | undefined): string | undefined {
  return typeof after === "string" && after && after.length <= 500 ? after : undefined;
}
