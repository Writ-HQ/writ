"use client";

import { zodResolver } from "@hookform/resolvers/zod";
import { useLocale, useTimeZone, useTranslations } from "next-intl";
import { useMemo } from "react";
import { useForm, useWatch } from "react-hook-form";
import { z } from "zod";

import { Button } from "@/components/app/button";
import { Field, Input, Select } from "@/components/app/field";
import { useRouter } from "@/i18n/navigation";
import type { ActionResult } from "@/lib/actions/result";
import { useAction } from "@/lib/actions/use-action";
import { consentKinds, createBody, statuses, updateBody, type CaseFormValues, type Teammate, type Topic } from "@/lib/cases/cases";
import { DEFAULT_TIME_ZONE, todayIn } from "@/lib/workspace/time-zone";

/** The form's rules; `today` is the date on the workspace's clock, which consent may not be after. */
const schemaFor = (today: string) =>
  z
  .object({
    summary: z.string().trim().min(1, "required").max(200, "tooLong"),
    status: z.enum(statuses as ["open", "waiting", "closed"]),
    topic_id: z.string(),
    assignee_id: z.string(),
    due_on: z.union([z.literal(""), z.iso.date()]),
    agency: z.string().max(100, "tooLong"),
    agency_contact: z.string().max(200, "tooLong"),
    agency_reference: z.string().max(100, "tooLong"),
    consent_to_act: z.enum(consentKinds as ["none", "verbal", "written"]),
    consent_to_act_on: z.union([z.literal(""), z.iso.date().refine((d) => d <= today, "future")]),
  })
  .strict();

/**
 * A case's details, for opening one (with the person chosen) or editing
 * one. An edit sends only what changed, and empties fields with `clear`.
 */
export function CaseForm({
  personId,
  caseId,
  initial,
  topics,
  team,
  create,
  update,
}: {
  /** The person a new case is for; null when editing. */
  personId: string | null;
  caseId: string | null;
  initial: CaseFormValues;
  topics: Topic[];
  team: Teammate[];
  create?: (locale: string, body: unknown) => Promise<ActionResult<{ id: string }>>;
  update?: (locale: string, caseId: string, body: unknown) => Promise<ActionResult>;
}) {
  const t = useTranslations("App.caseForm");
  const ts = useTranslations("App.cases.status");
  const locale = useLocale();
  const router = useRouter();
  const editing = caseId !== null;
  const save = useAction(async (l: string, body: unknown) =>
    editing ? update!(l, caseId, body).then((r) => (r.ok ? { ok: true as const, data: { id: caseId } } : r)) : create!(l, body),
  );
  const today = todayIn(useTimeZone() ?? DEFAULT_TIME_ZONE);
  const schema = useMemo(() => schemaFor(today), [today]);
  const form = useForm<CaseFormValues>({ resolver: zodResolver(schema), defaultValues: initial });
  const consent = useWatch({ control: form.control, name: "consent_to_act" });
  const errors = form.formState.errors;
  const msg = (m: string | undefined) => (m ? t(m === "required" || m === "tooLong" || m === "future" ? `errors.${m}` : "errors.invalid") : undefined);

  const submit = form.handleSubmit(async (values) => {
    const body = editing ? updateBody(values, initial) : createBody(personId!, values);
    if (editing && Object.keys(body).length === 0) return;
    const result = await save.run([locale, body], editing ? t("saved") : t("opened"));
    if (!result.ok) return;
    if (editing) form.reset(values);
    else router.push(`/app/casework/${result.data.id}`);
  });

  return (
    <form onSubmit={submit} noValidate className="flex flex-col gap-4">
      <Field label={t("summary")} hint={t("summaryHint")} error={msg(errors.summary?.message)}>
        {(ids) => <Input maxLength={200} autoComplete="off" {...ids} {...form.register("summary")} />}
      </Field>
      <div className="grid gap-4 sm:grid-cols-2">
        {editing && (
          <Field label={t("status")}>
            {(ids) => (
              <Select {...ids} {...form.register("status")}>
                {statuses.map((s) => (
                  <option key={s} value={s}>
                    {ts(s)}
                  </option>
                ))}
              </Select>
            )}
          </Field>
        )}
        <Field label={t("topic")}>
          {(ids) => (
            <Select {...ids} {...form.register("topic_id")}>
              <option value="">{t("noTopic")}</option>
              {topics.map((tp) => (
                <option key={tp.id} value={tp.id}>
                  {tp.name}
                </option>
              ))}
              {initial.topic_id && !topics.some((tp) => tp.id === initial.topic_id) && <option value={initial.topic_id}>{t("deletedTopic")}</option>}
            </Select>
          )}
        </Field>
        <Field label={t("assignee")}>
          {(ids) => (
            <Select {...ids} {...form.register("assignee_id")}>
              <option value="">{t("nobody")}</option>
              {team.map((m) => (
                <option key={m.id} value={m.id}>
                  {m.name}
                </option>
              ))}
              {initial.assignee_id && !team.some((m) => m.id === initial.assignee_id) && <option value={initial.assignee_id}>{t("formerMember")}</option>}
            </Select>
          )}
        </Field>
        <Field label={t("due")} error={msg(errors.due_on?.message)}>
          {(ids) => <Input type="date" {...ids} {...form.register("due_on")} />}
        </Field>
      </div>
      <fieldset className="grid gap-4 sm:grid-cols-2">
        <legend className="mb-2 text-[14.5px] font-semibold">{t("agencyTitle")}</legend>
        <Field label={t("agency")} hint={t("agencyHint")} error={msg(errors.agency?.message)}>
          {(ids) => <Input maxLength={100} autoComplete="off" {...ids} {...form.register("agency")} />}
        </Field>
        <Field label={t("agencyReference")} error={msg(errors.agency_reference?.message)}>
          {(ids) => <Input maxLength={100} autoComplete="off" {...ids} {...form.register("agency_reference")} />}
        </Field>
        <Field label={t("agencyContact")} error={msg(errors.agency_contact?.message)} className="sm:col-span-2">
          {(ids) => <Input maxLength={200} autoComplete="off" {...ids} {...form.register("agency_contact")} />}
        </Field>
      </fieldset>
      <fieldset className="grid gap-4 sm:grid-cols-2">
        <legend className="mb-2 text-[14.5px] font-semibold">{t("consentTitle")}</legend>
        <Field label={t("consent")} hint={t("consentHint")}>
          {(ids) => (
            <Select {...ids} {...form.register("consent_to_act")}>
              {consentKinds.map((k) => (
                <option key={k} value={k}>
                  {t(`consentKinds.${k}`)}
                </option>
              ))}
            </Select>
          )}
        </Field>
        {consent !== "none" && (
          <Field label={t("consentOn")} hint={t("consentOnHint")} error={msg(errors.consent_to_act_on?.message)}>
            {(ids) => <Input type="date" max={today} {...ids} {...form.register("consent_to_act_on")} />}
          </Field>
        )}
      </fieldset>
      <div className="flex justify-end gap-2">
        {!editing && <Button onClick={() => router.push("/app/casework")}>{t("cancel")}</Button>}
        <Button type="submit" variant="primary" pending={save.pending} disabled={editing && !form.formState.isDirty}>
          {editing ? t("save") : t("open")}
        </Button>
      </div>
    </form>
  );
}
