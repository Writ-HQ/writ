import "server-only";

import { getFormatter, getTranslations } from "next-intl/server";

import type { Locale } from "@/i18n/routing";
import { callApi } from "@/lib/api/call";
import { orProblem } from "@/lib/people/server";
import type { InWorkspace } from "@/lib/workspace/server";

import type { Breach, Information } from "./breaches";
import { noticeText, type NoticeWords } from "./notice";

type Ctx = InWorkspace & { locale: Locale };

/** A breach, or "missing" if there is none with that id, or null if it could not be read. */
export async function loadBreach(ctx: Ctx, id: string): Promise<Breach | "missing" | null> {
  const got = await callApi(() => ctx.api.GET("/v1/tenants/{tenant_id}/breaches/{breach_id}", { params: { path: { tenant_id: ctx.current.id, breach_id: id } } }));
  if (!got.ok && got.status === 404) return "missing";
  return orProblem(got, ctx);
}

/** Days written in a language: an ISO day stays the day it names, whatever the zone. */
export async function dayWriter(locale: Locale) {
  const format = await getFormatter({ locale });
  return (iso: string) => format.dateTime(new Date(`${iso}T12:00:00Z`), { dateStyle: "long", timeZone: "UTC" });
}

/** The day or period a breach happened, in a language; null if unknown. */
export async function periodWriter(locale: Locale) {
  const t = await getTranslations({ locale, namespace: "App.breaches.reportPage" });
  const day = await dayWriter(locale);
  return (from: string | null, to: string | null): string | null => {
    if (from && to) return from === to ? day(from) : t("between", { from: day(from), to: day(to) });
    if (from) return t("from", { from: day(from) });
    if (to) return t("until", { to: day(to) });
    return null;
  };
}

/** The notice to the people affected, drafted in both languages. */
export async function drafts(b: Breach, org: string) {
  const one = async (locale: Locale) => {
    const t = await getTranslations({ locale, namespace: "App.breaches.noticeText" });
    const ti = await getTranslations({ locale, namespace: "App.breaches.informations" });
    const words: NoticeWords = {
      t: (key, values) => t(key as Parameters<typeof t>[0], values),
      information: (i: Information) => ti(i),
      day: await dayWriter(locale),
      period: await periodWriter(locale),
    };
    return noticeText(b, org, words);
  };
  return { en: await one("en"), fr: await one("fr") };
}
