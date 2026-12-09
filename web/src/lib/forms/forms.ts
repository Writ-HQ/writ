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
export const MAX_INTRO = 8000;
export const MAX_THANKS = 1000;
export const MAX_ALT = 300;
export const MAX_TAGS = 20;

/** What the editor holds: one field per input. */
export type FormValues = {
  name: string;
  title_en: string;
  intro_en: string;
  thanks_en: string;
  picture_alt_en: string;
  title_fr: string;
  intro_fr: string;
  thanks_fr: string;
  picture_alt_fr: string;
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
  return {
    name: "",
    title_en: "",
    intro_en: "",
    thanks_en: "",
    picture_alt_en: "",
    title_fr: "",
    intro_fr: "",
    thanks_fr: "",
    picture_alt_fr: "",
    ask_phone: false,
    tag_ids: [],
    status: mailReady ? "open" : "closed",
  };
}

export function formToValues(f: SignupForm): FormValues {
  return {
    name: f.name,
    title_en: f.en.title,
    intro_en: f.en.intro ?? "",
    thanks_en: f.en.thanks ?? "",
    picture_alt_en: f.en.picture_alt ?? "",
    title_fr: f.fr.title,
    intro_fr: f.fr.intro ?? "",
    thanks_fr: f.fr.thanks ?? "",
    picture_alt_fr: f.fr.picture_alt ?? "",
    ask_phone: f.ask_phone,
    tag_ids: [...f.tag_ids],
    status: f.status,
  };
}

type Lang = "en" | "fr";
const textFields = ["title", "intro", "thanks", "picture_alt"] as const;

/** One language's text, as the API takes it: always whole. */
const content = (v: FormValues, lang: Lang) => ({
  title: v[`title_${lang}`].trim(),
  intro: v[`intro_${lang}`].trim(),
  thanks: v[`thanks_${lang}`].trim(),
  picture_alt: v[`picture_alt_${lang}`].trim(),
});

const langChanged = (v: FormValues, before: FormValues, lang: Lang) =>
  textFields.some((f) => v[`${f}_${lang}`].trim() !== before[`${f}_${lang}`].trim());

export function createBody(v: FormValues): CreateSignupFormBody {
  return {
    name: v.name.trim(),
    en: content(v, "en"),
    fr: content(v, "fr"),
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

/** Only what changed. A language's text is sent whole when any of it changed. */
export function updateBody(v: FormValues, before: FormValues): UpdateSignupFormBody {
  const body: UpdateSignupFormBody = {};
  if (v.name.trim() !== before.name.trim()) body.name = v.name.trim();
  if (langChanged(v, before, "en")) body.en = content(v, "en");
  if (langChanged(v, before, "fr")) body.fr = content(v, "fr");
  if (v.ask_phone !== before.ask_phone) body.ask_phone = v.ask_phone;
  if (!sameSet(v.tag_ids, before.tag_ids)) body.tag_ids = [...new Set(v.tag_ids)];
  if (v.status !== before.status) body.status = v.status;
  return body;
}

/** A form's public page: /{locale}/forms/{key} on this web app. */
export function formLink(origin: string, locale: string, key: string): string {
  return `${origin.replace(/\/+$/, "")}/${locale}/forms/${encodeURIComponent(key)}`;
}

/** A form's page made to sit inside another website: /{locale}/forms/{key}/embed. */
export function embedLink(origin: string, locale: string, key: string): string {
  return `${formLink(origin, locale, key)}/embed`;
}

/**
 * What a team pastes into its own website to show the form there: a frame
 * of the embed page, with a title for screen readers. The title is the
 * form's, escaped for an HTML attribute.
 */
export function embedSnippet(origin: string, locale: string, key: string, title: string): string {
  const attr = title.replace(/&/g, "&amp;").replace(/"/g, "&quot;").replace(/</g, "&lt;").replace(/>/g, "&gt;");
  return `<iframe src="${embedLink(origin, locale, key)}" title="${attr}" width="100%" height="760" style="border:0;max-width:560px" loading="lazy"></iframe>`;
}

/**
 * Where a browser gets an open form's picture: the API's public endpoint.
 * `v` is the picture's id, so a new picture is a new address.
 */
export function pictureLink(apiUrl: string, key: string, pictureId: string): string {
  const q = new URLSearchParams({ key, v: pictureId });
  return `${apiUrl.replace(/\/+$/, "")}/v1/signup-form/picture?${q}`;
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
