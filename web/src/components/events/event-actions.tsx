"use client";

import { useLocale, useTranslations } from "next-intl";
import { useState } from "react";

import { Button } from "@/components/app/button";
import { CopyRow, useOrigin } from "@/components/app/copy-row";
import { ConfirmButton, Dialog } from "@/components/app/dialog";
import { useRouter } from "@/i18n/navigation";
import type { ActionResult } from "@/lib/actions/result";
import { useAction } from "@/lib/actions/use-action";
import { embedCode, eventLink, type Event } from "@/lib/events/events";

import { EventForm } from "./event-form";

type Actions = {
  update: (locale: string, id: string, input: unknown) => Promise<ActionResult>;
  cancel: (locale: string, id: string, notify: unknown) => Promise<ActionResult>;
  remove: (locale: string, id: string) => Promise<ActionResult>;
};

/** Changing an event in a dialog, cancelling it, and deleting it for those who may. */
export function EventActions({
  event,
  timeZone,
  today,
  can,
  actions,
}: {
  event: Event;
  timeZone: string;
  today: string;
  can: { edit: boolean; cancel: boolean; remove: boolean; notify: boolean };
  actions: Actions;
}) {
  const t = useTranslations("App.events");
  const locale = useLocale();
  const router = useRouter();
  const remove = useAction(actions.remove);
  const cancel = useAction(actions.cancel);
  const [editing, setEditing] = useState(false);
  const [cancelling, setCancelling] = useState(false);
  const [notify, setNotify] = useState(true);
  const answered = event.going + event.waitlisted;
  return (
    <div className="flex flex-wrap gap-2">
      {can.edit && <Button onClick={() => setEditing(true)}>{t("edit.open")}</Button>}
      {can.cancel && (
        <Button variant="danger-ghost" onClick={() => setCancelling(true)}>
          {t("cancel.open")}
        </Button>
      )}
      {can.remove && (
        <ConfirmButton
          size="md"
          variant="danger-ghost"
          danger
          title={t("delete.title")}
          description={t("delete.body")}
          confirmLabel={t("delete.confirm")}
          onConfirm={async () => {
            const got = await remove.run([locale, event.id], t("delete.done"));
            if (got.ok) router.push("/app/events");
            return got.ok;
          }}
        >
          {t("delete.open")}
        </ConfirmButton>
      )}
      <Dialog open={editing} onOpenChange={setEditing} title={t("edit.title")} className="max-h-[90dvh] max-w-2xl overflow-y-auto">
        <EventForm event={event} timeZone={timeZone} today={today} update={actions.update} onDone={() => setEditing(false)} />
      </Dialog>
      <Dialog open={cancelling} onOpenChange={setCancelling} title={t("cancel.title")} description={t("cancel.body")}>
        <div className="flex flex-col gap-4 text-[13.5px]">
          {answered > 0 &&
            (can.notify ? (
              <label className="flex items-start gap-2">
                <input type="checkbox" className="mt-0.5 size-4 accent-ink" checked={notify} onChange={(e) => setNotify(e.target.checked)} />
                <span>{t("cancel.notify", { count: answered })}</span>
              </label>
            ) : (
              <p className="text-muted">{t("cancel.noMail")}</p>
            ))}
          <div className="flex justify-end gap-2">
            <Button onClick={() => setCancelling(false)}>{t("cancel.keep")}</Button>
            <Button
              variant="danger"
              pending={cancel.pending}
              onClick={async () => {
                const got = await cancel.run([locale, event.id, can.notify && notify && answered > 0], t("cancel.done"), { conflict: t("cancel.cannot") });
                if (got.ok) setCancelling(false);
              }}
            >
              {t("cancel.confirm")}
            </Button>
          </div>
        </div>
      </Dialog>
    </div>
  );
}

/** A public event's page in English and French, to share, and the frame to paste into the team's own website. */
export function EventLinks({ eventKey, titles }: { eventKey: string; titles: { en: string; fr: string } }) {
  const t = useTranslations("App.events.links");
  const origin = useOrigin();
  return (
    <div className="flex flex-col gap-3">
      {(["en", "fr"] as const).map((lang) => (
        <CopyRow key={lang} label={t(lang)} value={origin ? eventLink(origin, lang, eventKey) : ""} />
      ))}
      <details className="group mt-1">
        <summary className="cursor-pointer text-[13px] font-medium text-ink/80 hover:text-ink">{t("embed")}</summary>
        <p className="mt-2 text-[12.5px] leading-[1.5] text-muted">{t("embedHint")}</p>
        <div className="mt-3 flex flex-col gap-3">
          {(["en", "fr"] as const).map((lang) => (
            <CopyRow key={lang} label={t(lang)} value={origin ? embedCode(origin, lang, eventKey, titles[lang]) : ""} openable={false} />
          ))}
        </div>
      </details>
    </div>
  );
}
