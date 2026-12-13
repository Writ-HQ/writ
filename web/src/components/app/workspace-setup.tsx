"use client";

import { useLocale, useTranslations } from "next-intl";
import { useEffect, useRef, useState, type ReactNode } from "react";

import type { ActionResult } from "@/lib/actions/result";
import { useAction } from "@/lib/actions/use-action";
import { MAX_WORKSPACE_NAME } from "@/lib/workspace/create";
import {
  governmentLevels,
  hasLevel,
  choicesFor,
  kindOf,
  MAX_SETUP_INVITES,
  provinces,
  setupInviteRoles,
  setupLocales,
  setupSteps,
  type GovernmentLevel,
  type KindChoice,
  type Province,
  type SetupGoal,
  type SetupInviteRole,
  type SetupLocale,
  type SetupPreview,
  type SetupValues,
  type StarterItem,
} from "@/lib/workspace/setup";

import { Button } from "./button";
import { Field, Input, Select } from "./field";

type PreviewInput = { kind: string; goals: string[]; languages: string[] };
type Invite = { email: string; role: SetupInviteRole };

const itemTypes = ["tag", "case_topic", "signup_form", "mail_template"] as const satisfies readonly StarterItem["type"][];

/**
 * Sets up a new workspace one question at a time (decision 0066): its
 * kind, confirmed on a screen of its own as it never changes; its name
 * and province; its languages; what it wants to do first; and who to
 * invite. Then what the API says the answers make, each starter item
 * with a switch, and Start, which creates it and opens Today. Back on
 * every screen after the first keeps the answers.
 */
export function WorkspaceSetup({
  kinds,
  preview,
  create,
}: {
  /** The kinds the user may create (GET /v1/me's workspace_kinds). */
  kinds: readonly string[];
  preview: (locale: string, values: PreviewInput) => Promise<ActionResult<SetupPreview>>;
  create: (locale: string, values: SetupValues) => Promise<ActionResult>;
}) {
  const t = useTranslations("App.setup");
  const tk = useTranslations("App.newWorkspace");
  const nav = useTranslations("Dashboard.nav");
  const locale = useLocale();
  const [step, setStep] = useState(0);
  const [choice, setChoice] = useState<KindChoice | null>(null);
  const [charity, setCharity] = useState<boolean | null>(null);
  const [level, setLevel] = useState<GovernmentLevel | null>(null);
  const [name, setName] = useState("");
  const [province, setProvince] = useState<Province | "">("");
  const [languages, setLanguages] = useState<ReadonlySet<SetupLocale>>(() => new Set([locale === "fr" ? "fr" : "en"]));
  const [offered, setOffered] = useState<readonly SetupGoal[]>([]);
  const [goals, setGoals] = useState<ReadonlySet<SetupGoal>>(new Set());
  const [summary, setSummary] = useState<SetupPreview | null>(null);
  const [off, setOff] = useState<ReadonlySet<string>>(new Set());
  const [invites, setInvites] = useState<Invite[]>([{ email: "", role: "staff" }]);
  const [nameError, setNameError] = useState(false);
  const loader = useAction(preview);
  const starter = useAction(create);

  const kind = kindOf(choice, charity);
  const langs = setupLocales.filter((l) => languages.has(l));
  const named = invites.filter((i) => i.email.trim() !== "");

  // Each screen's heading takes the focus, so a screen reader starts there.
  const heading = useRef<HTMLHeadingElement>(null);
  const moved = useRef(false);
  useEffect(() => {
    if (moved.current) heading.current?.focus();
    moved.current = true;
  }, [step]);

  const next = () => setStep((s) => Math.min(s + 1, setupSteps.length - 1));
  const back = () => setStep((s) => Math.max(s - 1, 0));

  const loadGoals = async () => {
    if (!kind) return;
    const got = await loader.run([locale, { kind, goals: [], languages: langs }]);
    if (!got.ok) return;
    setOffered(got.data.goals);
    setGoals((prev) => new Set([...prev].filter((g) => got.data.goals.includes(g))));
    next();
  };

  const loadSummary = async () => {
    if (!kind) return;
    const got = await loader.run([locale, { kind, goals: [...goals], languages: langs }]);
    if (!got.ok) return;
    setSummary(got.data);
    next();
  };

  const start = () => {
    if (!kind || !summary) return;
    void starter
      .run([
        locale,
        {
          name,
          kind,
          province,
          governmentLevel: hasLevel(kind) ? level : null,
          languages: langs,
          goals: [...goals],
          items: summary.items.map((i) => i.id).filter((id) => !off.has(id)),
          invites: named.map((i) => ({ email: i.email.trim(), role: i.role })),
        },
      ])
      .then((result) => {
        if (!result.ok && result.fields?.name) {
          setNameError(true);
          setStep(setupSteps.indexOf("details"));
        }
      });
  };

  const current = setupSteps[step] ?? "kind";
  const itemName = (i: StarterItem) => (locale === "fr" ? i.name_fr : i.name_en);

  let body: ReactNode;
  let canGo = true;
  let go: () => void = next;
  switch (current) {
    case "kind":
      canGo = kind !== null && (!hasLevel(kind) || level !== null);
      body = (
        <div className="grid gap-6">
          <Choices
            legend={t("kind.title")}
            hideLegend
            name="kind"
            options={choicesFor(kinds).map((c) => ({ value: c, label: t(`kind.choices.${c}`), hint: t(`kind.hints.${c}`) }))}
            value={choice}
            onChange={(c) => {
              setChoice(c);
              if (c !== "group") setCharity(null);
              if (c !== "office" && c !== "campaign") setLevel(null);
            }}
          />
          {!kinds.includes("campaign") && <p className="text-[14.5px] leading-[1.55] text-muted">{t("kind.campaignsByWrit")}</p>}
          {choice === "group" && (
            <Choices
              legend={t("kind.charityQuestion")}
              name="charity"
              options={[
                { value: "yes", label: t("kind.charityYes") },
                { value: "no", label: t("kind.charityNo") },
              ]}
              value={charity === null ? null : charity ? "yes" : "no"}
              onChange={(v) => setCharity(v === "yes")}
            />
          )}
          {(choice === "office" || choice === "campaign") && (
            <Choices
              legend={t("kind.levelQuestion")}
              name="level"
              options={governmentLevels.map((l) => ({ value: l, label: t(`kind.levels.${l}`) }))}
              value={level}
              onChange={setLevel}
            />
          )}
        </div>
      );
      break;
    case "confirm":
      body = kind && (
        <div className="grid gap-3 text-[15.5px]">
          <p className="rounded-xl bg-panel px-4 py-3 text-[16.5px] font-medium">
            {tk(`kinds.${kind}`)}
            {hasLevel(kind) && level && <span className="font-normal text-muted"> · {t(`kind.levels.${level}`)}</span>}
          </p>
          <p className="text-muted">{t("confirm.fixed")}</p>
          {kind === "office" && <p className="text-muted">{t("confirm.officeApart")}</p>}
        </div>
      );
      break;
    case "details":
      canGo = name.trim() !== "" && [...name.trim()].length <= MAX_WORKSPACE_NAME && province !== "";
      body = <Details name={name} setName={(n) => (setName(n), setNameError(false))} nameError={nameError} province={province} setProvince={setProvince} />;
      break;
    case "languages":
      canGo = langs.length > 0;
      go = () => void loadGoals();
      body = (
        <Checks
          legend={t("languages.title")}
          options={setupLocales.map((l) => ({ value: l, label: t(`languages.${l}`) }))}
          chosen={languages}
          onChange={setLanguages}
        />
      );
      break;
    case "goals":
      canGo = goals.size > 0;
      go = () => void loadSummary();
      body = (
        <Checks
          legend={t("goals.title")}
          options={offered.map((g) => ({ value: g, label: t(`goals.names.${g}`), hint: t(`goals.hints.${g}`) }))}
          chosen={goals}
          onChange={setGoals}
        />
      );
      break;
    case "team":
      canGo = named.every((i) => /^[^\s@]+@[^\s@]+$/.test(i.email.trim()));
      body = <Team invites={invites} setInvites={setInvites} />;
      break;
    case "summary":
      go = start;
      body = summary && (
        <div className="grid gap-6">
          <div>
            <h3 className="text-[14.5px] font-medium text-ink/80">{t("summary.workspace")}</h3>
            <p className="mt-1 text-[15.5px]">
              {name.trim()} · {kind && tk(`kinds.${kind}`)} · {province && <ProvinceName code={province} />}
            </p>
          </div>
          <div>
            <h3 className="text-[14.5px] font-medium text-ink/80">{t("summary.sections")}</h3>
            <p className="mt-1 text-[15.5px]">{summary.sections.map((s) => nav(s)).join(", ")}</p>
            <p className="mt-1 text-[14px] text-muted">{t("summary.sectionsHint")}</p>
          </div>
          <div>
            <h3 className="text-[14.5px] font-medium text-ink/80">{t("summary.items")}</h3>
            <p className="mt-1 text-[14px] text-muted">{t("summary.itemsHint")}</p>
            {summary.items.length === 0 ? (
              <p className="mt-2 text-[15px] text-muted">{t("summary.none")}</p>
            ) : (
              itemTypes.map((type) => {
                const of = summary.items.filter((i) => i.type === type);
                if (of.length === 0) return null;
                return (
                  <fieldset key={type} className="mt-3">
                    <legend className="text-[14px] font-medium text-muted">{t(`summary.types.${type}`)}</legend>
                    <div className="mt-1 grid gap-1 sm:grid-cols-2">
                      {of.map((i) => (
                        <label key={i.id} className="flex items-center gap-2.5 rounded-lg px-2 py-1.5 text-[15px] hover:bg-panel">
                          <input
                            type="checkbox"
                            className="size-4 shrink-0 accent-ink"
                            checked={!off.has(i.id)}
                            onChange={() =>
                              setOff((prev) => {
                                const n = new Set(prev);
                                if (n.has(i.id)) n.delete(i.id);
                                else n.add(i.id);
                                return n;
                              })
                            }
                          />
                          {itemName(i)}
                        </label>
                      ))}
                    </div>
                  </fieldset>
                );
              })
            )}
          </div>
          <div>
            <h3 className="text-[14.5px] font-medium text-ink/80">{t("summary.team")}</h3>
            <p className="mt-1 text-[15.5px]">{t("summary.invites", { count: named.length })}</p>
          </div>
        </div>
      );
      break;
  }

  const last = current === "summary";
  return (
    <div className="rounded-[20px] bg-white p-5 ring-1 ring-line">
      <p className="text-[14px] text-muted">{t("stepOf", { n: step + 1, total: setupSteps.length })}</p>
      <h2 ref={heading} tabIndex={-1} className="mt-1 text-[17px] font-semibold tracking-[-0.01em] outline-none">
        {t(`${current}.title`)}
      </h2>
      <p className="mt-0.5 max-w-xl text-[15px] text-muted">{t(`${current}.body`)}</p>
      <form
        className="mt-5"
        noValidate
        onSubmit={(e) => {
          e.preventDefault();
          if (canGo) go();
        }}
      >
        {body}
        <div className="mt-6 flex flex-wrap items-center gap-2">
          {step > 0 && (
            <Button type="button" onClick={back} disabled={starter.pending}>
              {t("back")}
            </Button>
          )}
          <Button type="submit" variant="primary" disabled={!canGo} pending={loader.pending || starter.pending}>
            {last ? t("start") : current === "team" && named.length === 0 ? t("skip") : t("continue")}
          </Button>
        </div>
      </form>
    </div>
  );
}

function ProvinceName({ code }: { code: Province }) {
  const t = useTranslations("App.address.provinces");
  return <>{t(code)}</>;
}

function Details({
  name,
  setName,
  nameError,
  province,
  setProvince,
}: {
  name: string;
  setName: (n: string) => void;
  nameError: boolean;
  province: Province | "";
  setProvince: (p: Province | "") => void;
}) {
  const t = useTranslations("App.setup.details");
  const tp = useTranslations("App.address.provinces");
  const tooLong = [...name.trim()].length > MAX_WORKSPACE_NAME;
  return (
    <div className="grid max-w-xl gap-4">
      <Field label={t("name")} hint={t("nameHint")} error={tooLong ? t("nameTooLong", { max: MAX_WORKSPACE_NAME }) : nameError ? t("nameInvalid") : undefined}>
        {(ids) => <Input {...ids} value={name} maxLength={MAX_WORKSPACE_NAME * 2} autoComplete="off" onChange={(e) => setName(e.target.value)} />}
      </Field>
      <Field label={t("province")} hint={t("provinceHint")}>
        {(ids) => (
          <Select {...ids} value={province} onChange={(e) => setProvince(e.target.value as Province | "")}>
            <option value="">{t("provinceChoose")}</option>
            {provinces.map((p) => (
              <option key={p} value={p}>
                {tp(p)}
              </option>
            ))}
          </Select>
        )}
      </Field>
    </div>
  );
}

function Team({ invites, setInvites }: { invites: Invite[]; setInvites: (f: (prev: Invite[]) => Invite[]) => void }) {
  const t = useTranslations("App.setup.team");
  const tr = useTranslations("App.roles");
  const set = (i: number, change: Partial<Invite>) => setInvites((prev) => prev.map((v, j) => (j === i ? { ...v, ...change } : v)));
  return (
    <div className="grid gap-3">
      {invites.map((v, i) => (
        <div key={i} className="flex flex-wrap items-end gap-2">
          <Field label={t("email", { n: i + 1 })} className="min-w-56 flex-1">
            {(ids) => <Input {...ids} type="email" value={v.email} autoComplete="off" onChange={(e) => set(i, { email: e.target.value })} />}
          </Field>
          <Field label={t("role", { n: i + 1 })}>
            {(ids) => (
              <Select {...ids} value={v.role} onChange={(e) => set(i, { role: e.target.value as SetupInviteRole })}>
                {setupInviteRoles.map((r) => (
                  <option key={r} value={r}>
                    {tr(r)}
                  </option>
                ))}
              </Select>
            )}
          </Field>
          {invites.length > 1 && (
            <Button type="button" variant="ghost" onClick={() => setInvites((prev) => prev.filter((_, j) => j !== i))}>
              {t("remove")}
            </Button>
          )}
        </div>
      ))}
      <div>
        {invites.length < MAX_SETUP_INVITES ? (
          <Button type="button" size="sm" onClick={() => setInvites((prev) => [...prev, { email: "", role: "staff" }])}>
            {t("add")}
          </Button>
        ) : (
          <p className="text-[14px] text-muted">{t("max", { max: MAX_SETUP_INVITES })}</p>
        )}
      </div>
    </div>
  );
}

function Choices<T extends string>({
  legend,
  hideLegend = false,
  name,
  options,
  value,
  onChange,
}: {
  legend: string;
  hideLegend?: boolean;
  name: string;
  options: { value: T; label: string; hint?: string }[];
  value: T | null;
  onChange: (v: T) => void;
}) {
  return (
    <fieldset>
      <legend className={hideLegend ? "sr-only" : "text-[14.5px] font-medium text-ink/80"}>{legend}</legend>
      <div className={`grid gap-2 ${hideLegend ? "" : "mt-2"}`}>
        {options.map((o) => (
          <label key={o.value} className="flex cursor-pointer items-start gap-3 rounded-xl px-3 py-2.5 ring-1 ring-line hover:bg-panel has-[:checked]:ring-ink">
            <input type="radio" name={name} value={o.value} checked={value === o.value} onChange={() => onChange(o.value)} className="mt-1 accent-ink" />
            <span>
              <span className="block text-[15.5px] font-medium">{o.label}</span>
              {o.hint && <span className="block text-[14px] text-muted">{o.hint}</span>}
            </span>
          </label>
        ))}
      </div>
    </fieldset>
  );
}

function Checks<T extends string>({
  legend,
  options,
  chosen,
  onChange,
}: {
  legend: string;
  options: { value: T; label: string; hint?: string }[];
  chosen: ReadonlySet<T>;
  onChange: (next: ReadonlySet<T>) => void;
}) {
  return (
    <fieldset>
      <legend className="sr-only">{legend}</legend>
      <div className="grid gap-2">
        {options.map((o) => (
          <label key={o.value} className="flex cursor-pointer items-start gap-3 rounded-xl px-3 py-2.5 ring-1 ring-line hover:bg-panel has-[:checked]:ring-ink">
            <input
              type="checkbox"
              checked={chosen.has(o.value)}
              onChange={() => {
                const n = new Set(chosen);
                if (n.has(o.value)) n.delete(o.value);
                else n.add(o.value);
                onChange(n);
              }}
              className="mt-1 size-4 shrink-0 accent-ink"
            />
            <span>
              <span className="block text-[15.5px] font-medium">{o.label}</span>
              {o.hint && <span className="block text-[14px] text-muted">{o.hint}</span>}
            </span>
          </label>
        ))}
      </div>
    </fieldset>
  );
}
