"use client";

import { useTranslations } from "next-intl";
import { useId, useState } from "react";

import { Dialog } from "@/components/app/dialog";
import { primaryButton, secondaryButton } from "@/components/auth/styles";
import { Link } from "@/i18n/navigation";

import { TERMS_DOCS } from "./terms-docs";

// Before an account is made (decision 0074): the terms, the privacy policy
// and the acceptable use policy, each a line and a link that opens in a new
// tab so what was typed stays, and a box to tick. Nothing goes ahead until
// it is ticked. Shown once per visit to the form: sending the code again
// does not ask again.

export function TermsDialog({ open, onOpenChange, onAgree }: { open: boolean; onOpenChange: (open: boolean) => void; onAgree: () => void }) {
  const t = useTranslations("Auth.terms");
  const [ticked, setTicked] = useState(false);
  const box = useId();

  const change = (next: boolean) => {
    if (!next) setTicked(false);
    onOpenChange(next);
  };

  return (
    <Dialog open={open} onOpenChange={change} title={t("title")} description={t("body")} className="max-w-lg">
      <div data-terms-dialog className="mt-4">
        <ul className="flex flex-col gap-3">
          {TERMS_DOCS.map(({ key, href }) => (
            <li key={key} className="rounded-xl border border-line px-4 py-3">
              <Link href={href} target="_blank" rel="noopener" className="text-[14px] font-medium text-ink underline underline-offset-4" data-terms-link={key}>
                {t(`${key}.title`)}
                <span className="sr-only"> {t("newTab")}</span>
              </Link>
              <p className="mt-1 text-[13px] leading-5 text-muted">{t(`${key}.what`)}</p>
            </li>
          ))}
        </ul>

        <label htmlFor={box} className="mt-5 flex cursor-pointer items-start gap-3 text-[14px] leading-5">
          <input
            id={box}
            type="checkbox"
            checked={ticked}
            onChange={(e) => setTicked(e.target.checked)}
            data-terms-agree
            className="mt-0.5 size-4 shrink-0 accent-ink"
          />
          <span>{t("agree")}</span>
        </label>

        <div className="mt-6 flex flex-col-reverse gap-2 sm:flex-row">
          <button type="button" onClick={() => change(false)} className={secondaryButton}>
            {t("cancel")}
          </button>
          <button
            type="button"
            disabled={!ticked}
            data-terms-continue
            onClick={() => {
              change(false);
              onAgree();
            }}
            className={`${primaryButton} disabled:cursor-not-allowed disabled:opacity-40`}
          >
            {t("continue")}
          </button>
        </div>
      </div>
    </Dialog>
  );
}
