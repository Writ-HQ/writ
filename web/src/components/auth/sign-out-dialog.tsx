"use client";

import { useTranslations } from "next-intl";
import { useState, type ReactNode } from "react";

import { Dialog } from "@/components/app/dialog";

import { HoldToSignOut } from "./hold-to-sign-out";

/** Asks before signing out: one button, held down to sign out; the cross closes it. */
export function SignOutDialog({ open, onOpenChange, locale }: { open: boolean; onOpenChange: (open: boolean) => void; locale: string }) {
  const t = useTranslations("App.signOut");
  return (
    <Dialog open={open} onOpenChange={onOpenChange} title={t("title")} description={t("body")}>
      <div data-sign-out-dialog>
        <HoldToSignOut locale={locale} label={t("hold")} />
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
