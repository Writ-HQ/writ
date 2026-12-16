"use client";

import { useLocale, useTranslations } from "next-intl";
import { useState } from "react";

import { Button } from "@/components/app/button";
import { Field, Input, Select, Textarea } from "@/components/app/field";
import { useRouter } from "@/i18n/navigation";
import type { ActionResult } from "@/lib/actions/result";
import { useAction } from "@/lib/actions/use-action";
import { amountOf, byHand, canAskPayment, NOTE_MAX, typeName, type AmountProblem, type ByHand, type MembershipType } from "@/lib/memberships/memberships";
import { formatCents } from "@/lib/payments/payments";

type Create = (locale: string, input: unknown) => Promise<ActionResult<{ id: string }>>;
type Renew = (locale: string, id: string, input: unknown) => Promise<ActionResult>;

/** How a term was paid, as the forms offer it, and its note and amount. */
function Payment({
  paidBy,
  setPaidBy,
  amount,
  setAmount,
  note,
  setNote,
  problem,
  later,
}: {
  paidBy: string;
  setPaidBy: (v: string) => void;
  amount: string;
  setAmount: (v: string) => void;
  note: string;
  setNote: (v: string) => void;
  problem: AmountProblem | null;
  later: boolean;
}) {
  const t = useTranslations("App.memberships");
  const by = paidBy as ByHand | "later";
  return (
    <>
      <Field label={t("form.paidBy")}>
        {(p) => (
          <Select {...p} value={paidBy} onChange={(e) => setPaidBy(e.target.value)}>
            {byHand.map((b) => (
              <option key={b} value={b}>
                {t(`paidBy.${b}`)}
              </option>
            ))}
            {later && <option value="later">{t("form.later")}</option>}
          </Select>
        )}
      </Field>
      {by !== "free" && by !== "later" && (
        <Field label={t("form.amount")} hint={t("form.amountHint")} error={problem ? t(`form.problems.${problem}`) : undefined}>
          {(p) => <Input {...p} inputMode="decimal" autoComplete="off" value={amount} onChange={(e) => setAmount(e.target.value)} />}
        </Field>
      )}
      {by === "later" ? (
        <p className="text-[14px] leading-[1.5] text-muted sm:col-span-2">{t("form.laterHint")}</p>
      ) : (
        <Field label={t("form.note")} hint={t("form.noteHint")} className="sm:col-span-2">
          {(p) => <Textarea {...p} rows={2} maxLength={NOTE_MAX} value={note} onChange={(e) => setNote(e.target.value)} />}
        </Field>
      )}
    </>
  );
}

/**
 * Making someone a member: a type, when it starts, and how the first term
 * was paid, or "later", for a payment link to start it.
 */
export function MembershipForm({ personId, types, today, create }: { personId: string; types: MembershipType[]; today: string; create: Create }) {
  const t = useTranslations("App.memberships");
  const locale = useLocale();
  const router = useRouter();
  const run = useAction(create);
  const live = types.filter((y) => !y.archived);
  const [typeId, setTypeId] = useState(live[0]?.id ?? "");
  const [startsOn, setStartsOn] = useState(today);
  const [paidBy, setPaidBy] = useState<string>("cash");
  const [amount, setAmount] = useState("");
  const [note, setNote] = useState("");
  const [problem, setProblem] = useState<AmountProblem | null>(null);
  const [startProblem, setStartProblem] = useState(false);
  const type = live.find((y) => y.id === typeId);
  // A payment link to start it, where one can be asked for (not for a
  // one-month type until monthly links are back: decision 0088).
  const laterAllowed = (y: MembershipType | undefined) => !!y && canAskPayment({ joined_on: null }, y);

  if (live.length === 0) return <p className="text-[15px] text-muted">{t("form.noTypes")}</p>;

  return (
    <form
      noValidate
      className="grid gap-4 sm:grid-cols-2"
      onSubmit={async (e) => {
        e.preventDefault();
        const later = paidBy === "later";
        const a = later || paidBy === "free" ? ({ ok: true, cents: null } as const) : amountOf(amount);
        if (!a.ok) return setProblem(a.problem);
        setProblem(null);
        if (!later && !startsOn) return setStartProblem(true);
        setStartProblem(false);
        const body = {
          person_id: personId,
          type_id: typeId,
          paid_by: paidBy,
          ...(later ? {} : { starts_on: startsOn }),
          ...(a.cents !== null ? { amount_cents: a.cents } : {}),
          ...(!later && note.trim() ? { note: note.trim() } : {}),
        };
        const got = await run.run([locale, body], t("form.made"), { conflict: t("form.already") });
        if (got.ok) router.push(`/app/memberships/${got.data.id}`);
        else if (got.fields?.starts_on) setStartProblem(true);
      }}
    >
      <Field label={t("form.type")} hint={type ? typeHint(t, type, locale) : undefined}>
        {(p) => (
          <Select
            {...p}
            value={typeId}
            onChange={(e) => {
              setTypeId(e.target.value);
              if (paidBy === "later" && !laterAllowed(live.find((y) => y.id === e.target.value))) setPaidBy("cash");
            }}
          >
            {live.map((y) => (
              <option key={y.id} value={y.id}>
                {typeName(y, locale)}
              </option>
            ))}
          </Select>
        )}
      </Field>
      {paidBy !== "later" && (
        <Field label={t("form.startsOn")} hint={t("form.startsOnHint")} error={startProblem ? t("form.problems.startsOn") : undefined}>
          {(p) => <Input {...p} type="date" value={startsOn} onChange={(e) => setStartsOn(e.target.value)} required />}
        </Field>
      )}
      <Payment paidBy={paidBy} setPaidBy={setPaidBy} amount={amount} setAmount={setAmount} note={note} setNote={setNote} problem={problem} later={laterAllowed(type)} />
      <div className="flex justify-end sm:col-span-2">
        <Button type="submit" variant="primary" pending={run.pending}>
          {t("form.make")}
        </Button>
      </div>
    </form>
  );
}

/** A type's term and price, as a hint under its name. */
export function typeHint(t: ReturnType<typeof useTranslations<"App.memberships">>, y: MembershipType, locale: string): string {
  const term = y.term_months === null ? t("terms.life") : t("terms.months", { count: y.term_months });
  return y.price_cents === null ? `${term} · ${t("free")}` : `${term} · ${formatCents(y.price_cents, locale)}`;
}

/** Recording a renewal by hand: how it was paid. */
export function RenewForm({ membershipId, renew, onDone }: { membershipId: string; renew: Renew; onDone: () => void }) {
  const t = useTranslations("App.memberships");
  const locale = useLocale();
  const run = useAction(renew);
  const [paidBy, setPaidBy] = useState<string>("cash");
  const [amount, setAmount] = useState("");
  const [note, setNote] = useState("");
  const [problem, setProblem] = useState<AmountProblem | null>(null);
  return (
    <form
      noValidate
      className="grid gap-4 sm:grid-cols-2"
      onSubmit={async (e) => {
        e.preventDefault();
        const a = paidBy === "free" ? ({ ok: true, cents: null } as const) : amountOf(amount);
        if (!a.ok) return setProblem(a.problem);
        setProblem(null);
        const body = { paid_by: paidBy, ...(a.cents !== null ? { amount_cents: a.cents } : {}), ...(note.trim() ? { note: note.trim() } : {}) };
        const got = await run.run([locale, membershipId, body], t("renew.done"), { conflict: t("renew.forLife") });
        if (got.ok) onDone();
      }}
    >
      <Payment paidBy={paidBy} setPaidBy={setPaidBy} amount={amount} setAmount={setAmount} note={note} setNote={setNote} problem={problem} later={false} />
      <div className="flex justify-end sm:col-span-2">
        <Button type="submit" variant="primary" pending={run.pending}>
          {t("renew.save")}
        </Button>
      </div>
    </form>
  );
}
