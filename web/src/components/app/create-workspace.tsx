"use client";

import { useLocale, useTranslations } from "next-intl";
import { useState } from "react";

import type { ActionResult, FieldProblem } from "@/lib/actions/result";
import { useAction } from "@/lib/actions/use-action";
import { MAX_WORKSPACE_NAME, workspaceKinds, type NewWorkspaceValues, type WorkspaceKind } from "@/lib/workspace/create";
import { DEFAULT_TIME_ZONE, timeZones, zoneName, type TimeZone } from "@/lib/workspace/time-zone";

import { Button } from "./button";
import { Field, Input, Select } from "./field";

/**
 * Creates a workspace: its name, its kind (never changed afterwards) and
 * its time zone (changed later in Settings). For platform admins; on
 * success the action opens the new workspace.
 */
export function CreateWorkspace({
  headingId,
  create,
}: {
  /** With a heading of its own; left out on its own page, whose title says it. */
  headingId?: string;
  create: (locale: string, values: NewWorkspaceValues) => Promise<ActionResult>;
}) {
  const t = useTranslations("App.newWorkspace");
  const tz = useTranslations("App.clock");
  const locale = useLocale();
  const [name, setName] = useState("");
  const [kind, setKind] = useState<WorkspaceKind | "">("");
  const [zone, setZone] = useState<TimeZone>(DEFAULT_TIME_ZONE);
  const [problems, setProblems] = useState<Record<string, FieldProblem>>({});
  const { run, pending } = useAction(create);

  const problem = (field: string, required: string, invalid: string) =>
    problems[field] === "required" ? required : problems[field] === "invalid" ? invalid : undefined;

  return (
    <div className="rounded-[20px] bg-white p-5 ring-1 ring-line">
      {headingId && (
        <>
          <h2 id={headingId} className="text-[15px] font-semibold tracking-[-0.01em]">
            {t("title")}
          </h2>
          <p className="mt-0.5 max-w-2xl text-[13.5px] text-muted">{t("body")}</p>
        </>
      )}
      <form
        className="mt-4 grid max-w-xl gap-4"
        noValidate
        onSubmit={(e) => {
          e.preventDefault();
          setProblems({});
          void run([locale, { name, kind, timeZone: zone }]).then((result) => {
            if (!result.ok && result.fields) setProblems(result.fields);
          });
        }}
      >
        <Field label={t("name")} error={problem("name", t("nameRequired"), t("nameTooLong", { max: MAX_WORKSPACE_NAME }))}>
          {(ids) => <Input {...ids} value={name} maxLength={MAX_WORKSPACE_NAME * 2} autoComplete="off" onChange={(e) => setName(e.target.value)} />}
        </Field>
        <Field label={t("kind")} hint={t("kindHint")} error={problem("kind", t("kindRequired"), t("kindRequired"))}>
          {(ids) => (
            <Select {...ids} value={kind} onChange={(e) => setKind(e.target.value as WorkspaceKind | "")}>
              <option value="">{t("kindChoose")}</option>
              {workspaceKinds.map((k) => (
                <option key={k} value={k}>
                  {t(`kinds.${k}`)}
                </option>
              ))}
            </Select>
          )}
        </Field>
        <Field label={tz("label")} hint={t("zoneHint")} error={problem("time_zone", t("zoneInvalid"), t("zoneInvalid"))}>
          {(ids) => (
            <Select {...ids} value={zone} onChange={(e) => setZone(e.target.value as TimeZone)}>
              {timeZones.map((z) => (
                <option key={z} value={z}>
                  {tz(`zones.${zoneName(z)}`)}
                </option>
              ))}
            </Select>
          )}
        </Field>
        <div>
          <Button type="submit" pending={pending}>
            {t("create")}
          </Button>
        </div>
      </form>
    </div>
  );
}
