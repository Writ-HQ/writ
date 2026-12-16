"use client";

import { useFormatter, useLocale, useTranslations } from "next-intl";
import { useState } from "react";

import { Button } from "@/components/app/button";
import { Field, Select } from "@/components/app/field";
import { Card } from "@/components/dashboard/kit";
import type { ActionResult } from "@/lib/actions/result";
import { useAction } from "@/lib/actions/use-action";
import { cn } from "@/lib/cn";
import type { Export } from "@/lib/exports/exports";
import type { SavedList } from "@/lib/people/people";

/** Asking for an export, and the recent ones with their files. */
export function Exports({
  lists,
  exports,
  myUserId,
  problem,
  create,
}: {
  lists: SavedList[];
  /** Null when they could not be loaded. */
  exports: Export[] | null;
  myUserId: string | null;
  /** Why the last download did not happen, if it did not. */
  problem: "gone" | "unavailable" | null;
  create: (locale: string, values: unknown) => Promise<ActionResult>;
}) {
  const t = useTranslations("App.exports");
  const format = useFormatter();
  const locale = useLocale();
  const { run, pending } = useAction(create);
  const [listId, setListId] = useState("");
  const [language, setLanguage] = useState<"en" | "fr">(locale === "fr" ? "fr" : "en");
  const listName = (id: string | null) => (id ? (lists.find((l) => l.id === id)?.name ?? t("deletedList")) : t("everyone"));

  return (
    <div className="mt-6 grid gap-5 lg:grid-cols-[minmax(0,1fr)_minmax(0,1.3fr)]">
      <Card title={t("newTitle")} hint={t("newHint")}>
        <form
          className="flex flex-col gap-4"
          onSubmit={(e) => {
            e.preventDefault();
            void run([locale, { listId: listId || null, language }], t("requested"));
          }}
        >
          <Field label={t("who")}>
            {(ids) => (
              <Select {...ids} value={listId} onChange={(e) => setListId(e.target.value)}>
                <option value="">{t("everyone")}</option>
                {lists.map((l) => (
                  <option key={l.id} value={l.id}>
                    {l.name}
                  </option>
                ))}
              </Select>
            )}
          </Field>
          <Field label={t("language")} hint={t("languageHint")}>
            {(ids) => (
              <Select {...ids} value={language} onChange={(e) => setLanguage(e.target.value as "en" | "fr")}>
                <option value="en">{t("english")}</option>
                <option value="fr">{t("french")}</option>
              </Select>
            )}
          </Field>
          <div>
            <Button type="submit" variant="primary" pending={pending}>
              {t("create")}
            </Button>
          </div>
        </form>
      </Card>

      <Card title={t("recentTitle")} hint={t("recentHint")}>
        {problem && (
          <p role="alert" className="mb-3 text-[14.5px] text-bad">
            {t(`problems.${problem}`)}
          </p>
        )}
        {exports === null ? (
          <p className="text-[15px] text-muted">{t("loadError")}</p>
        ) : exports.length === 0 ? (
          <p className="text-[15px] text-muted">{t("empty")}</p>
        ) : (
          <ul className="flex flex-col divide-y divide-line text-[15px]">
            {exports.map((e) => {
              const mine = e.created_by === myUserId;
              return (
                <li key={e.id} className="flex flex-wrap items-center gap-x-3 gap-y-1 py-2.5 first:pt-0 last:pb-0">
                  <span className="min-w-0 flex-1">
                    <span className="block font-medium">
                      {listName(e.list_id)} · {e.language === "fr" ? t("french") : t("english")}
                    </span>
                    <span className="block text-[14px] text-muted">
                      {format.dateTime(new Date(e.created_at), { dateStyle: "medium", timeStyle: "short" })}
                      {e.status === "ready" && e.people_count !== null && ` · ${t("people", { count: e.people_count })}`}
                      {e.status === "ready" && e.expires_at && ` · ${t("until", { time: format.dateTime(new Date(e.expires_at), { dateStyle: "medium", timeStyle: "short" }) })}`}
                      {e.status === "failed" && ` · ${t(`failures.${e.failure ?? "error"}`)}`}
                      {!mine && ` · ${t("someoneElse")}`}
                    </span>
                  </span>
                  {e.status === "ready" && mine ? (
                    // A plain link: the route sends the file as a download.
                    <a href={`/${locale}/app/contacts/export/${e.id}/file`} className="press rounded-lg bg-ink px-3 py-1.5 text-[14.5px] font-medium text-white hover:bg-ink-soft">
                      {t("download")}
                    </a>
                  ) : (
                    <span className={cn("text-[13.5px]", e.status === "failed" ? "text-bad" : "text-muted")}>{t(`status.${e.status}`)}</span>
                  )}
                </li>
              );
            })}
          </ul>
        )}
      </Card>
    </div>
  );
}
