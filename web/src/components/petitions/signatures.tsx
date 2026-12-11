"use client";

import { useFormatter, useLocale, useTranslations } from "next-intl";

import { ConfirmButton } from "@/components/app/dialog";
import { Link } from "@/i18n/navigation";
import type { ActionResult } from "@/lib/actions/result";
import { useAction } from "@/lib/actions/use-action";
import { fullName } from "@/lib/people/people";
import type { Signature } from "@/lib/petitions/petitions";

/**
 * Who signed, newest first: their name (linked to their record for those
 * who see people), when, and their postal code and comment when the
 * petition asked. Owners and admins can remove a signature from the count.
 */
export function Signatures({
  petitionId,
  signatures,
  timeZone,
  can,
  remove,
}: {
  petitionId: string;
  signatures: Signature[];
  timeZone: string;
  can: { seePeople: boolean; remove: boolean };
  remove: (locale: string, petitionId: string, signatureId: string) => Promise<ActionResult>;
}) {
  const t = useTranslations("App.petitions.signatures");
  const locale = useLocale();
  const format = useFormatter();
  const removing = useAction(remove);
  if (signatures.length === 0) return <p className="text-[13.5px] text-muted">{t("none")}</p>;
  return (
    <ul className="flex flex-col divide-y divide-line/70">
      {signatures.map((s) => {
        const name = s.person.deleted ? t("deleted") : (fullName(s.person) ?? t("unnamed"));
        return (
          <li key={s.id} className="flex items-start justify-between gap-3 py-2.5 first:pt-0 last:pb-0">
            <div className="min-w-0 text-[13.5px]">
              <p>
                {can.seePeople && !s.person.deleted ? (
                  <Link href={`/app/contacts/${s.person.id}`} className="font-medium underline-offset-2 hover:underline">
                    {name}
                  </Link>
                ) : (
                  <span className="font-medium">{name}</span>
                )}
                {s.postal_code && <span className="text-muted"> · {s.postal_code}</span>}
              </p>
              <p className="text-[12.5px] text-muted">
                {format.dateTime(new Date(s.signed_at), { dateStyle: "medium", timeStyle: "short", timeZone })} · {t(`language.${s.language}`)}
              </p>
              {s.comment && <p className="mt-1 text-[13px] whitespace-pre-line text-ink/85">{s.comment}</p>}
            </div>
            {can.remove && (
              <ConfirmButton
                variant="danger-ghost"
                danger
                title={t("remove.title")}
                description={t("remove.body", { name })}
                confirmLabel={t("remove.confirm")}
                onConfirm={async () => (await removing.run([locale, petitionId, s.id], t("remove.done"))).ok}
              >
                {t("remove.open")}
              </ConfirmButton>
            )}
          </li>
        );
      })}
    </ul>
  );
}
