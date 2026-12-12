"use client";

import { useTranslations } from "next-intl";
import { useState, type ReactNode } from "react";

import { Button } from "@/components/app/button";
import { Dialog } from "@/components/app/dialog";

import { SignOutForm } from "./sign-out-form";

/** Asks before signing out; its button posts the sign-out form. */
export function SignOutDialog({ open, onOpenChange, locale }: { open: boolean; onOpenChange: (open: boolean) => void; locale: string }) {
  const t = useTranslations("App.signOut");
  return (
    <Dialog open={open} onOpenChange={onOpenChange} title={t("title")} description={t("body")}>
      <div className="flex flex-wrap justify-end gap-2" data-sign-out-dialog>
        <Button onClick={() => onOpenChange(false)}>{t("cancel")}</Button>
        <SignOutForm locale={locale} className="inline-flex h-9 items-center rounded-lg bg-ink px-4 text-[13.5px] font-medium text-white hover:bg-ink/90">
          {t("confirm")}
        </SignOutForm>
      </div>
    </Dialog>
  );
}

/** A sign-out button that asks first. */
export function SignOutButton({ locale, className, children }: { locale: string; className?: string; children: ReactNode }) {
  const [open, setOpen] = useState(false);
  return (
    <>
      <button type="button" className={className} onClick={() => setOpen(true)}>
        {children}
      </button>
      <SignOutDialog open={open} onOpenChange={setOpen} locale={locale} />
    </>
  );
}
