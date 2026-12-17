"use client";

import { useLocale, useTranslations } from "next-intl";
import { useState } from "react";

import { Button, Spinner, buttonStyles } from "@/components/app/button";
import { ConfirmButton } from "@/components/app/dialog";
import { Select } from "@/components/app/field";
import { Card } from "@/components/dashboard/kit";
import { Link } from "@/i18n/navigation";
import type { ActionResult } from "@/lib/actions/result";
import { useAction } from "@/lib/actions/use-action";
import { cn } from "@/lib/cn";
import {
  initialChoices,
  mailchimpCounts,
  mailchimpKinds,
  targets,
  toMapping,
  type Choice,
  type Import,
  type ImportTarget,
  type MappingProblem,
} from "@/lib/imports/mapping";
import { consentChannels, displayPhone, type CustomField, type Tag } from "@/lib/people/people";

type Step = (locale: string, importId: string) => Promise<ActionResult>;
type Check = (locale: string, importId: string, input: unknown) => Promise<ActionResult>;

/** The import's current step, from its status. */
export function ImportSteps({ imp, fields, tags, check, commit, undo }: { imp: Import; fields: CustomField[]; tags: Tag[]; check: Check; commit: Step; undo: Step }) {
  const t = useTranslations("App.imports");
  const [matching, setMatching] = useState(false);

  if (imp.status === "uploaded" || (imp.status === "checked" && matching)) {
    return <MatchColumns imp={imp} fields={fields} tags={tags} check={check} onChecked={() => setMatching(false)} />;
  }
  if (imp.status === "checked") return <Review imp={imp} commit={commit} onRematch={() => setMatching(true)} />;
  if (imp.status === "committing") {
    return (
      <Card className="mt-6">
        <p role="status" className="flex items-center gap-2 text-[15.5px]">
          <Spinner /> {t("committing", { count: imp.check?.ok ?? imp.row_count })}
        </p>
      </Card>
    );
  }
  if (imp.status === "committed") return <Done imp={imp} undo={undo} />;
  const ended = imp.status as "undone" | "failed" | "expired";
  return (
    <Card className="mt-6">
      <p className="text-[15.5px] font-semibold">{t(`ended.${ended}.title`)}</p>
      <p className="mt-1 text-[15px] text-muted">{ended === "undone" ? t("ended.undone.body", { count: imp.undone_count ?? 0 }) : t(`ended.${ended}.body`)}</p>
      <Link href="/app/contacts/import" className={cn(buttonStyles({ size: "sm" }), "mt-4 self-start")}>
        {t("startAgain")}
      </Link>
    </Card>
  );
}

function MatchColumns({ imp, fields, tags, check, onChecked }: { imp: Import; fields: CustomField[]; tags: Tag[]; check: Check; onChecked: () => void }) {
  const t = useTranslations("App.imports");
  const tc = useTranslations("App.consent");
  const locale = useLocale();
  const { run, pending } = useAction(check);
  const [choices, setChoices] = useState<Choice[]>(() => initialChoices(imp.columns, imp.mapping));
  const [tagIds, setTagIds] = useState<string[]>(imp.options?.tag_ids ?? []);
  const [consent, setConsent] = useState<string>(imp.options?.consent ? `${imp.options.consent.channel}:${imp.options.consent.status}` : "");
  const [onDuplicate, setOnDuplicate] = useState<"skip" | "create">(imp.options?.on_duplicate ?? "skip");
  const [problems, setProblems] = useState<MappingProblem[]>([]);
  const mailchimp = imp.source === "mailchimp";

  const submit = async () => {
    const m = toMapping(imp.columns, choices);
    if (!m.ok) return setProblems(m.problems);
    setProblems([]);
    const [channel, status] = consent.split(":");
    const options = {
      ...(tagIds.length ? { tag_ids: tagIds } : {}),
      ...(channel && status && !mailchimp ? { consent: { channel, status } } : {}),
      on_duplicate: onDuplicate,
    };
    const result = await run([locale, imp.id, { mapping: m.mapping, options }]);
    if (result.ok) onChecked();
  };
  const twice = new Set(problems.flatMap((p) => (p.kind === "twice" ? p.columns : [])));

  return (
    <div className="mt-6 flex flex-col gap-5">
      {imp.mailchimp && <MailchimpFiles files={imp.mailchimp} />}
      <Card title={t("matchTitle")} hint={t("matchHint")}>
        <table className="w-full text-left text-[15px]">
          <thead>
            <tr className="border-b border-line text-[13.5px] text-muted">
              <th scope="col" className="py-2 pr-4 font-medium">
                {t("column")}
              </th>
              <th scope="col" className="py-2 font-medium">
                {t("holds")}
              </th>
            </tr>
          </thead>
          <tbody>
            {imp.columns.map((c, i) => (
              <tr key={c.index} className="border-b border-line last:border-0">
                <td className="py-2 pr-4 font-medium">{c.name || t("noHeader", { n: c.index + 1 })}</td>
                <td className="py-2">
                  <Select
                    aria-label={t("holdsFor", { column: c.name || String(c.index + 1) })}
                    aria-invalid={twice.has(c.index) || undefined}
                    value={choices[i]}
                    onChange={(e) => setChoices((all) => all.map((v, j) => (j === i ? e.target.value : v)))}
                    className="max-w-xs"
                  >
                    {targets
                      .filter((tg) => tg !== "field")
                      .map((tg) => (
                        <option key={tg} value={tg}>
                          {t(`targets.${tg}`)}
                        </option>
                      ))}
                    {fields.length > 0 && (
                      <optgroup label={t("customFields")}>
                        {fields.map((f) => (
                          <option key={f.id} value={`field:${f.id}`}>
                            {f.label}
                          </option>
                        ))}
                      </optgroup>
                    )}
                  </Select>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
        {problems.length > 0 && (
          <ul role="alert" className="mt-3 flex flex-col gap-1 text-[14.5px] text-bad">
            {problems.map((p, i) => (
              <li key={i}>
                {p.kind === "nothing"
                  ? t("needSomething")
                  : p.kind === "addressBoth"
                    ? t("addressBoth")
                    : t("usedTwice", { columns: p.columns.map((c) => imp.columns.find((col) => col.index === c)?.name || String(c + 1)).join(", ") })}
              </li>
            ))}
          </ul>
        )}
      </Card>

      <Card title={t("optionsTitle")}>
        <div className="flex flex-col gap-5 text-[15px]">
          {tags.length > 0 && (
            <fieldset>
              <legend className="text-[14.5px] font-medium text-ink/80">{t("tagEveryone")}</legend>
              <div className="mt-2 flex flex-wrap gap-2">
                {tags.map((tag) => {
                  const on = tagIds.includes(tag.id);
                  return (
                    <label
                      key={tag.id}
                      className={`flex cursor-pointer items-center rounded-full px-3 py-1 text-[14.5px] ring-1 has-focus-visible:ring-2 has-focus-visible:ring-accent/40 ${on ? "bg-accent-soft text-accent-deep ring-accent-bright" : "bg-white text-ink/70 ring-line hover:bg-panel"}`}
                    >
                      <input
                        type="checkbox"
                        className="sr-only"
                        checked={on}
                        onChange={() => setTagIds((all) => (on ? all.filter((x) => x !== tag.id) : [...all, tag.id]))}
                      />
                      {tag.name}
                    </label>
                  );
                })}
              </div>
            </fieldset>
          )}
          {mailchimp ? (
            <p>
              <span className="block text-[14.5px] font-medium text-ink/80">{t("consent")}</span>
              <span className="text-[14px] text-muted">{t("mailchimp.consentFromFile")}</span>
            </p>
          ) : (
            <label className="flex flex-col gap-1.5">
              <span className="text-[14.5px] font-medium text-ink/80">{t("consent")}</span>
              <Select value={consent} onChange={(e) => setConsent(e.target.value)} className="max-w-sm">
                <option value="">{t("consentNone")}</option>
                {consentChannels.map((c) => (
                  <option key={c} value={`${c}:opted_in`}>
                    {t("consentYes", { channel: tc(`channels.${c}`) })}
                  </option>
                ))}
              </Select>
              <span className="text-[14px] text-muted">{t("consentHint")}</span>
            </label>
          )}
          <fieldset>
            <legend className="text-[14.5px] font-medium text-ink/80">{t("duplicates")}</legend>
            <div className="mt-2 flex flex-col gap-1.5">
              {(["skip", "create"] as const).map((v) => (
                <label key={v} className="flex items-center gap-2">
                  <input type="radio" name="on_duplicate" value={v} checked={onDuplicate === v} onChange={() => setOnDuplicate(v)} className="accent-ink" />
                  {t(`onDuplicate.${v}`)}
                </label>
              ))}
            </div>
          </fieldset>
        </div>
      </Card>

      <div className="flex justify-end">
        <Button variant="primary" pending={pending} onClick={() => void submit()}>
          {t("checkFile")}
        </Button>
      </div>
    </div>
  );
}

function Review({ imp, commit, onRematch }: { imp: Import; commit: Step; onRematch: () => void }) {
  const t = useTranslations("App.imports");
  const tl = useTranslations("App.languages");
  const locale = useLocale();
  const { run } = useAction(commit);
  const c = imp.check!;
  const shown = c.problems.slice(0, 50);
  return (
    <div className="mt-6 flex flex-col gap-5">
      <Card title={t("reviewTitle")}>
        <dl className="grid grid-cols-3 gap-3 text-center">
          {(
            [
              ["ok", c.ok, "text-ink"],
              ["duplicates", c.duplicates, "text-warning"],
              ["errors", c.errors, "text-bad"],
            ] as const
          ).map(([k, n, tone]) => (
            <div key={k} className="rounded-xl bg-panel px-3 py-3">
              <dt className="text-[13.5px] text-muted">{t(`counts.${k}`)}</dt>
              <dd className={cn("text-[22px] font-semibold tabular-nums", n > 0 && tone)}>{n}</dd>
            </div>
          ))}
        </dl>
        <p className="mt-3 text-[14.5px] text-muted">
          {imp.options?.on_duplicate === "create" ? t("duplicatesCreated", { count: c.duplicates }) : t("duplicatesSkipped", { count: c.duplicates })}
        </p>
        {c.erased > 0 && <p className="mt-1 text-[14.5px] text-muted">{t("erasedSkipped", { count: c.erased })}</p>}
        {c.new_tags.length > 0 && <p className="mt-1 text-[14.5px] text-muted">{t("newTags", { count: c.new_tags.length, tags: c.new_tags.join(", ") })}</p>}
        {c.addresses_unread > 0 && <p className="mt-1 text-[14.5px] text-muted">{t("addressesUnread", { count: c.addresses_unread })}</p>}
      </Card>

      {c.mailchimp && (
        <Card title={t("mailchimp.reviewTitle")}>
          <dl className="flex flex-col divide-y divide-line text-[15px]">
            {mailchimpCounts.map((k) => (
              <div key={k} className="flex items-center justify-between gap-3 py-2 first:pt-0 last:pb-0">
                <dt>{t(`mailchimp.counts.${k}`)}</dt>
                <dd className="font-semibold tabular-nums">{c.mailchimp![k]}</dd>
              </div>
            ))}
          </dl>
          {c.mailchimp.known_opted_out > 0 && <p className="mt-3 text-[14.5px] text-muted">{t("mailchimp.knownOptedOut", { count: c.mailchimp.known_opted_out })}</p>}
          {c.mailchimp.known_suppressed > 0 && <p className="mt-1 text-[14.5px] text-muted">{t("mailchimp.knownSuppressed", { count: c.mailchimp.known_suppressed })}</p>}
        </Card>
      )}

      {c.preview.length > 0 && (
        <Card title={t("previewTitle")} hint={t("previewHint")}>
          <div className="overflow-x-auto">
            <table className="w-full text-left text-[14.5px]">
              <thead>
                <tr className="border-b border-line text-[13.5px] text-muted">
                  {(["row", "name", "email", "phone", "language", "city"] as const).map((h) => (
                    <th key={h} scope="col" className="py-2 pr-4 font-medium whitespace-nowrap">
                      {t(`previewColumns.${h}`)}
                    </th>
                  ))}
                </tr>
              </thead>
              <tbody>
                {c.preview.map((r) => (
                  <tr key={r.row} className="border-b border-line last:border-0">
                    <td className="py-2 pr-4 text-muted tabular-nums">{r.row}</td>
                    <td className="py-2 pr-4">{[r.first_name, r.last_name].filter(Boolean).join(" ")}</td>
                    <td className="py-2 pr-4">{r.emails.join(", ")}</td>
                    <td className="py-2 pr-4 whitespace-nowrap">{r.phones.map(displayPhone).join(", ")}</td>
                    <td className="py-2 pr-4">{tl(r.language)}</td>
                    <td className="py-2 pr-4">{r.city}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </Card>
      )}

      {c.problems.length > 0 && (
        <Card title={t("problemsTitle", { count: c.errors })} hint={t("problemsHint")}>
          <ul className="flex flex-col gap-1.5 text-[14.5px]">
            {shown.map((p, i) => (
              <li key={`${p.row}-${i}`}>
                <span className="font-medium">{t("problemAt", { row: p.row, column: (targets as readonly string[]).includes(p.target) ? t(`targets.${p.target as ImportTarget}`) : p.target })}</span>
                {/* The API's reasons are in English only. */}
                {locale === "en" ? <span className="text-muted"> {p.message}</span> : <span className="text-muted"> {t("problemGeneric")}</span>}
              </li>
            ))}
          </ul>
          {c.problems.length > shown.length && <p className="mt-2 text-[14px] text-muted">{t("moreProblems", { count: c.problems.length - shown.length })}</p>}
        </Card>
      )}

      <div className="flex flex-wrap justify-end gap-2">
        <Button onClick={onRematch}>{t("rematch")}</Button>
        <ConfirmButton
          size="md"
          variant="primary"
          title={t("commitTitle", { count: c.ok - (imp.options?.on_duplicate === "create" ? 0 : c.duplicates) })}
          description={t("commitBody")}
          confirmLabel={t("commit")}
          disabled={c.ok === 0}
          onConfirm={async () => (await run([locale, imp.id])).ok}
        >
          {t("commitCount", { count: c.ok - (imp.options?.on_duplicate === "create" ? 0 : c.duplicates) })}
        </ConfirmButton>
      </div>
    </div>
  );
}

function Done({ imp, undo }: { imp: Import; undo: Step }) {
  const t = useTranslations("App.imports");
  const locale = useLocale();
  const { run } = useAction(undo);
  return (
    <Card className="mt-6">
      <p className="text-[16.5px] font-semibold">{t("doneTitle", { count: imp.created_count ?? 0 })}</p>
      <p className="mt-1 text-[15px] text-muted">{t("doneBody", { skipped: imp.skipped_count ?? 0 })}</p>
      <div className="mt-4 flex flex-wrap gap-2">
        <Link href="/app/contacts" className={buttonStyles({ variant: "primary", size: "sm" })}>
          {t("seePeople")}
        </Link>
        <ConfirmButton
          variant="danger-ghost"
          title={t("undoTitle", { count: imp.created_count ?? 0 })}
          description={imp.source === "mailchimp" ? t("mailchimp.undoBody") : t("undoBody")}
          confirmLabel={t("undo")}
          danger
          onConfirm={async () => (await run([locale, imp.id], t("undone"))).ok}
        >
          {t("undo")}
        </ConfirmButton>
      </div>
    </Card>
  );
}

/** What a Mailchimp upload held (decision 0092), before the columns are matched. */
function MailchimpFiles({ files }: { files: NonNullable<Import["mailchimp"]> }) {
  const t = useTranslations("App.imports");
  return (
    <Card title={t("mailchimp.filesTitle")}>
      <dl className="grid grid-cols-2 gap-3 text-center sm:grid-cols-5">
        {mailchimpKinds
          .filter((k) => k !== "unknown" || files.unknown > 0)
          .map((k) => (
            <div key={k} className="rounded-xl bg-panel px-3 py-3">
              <dt className="text-[13.5px] text-muted">{t(`mailchimp.kinds.${k}`)}</dt>
              <dd className="text-[22px] font-semibold tabular-nums">{files[k]}</dd>
            </div>
          ))}
      </dl>
      {files.unknown > 0 && <p className="mt-3 text-[14.5px] text-warning">{t("mailchimp.unknown", { count: files.unknown })}</p>}
      {files.left_out > 0 && <p className="mt-2 text-[14.5px] text-muted">{t("mailchimp.leftOut", { count: files.left_out })}</p>}
      <p className="mt-2 text-[14.5px] text-muted">{t("mailchimp.ruleLeftOut")}</p>
    </Card>
  );
}
