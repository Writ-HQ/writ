"use client";

import { useLocale, useTranslations } from "next-intl";
import { useState } from "react";

import { Button } from "@/components/app/button";
import type { ActionResult } from "@/lib/actions/result";
import { useAction } from "@/lib/actions/use-action";
import type { components } from "@/lib/api/schema.gen";

import { SettingsCard } from "./settings-card";

type Agency = components["schemas"]["Agency"];
type Fields = { name: string; email: string; response_days: number };

/**
 * The agencies the office writes to for the people it helps (decision
 * 0098): a name, the address, and the days it usually takes to answer.
 * The case agent writes only to these.
 */
export function AgencySettings({
  headingId,
  agencies,
  create,
  update,
  remove,
}: {
  headingId: string;
  agencies: Agency[];
  create: (locale: string, input: Fields) => Promise<ActionResult>;
  update: (locale: string, id: string, input: Fields) => Promise<ActionResult>;
  remove: (locale: string, id: string) => Promise<ActionResult>;
}) {
  const t = useTranslations("App.settings.agencies");
  const [editing, setEditing] = useState<string | null>(null);
  return (
    <SettingsCard headingId={headingId} title={t("title")} body={t("body")}>
      {agencies.length === 0 ? (
        <p className="text-[15px] text-muted">{t("empty")}</p>
      ) : (
        <ul className="flex flex-col divide-y divide-line">
          {agencies.map((a) =>
            editing === a.id ? (
              <li key={a.id} className="py-3">
                <AgencyForm
                  initial={{ name: a.name, email: a.email, response_days: a.response_days }}
                  submit={(locale, input) => update(locale, a.id, input)}
                  done={() => setEditing(null)}
                  label={t("save")}
                  success={t("saved")}
                />
              </li>
            ) : (
              <AgencyRow key={a.id} agency={a} edit={() => setEditing(a.id)} remove={remove} />
            ),
          )}
        </ul>
      )}
      <div className="mt-4 border-t border-line pt-4">
        <p className="text-[14px] font-medium">{t("add")}</p>
        <AgencyForm initial={{ name: "", email: "", response_days: 15 }} submit={create} label={t("add")} success={t("added")} />
      </div>
    </SettingsCard>
  );
}

function AgencyRow({ agency, edit, remove }: { agency: Agency; edit: () => void; remove: (locale: string, id: string) => Promise<ActionResult> }) {
  const t = useTranslations("App.settings.agencies");
  const locale = useLocale();
  const removing = useAction(remove);
  return (
    <li className="flex flex-wrap items-center justify-between gap-3 py-3">
      <div className="min-w-0">
        <p className="text-[15px] font-medium">{agency.name}</p>
        <p className="text-[14px] text-muted">
          {agency.email} · {t("days", { days: agency.response_days })}
        </p>
      </div>
      <div className="flex gap-2">
        <Button variant="ghost" size="sm" onClick={edit}>
          {t("edit")}
        </Button>
        <Button variant="ghost" size="sm" disabled={removing.pending} onClick={() => void removing.run([locale, agency.id], t("removed"))}>
          {t("remove")}
        </Button>
      </div>
    </li>
  );
}

function AgencyForm({
  initial,
  submit,
  done,
  label,
  success,
}: {
  initial: Fields;
  submit: (locale: string, input: Fields) => Promise<ActionResult>;
  done?: () => void;
  label: string;
  success: string;
}) {
  const t = useTranslations("App.settings.agencies");
  const locale = useLocale();
  const saving = useAction(submit);
  const [fields, setFields] = useState(initial);
  const go = async () => {
    const result = await saving.run([locale, fields], success, { conflict: t("conflict"), validation_failed: t("invalid") });
    if (!result.ok) return;
    if (done) done();
    else setFields({ name: "", email: "", response_days: 15 });
  };
  const input = "rounded-lg border border-line bg-white px-3 py-2 text-[15px]";
  return (
    <div className="mt-2 grid gap-2 sm:grid-cols-[minmax(0,1.2fr)_minmax(0,1.2fr)_7rem_auto] sm:items-end">
      <label className="flex flex-col gap-1 text-[14px]">
        <span className="text-muted">{t("name")}</span>
        <input value={fields.name} maxLength={100} onChange={(e) => setFields({ ...fields, name: e.target.value })} className={input} />
      </label>
      <label className="flex flex-col gap-1 text-[14px]">
        <span className="text-muted">{t("email")}</span>
        <input type="email" value={fields.email} maxLength={254} onChange={(e) => setFields({ ...fields, email: e.target.value })} className={input} />
      </label>
      <label className="flex flex-col gap-1 text-[14px]">
        <span className="text-muted">{t("responseDays")}</span>
        <input
          type="number"
          min={1}
          max={90}
          value={fields.response_days}
          onChange={(e) => setFields({ ...fields, response_days: Number(e.target.value) })}
          className={input}
        />
      </label>
      <div className="flex gap-2">
        {done && (
          <Button variant="ghost" onClick={done}>
            {t("cancel")}
          </Button>
        )}
        <Button variant="secondary" disabled={saving.pending || !fields.name.trim() || !fields.email.trim()} onClick={() => void go()}>
          {label}
        </Button>
      </div>
    </div>
  );
}
