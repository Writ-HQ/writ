"use client";

import { useLocale, useTranslations } from "next-intl";
import { useState } from "react";

import { Button } from "@/components/app/button";
import { CopyRow, useOrigin } from "@/components/app/copy-row";
import { ConfirmButton, Dialog } from "@/components/app/dialog";
import { useRouter } from "@/i18n/navigation";
import type { ActionResult } from "@/lib/actions/result";
import { useAction } from "@/lib/actions/use-action";
import type { Tag } from "@/lib/people/people";
import { petitionEmbedSnippet, petitionLink, type OpenProblem, type Petition } from "@/lib/petitions/petitions";

import { PetitionForm } from "./petition-form";

type Actions = {
  update: (locale: string, id: string, input: unknown) => Promise<ActionResult>;
  setOpen: (locale: string, id: string, open: unknown) => Promise<ActionResult>;
  remove: (locale: string, id: string) => Promise<ActionResult>;
};

/**
 * Changing a petition in a dialog, opening it for signing or closing it,
 * and deleting it, for those who may. `openProblems` are what the API would
 * refuse an opening for, so the button can say why before anyone presses it.
 */
export function PetitionActions({
  petition,
  tags,
  timeZone,
  openProblems,
  can,
  actions,
}: {
  petition: Petition;
  tags: Tag[];
  timeZone: string;
  openProblems: OpenProblem[];
  can: { edit: boolean; manage: boolean };
  actions: Actions;
}) {
  const t = useTranslations("App.petitions");
  const locale = useLocale();
  const router = useRouter();
  const setOpen = useAction(actions.setOpen);
  const remove = useAction(actions.remove);
  const [editing, setEditing] = useState(false);
  const opening = petition.status !== "open";

  return (
    <div className="flex flex-col items-end gap-2">
      <div className="flex flex-wrap justify-end gap-2">
        {can.edit && <Button onClick={() => setEditing(true)}>{t("edit.open")}</Button>}
        {can.manage &&
          (opening ? (
            <ConfirmButton
              size="md"
              variant="primary"
              title={t("openIt.title")}
              description={t("openIt.body")}
              confirmLabel={t("openIt.confirm")}
              disabled={openProblems.length > 0}
              onConfirm={async () => {
                const got = await setOpen.run([locale, petition.id, true], t("openIt.done"), { conflict: t("openIt.conflict") });
                return got.ok;
              }}
            >
              {t(petition.status === "closed" ? "openIt.reopen" : "openIt.button")}
            </ConfirmButton>
          ) : (
            <ConfirmButton
              size="md"
              title={t("closeIt.title")}
              description={t("closeIt.body")}
              confirmLabel={t("closeIt.confirm")}
              onConfirm={async () => {
                const got = await setOpen.run([locale, petition.id, false], t("closeIt.done"));
                return got.ok;
              }}
            >
              {t("closeIt.button")}
            </ConfirmButton>
          ))}
        {can.manage && (
          <ConfirmButton
            size="md"
            variant="danger-ghost"
            danger
            title={t("delete.title")}
            description={t("delete.body")}
            confirmLabel={t("delete.confirm")}
            onConfirm={async () => {
              const got = await remove.run([locale, petition.id], t("delete.done"));
              if (got.ok) router.push("/app/petitions");
              return got.ok;
            }}
          >
            {t("delete.open")}
          </ConfirmButton>
        )}
      </div>
      {can.manage && opening && openProblems.length > 0 && (
        <ul className="text-right text-[12.5px] text-muted">
          {openProblems.map((p) => (
            <li key={p}>{t(`openIt.problems.${p}`)}</li>
          ))}
        </ul>
      )}
      <Dialog open={editing} onOpenChange={setEditing} title={t("edit.title")} className="max-h-[90dvh] max-w-3xl overflow-y-auto">
        <PetitionForm petition={petition} tags={tags} timeZone={timeZone} update={actions.update} onDone={() => setEditing(false)} />
      </Dialog>
    </div>
  );
}

/** A petition's page in English and French, to share, and the frame to paste into the team's own website. */
export function PetitionLinks({ petitionKey, titles }: { petitionKey: string; titles: { en: string; fr: string } }) {
  const t = useTranslations("App.petitions.links");
  const origin = useOrigin();
  return (
    <div className="flex flex-col gap-3">
      {(["en", "fr"] as const).map((lang) => (
        <CopyRow key={lang} label={t(lang)} value={origin ? petitionLink(origin, lang, petitionKey) : ""} />
      ))}
      <details className="group mt-1">
        <summary className="cursor-pointer text-[13px] font-medium text-ink/80 hover:text-ink">{t("embed")}</summary>
        <p className="mt-2 text-[12.5px] leading-[1.5] text-muted">{t("embedHint")}</p>
        <div className="mt-3 flex flex-col gap-3">
          {(["en", "fr"] as const).map((lang) => (
            <CopyRow key={lang} label={t(lang)} value={origin ? petitionEmbedSnippet(origin, lang, petitionKey, titles[lang]) : ""} openable={false} />
          ))}
        </div>
      </details>
    </div>
  );
}
