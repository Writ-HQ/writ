"use client";

import { useTranslations } from "next-intl";

import { Button } from "@/components/app/button";
import { LoadError } from "@/components/app/states";

// A page in the app that could not load: the API failed or could not be
// reached. Says so, with the reference for support, and offers to retry.
export default function AppError({ error, reset }: { error: Error & { digest?: string }; reset: () => void }) {
  const t = useTranslations("App.pageError");
  return (
    <LoadError
      title={t("title")}
      body={error.digest ? `${t("body")} ${t("reference", { id: error.digest })}` : t("body")}
      action={<Button onClick={reset}>{t("retry")}</Button>}
    />
  );
}
