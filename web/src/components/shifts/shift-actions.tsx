"use client";

import { useLocale, useTranslations } from "next-intl";
import { useState } from "react";

import { Button } from "@/components/app/button";
import { CopyRow, useOrigin } from "@/components/app/copy-row";
import { ConfirmButton, Dialog } from "@/components/app/dialog";
import { useRouter } from "@/i18n/navigation";
import type { ActionResult } from "@/lib/actions/result";
import { useAction } from "@/lib/actions/use-action";
import { shiftLink, type Shift, type Skill } from "@/lib/shifts/shifts";

import { ShiftForm } from "./shift-form";

type Actions = {
  update: (locale: string, id: string, input: unknown) => Promise<ActionResult>;
  remove: (locale: string, id: string) => Promise<ActionResult>;
};

/** Changing a shift in a dialog, and deleting it for those who may. */
export function ShiftActions({
  shift,
  skills,
  timeZone,
  today,
  can,
  actions,
}: {
  shift: Shift;
  skills: Skill[];
  timeZone: string;
  today: string;
  can: { edit: boolean; remove: boolean };
  actions: Actions;
}) {
  const t = useTranslations("App.shifts");
  const locale = useLocale();
  const router = useRouter();
  const remove = useAction(actions.remove);
  const [editing, setEditing] = useState(false);
  return (
    <div className="flex flex-wrap gap-2">
      {can.edit && <Button onClick={() => setEditing(true)}>{t("edit.open")}</Button>}
      {can.remove && (
        <ConfirmButton
          size="md"
          variant="danger-ghost"
          danger
          title={t("delete.title")}
          description={t("delete.body")}
          confirmLabel={t("delete.confirm")}
          onConfirm={async () => {
            const got = await remove.run([locale, shift.id], t("delete.done"));
            if (got.ok) router.push("/app/shifts");
            return got.ok;
          }}
        >
          {t("delete.open")}
        </ConfirmButton>
      )}
      <Dialog open={editing} onOpenChange={setEditing} title={t("edit.title")} className="max-h-[90dvh] max-w-2xl overflow-y-auto">
        <ShiftForm shift={shift} skills={skills} timeZone={timeZone} today={today} update={actions.update} onDone={() => setEditing(false)} />
      </Dialog>
    </div>
  );
}

/** A public shift's page, in English and French, to share. */
export function ShiftLinks({ shiftKey }: { shiftKey: string }) {
  const t = useTranslations("App.shifts");
  const origin = useOrigin();
  return (
    <div className="flex flex-col gap-3">
      {(["en", "fr"] as const).map((lang) => (
        <CopyRow key={lang} label={t(lang === "en" ? "linkEn" : "linkFr")} value={origin ? shiftLink(origin, lang, shiftKey) : ""} />
      ))}
    </div>
  );
}
