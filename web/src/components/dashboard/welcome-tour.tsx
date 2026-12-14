"use client";

import { useTranslations } from "next-intl";
import { Dialog as RadixDialog } from "radix-ui";
import { useEffect, useState } from "react";

import { WritMark } from "@/components/ui/logo";
import type { TourStep } from "@/lib/tour/steps";

import { Glyph } from "./kit";
import { sections } from "./sections";

// The welcome tour: a small window of a few steps, one per part of the app
// the person can use, with the matching sidebar link highlighted. Back,
// Next and Skip; Escape or the close button skip too. onClose says whether
// it was finished; either way the shell records it as seen (once).

export function WelcomeTour({ open, steps, workspaceName, onClose }: { open: boolean; steps: TourStep[]; workspaceName: string; onClose: () => void }) {
  const t = useTranslations("Dashboard.tour");
  const [index, setIndex] = useState(0);
  const step = steps[Math.min(index, steps.length - 1)];
  const last = index >= steps.length - 1;

  // Each time it opens, it starts again from the first step.
  const [wasOpen, setWasOpen] = useState(open);
  if (wasOpen !== open) {
    setWasOpen(open);
    if (open) setIndex(0);
  }

  // Highlight the step's section in the sidebar while the step is open.
  useEffect(() => {
    if (!open || !step?.section) return;
    const link = document.querySelector<HTMLElement>(`[data-tour-section="${step.section}"]`);
    link?.setAttribute("data-tour-on", "");
    return () => link?.removeAttribute("data-tour-on");
  }, [open, step?.section]);

  if (!step) return null;
  const glyph = step.section ? sections.find((s) => s.key === step.section) : undefined;

  return (
    <RadixDialog.Root open={open} onOpenChange={(o) => !o && onClose()}>
      <RadixDialog.Portal>
        <RadixDialog.Overlay className="fixed inset-0 z-50 bg-ink/25" />
        <RadixDialog.Content className="fixed top-1/2 left-1/2 z-50 w-[calc(100vw-2rem)] max-w-[420px] -translate-x-1/2 -translate-y-1/2 overflow-hidden rounded-[22px] bg-white shadow-[0_24px_60px_-20px_rgb(15_23_42/0.4)] ring-1 ring-line focus:outline-none motion-safe:animate-[tour-in_180ms_ease-out]">
          <div className="bg-sky flex h-28 items-center justify-center">
            <span key={step.key} className="grid size-14 place-items-center rounded-2xl bg-ink text-white shadow-[0_10px_24px_-10px_rgb(15_23_42/0.6)] motion-safe:animate-[tour-in_180ms_ease-out]">
              {glyph ? <Glyph className="size-6" d={glyph.d} vb={"vb" in glyph ? glyph.vb : 16} /> : <WritMark className="h-5 w-auto" />}
            </span>
          </div>
          <div className="p-6 pt-5">
            <p className="text-[13px] font-medium text-faint">{t("stepOf", { n: index + 1, total: steps.length })}</p>
            <RadixDialog.Title className="mt-1.5 text-[19px] font-semibold tracking-[-0.02em]">
              {step.key === "welcome" ? t("steps.welcome.title", { workspace: workspaceName }) : t(`steps.${step.key}.title`)}
            </RadixDialog.Title>
            <RadixDialog.Description className="mt-2 text-[15px] leading-[1.55] text-muted">{t(`steps.${step.key}.body`)}</RadixDialog.Description>

            <div className="mt-6 flex items-center justify-between gap-3">
              <div className="flex items-center gap-1.5" aria-hidden="true">
                {steps.map((s, i) => (
                  <span key={s.key} className={`h-1.5 rounded-full transition-all ${i === index ? "w-4 bg-ink" : "w-1.5 bg-ink/15"}`} />
                ))}
              </div>
              <div className="flex items-center gap-2">
                {!last && (
                  <button type="button" onClick={onClose} className="h-9 rounded-full px-3 text-[14.5px] font-medium text-muted hover:bg-ink/[0.04] hover:text-ink">
                    {t("skip")}
                  </button>
                )}
                {index > 0 && (
                  <button type="button" onClick={() => setIndex(index - 1)} className="h-9 rounded-full px-3.5 text-[14.5px] font-medium ring-1 ring-line hover:bg-ink/[0.04]">
                    {t("back")}
                  </button>
                )}
                <button
                  type="button"
                  onClick={() => (last ? onClose() : setIndex(index + 1))}
                  className="h-9 rounded-full bg-ink px-4 text-[14.5px] font-medium text-white hover:bg-ink/85"
                >
                  {last ? t("done") : t("next")}
                </button>
              </div>
            </div>
          </div>
        </RadixDialog.Content>
      </RadixDialog.Portal>
    </RadixDialog.Root>
  );
}
