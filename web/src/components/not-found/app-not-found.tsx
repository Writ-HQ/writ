"use client";

import { useTranslations } from "next-intl";

import { Button, buttonStyles } from "@/components/app/button";
import { Link, useRouter } from "@/i18n/navigation";

import { AskedFor } from "./asked-for";

/**
 * The signed-in app's 404, inside its shell: a record that was deleted, is
 * in another workspace, or an address that matches no page. The API answers
 * all of these the same way (404, decision 0005), so the words cover each.
 */
export function AppNotFound() {
  const t = useTranslations("NotFound.app");
  const router = useRouter();
  return (
    <div className="mx-auto flex max-w-2xl flex-col items-center rounded-[20px] bg-white px-6 py-16 text-center ring-1 ring-line">
      <p aria-hidden="true" className="font-serif text-[96px] leading-none tracking-[-0.04em] text-ink/15 select-none">
        404
      </p>
      <h1 className="mt-4 text-xl font-semibold tracking-[-0.02em]">{t("title")}</h1>
      <p className="mt-2 max-w-md text-[14px] leading-[1.6] text-muted">{t("body")}</p>
      <AskedFor className="mt-4" />
      <div className="mt-6 flex flex-wrap items-center justify-center gap-2">
        <Link href="/app" className={buttonStyles({ variant: "primary" })}>
          {t("overview")}
        </Link>
        <Button onClick={() => router.back()}>{t("back")}</Button>
      </div>
    </div>
  );
}
