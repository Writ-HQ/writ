"use client";

import { useTranslations } from "next-intl";
import { Dialog as RadixDialog } from "radix-ui";
import { useEffect, useLayoutEffect, useRef, useState } from "react";

import { WritMark } from "@/components/ui/logo";
import type { TourStep } from "@/lib/tour/steps";

import { Glyph } from "./kit";
import { sections } from "./sections";

// The welcome tour: a small window of a few steps, one per part of the app
// the person can use, with the matching sidebar link highlighted. Back,
// Next and Skip; Escape or a click outside skip too. Either way the shell
// records it as seen (once).
//
// On wide screens the window glides to sit beside the step's sidebar link,
// and a lit cut-out in the dimmed page follows it; the first step, small
// screens (where the sidebar is a closed drawer) and anything that does not
// fit stay in the middle.

const GAP = 20; // between the sidebar and the window
const EDGE = 16; // the least room kept to the edge of the browser
const PAD = 6; // around the lit link

/** Puts the window and the cut-out beside the step's link, or in the middle. */
function place(card: HTMLElement, spot: HTMLElement | null, section: string | null | undefined) {
  const vw = window.innerWidth;
  const vh = window.innerHeight;
  const w = card.offsetWidth;
  const h = card.offsetHeight;
  let left = (vw - w) / 2;
  let top = (vh - h) / 2;
  let hole = { left: vw / 2, top: vh / 2, width: 0, height: 0 };

  const wide = window.matchMedia("(min-width: 1024px)").matches;
  const link = section && wide ? document.querySelector<HTMLElement>(`[data-tour-section="${section}"]`) : null;
  const r = link?.getBoundingClientRect();
  const side = link?.closest("aside")?.getBoundingClientRect().right ?? r?.right ?? 0;
  if (r && r.width > 0 && side + GAP + w <= vw - EDGE) {
    left = side + GAP;
    top = Math.min(Math.max(r.top + r.height / 2 - h / 2, EDGE), vh - h - EDGE);
    hole = { left: r.left - PAD, top: r.top - PAD, width: r.width + PAD * 2, height: r.height + PAD * 2 };
  }

  card.style.left = `${left}px`;
  card.style.top = `${top}px`;
  if (spot) {
    spot.style.left = `${hole.left}px`;
    spot.style.top = `${hole.top}px`;
    spot.style.width = `${hole.width}px`;
    spot.style.height = `${hole.height}px`;
  }
}

export function WelcomeTour({ open, steps, workspaceName, onClose }: { open: boolean; steps: TourStep[]; workspaceName: string; onClose: () => void }) {
  const t = useTranslations("Dashboard.tour");
  const [index, setIndex] = useState(0);
  const step = steps[Math.min(index, steps.length - 1)];
  const last = index >= steps.length - 1;
  // The window, once its portal has mounted it, and the cut-out behind it.
  const [card, setCard] = useState<HTMLDivElement | null>(null);
  const spot = useRef<HTMLDivElement>(null);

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

  // Move the window to the step's link before the browser paints, and again
  // when its height changes with the text or the browser is resized.
  useLayoutEffect(() => {
    if (!open || !card) return;
    const section = step?.section;
    const update = () => place(card, spot.current, section);
    update();
    const resized = new ResizeObserver(update);
    resized.observe(card);
    window.addEventListener("resize", update);
    return () => {
      resized.disconnect();
      window.removeEventListener("resize", update);
    };
  }, [open, card, step?.section]);

  if (!step) return null;
  const glyph = step.section ? sections.find((s) => s.key === step.section) : undefined;
  const glide = "duration-500 ease-[cubic-bezier(0.22,1,0.36,1)]";
  const focusRing = "outline-none focus-visible:ring-2 focus-visible:ring-ink/25";

  return (
    <RadixDialog.Root open={open} onOpenChange={(o) => !o && onClose()}>
      <RadixDialog.Portal>
        {/* Clear: it only catches clicks outside and keeps the page still. */}
        <RadixDialog.Overlay className="fixed inset-0 z-50" />
        <div
          ref={spot}
          aria-hidden="true"
          className={`pointer-events-none fixed z-50 rounded-xl shadow-[0_0_0_200vmax_rgb(0_0_0/0.25)] motion-safe:transition-[left,top,width,height] ${glide}`}
          style={{ left: "50%", top: "50%", width: 0, height: 0 }}
        />
        <RadixDialog.Content
          ref={setCard}
          // Focus the window itself rather than its first button, so no
          // focus ring shows until someone uses the keyboard.
          onOpenAutoFocus={(e) => {
            e.preventDefault();
            (e.currentTarget as HTMLElement | null)?.focus({ preventScroll: true });
          }}
          className={`fixed z-50 w-[calc(100vw-2rem)] max-w-[420px] overflow-hidden rounded-[22px] bg-white shadow-[0_24px_60px_-20px_rgb(15_23_42/0.4)] ring-1 ring-line focus:outline-none motion-safe:animate-[tour-in_180ms_ease-out] motion-safe:transition-[left,top] ${glide}`}
        >
          <div className="p-5">
            {/* The step and its title, with the section's icon on their right. */}
            <div className="flex items-start justify-between gap-4">
              <div className="min-w-0">
                <p className="text-[13px] font-medium text-faint">{t("stepOf", { n: index + 1, total: steps.length })}</p>
                <RadixDialog.Title className="mt-1 text-[19px] font-semibold tracking-[-0.02em]">
                  {step.key === "welcome" ? t("steps.welcome.title", { workspace: workspaceName }) : t(`steps.${step.key}.title`)}
                </RadixDialog.Title>
              </div>
              <span
                key={step.key}
                aria-hidden="true"
                className="grid size-11 shrink-0 place-items-center rounded-xl bg-ink text-white shadow-[0_8px_18px_-8px_rgb(15_23_42/0.6)] motion-safe:animate-[tour-in_180ms_ease-out]"
              >
                {glyph ? <Glyph className="size-5" d={glyph.d} vb={"vb" in glyph ? glyph.vb : 16} /> : <WritMark className="h-4 w-auto" />}
              </span>
            </div>
            <RadixDialog.Description className="mt-2 text-[15px] leading-[1.55] text-muted">{t(`steps.${step.key}.body`)}</RadixDialog.Description>

            <div className="mt-5 flex items-center justify-between gap-3">
              <div className="flex items-center gap-1.5" aria-hidden="true">
                {steps.map((s, i) => (
                  <span key={s.key} className={`h-1.5 rounded-full transition-all ${i === index ? "w-4 bg-ink" : "w-1.5 bg-ink/15"}`} />
                ))}
              </div>
              <div className="flex items-center gap-2">
                {!last && (
                  <button type="button" onClick={onClose} className={`h-9 rounded-full px-3 text-[14.5px] font-medium text-muted hover:bg-ink/[0.04] hover:text-ink ${focusRing}`}>
                    {t("skip")}
                  </button>
                )}
                {index > 0 && (
                  <button type="button" onClick={() => setIndex(index - 1)} className={`h-9 rounded-full px-3.5 text-[14.5px] font-medium ring-1 ring-line hover:bg-ink/[0.04] ${focusRing}`}>
                    {t("back")}
                  </button>
                )}
                <button
                  type="button"
                  onClick={() => (last ? onClose() : setIndex(index + 1))}
                  className={`h-9 rounded-full bg-ink px-4 text-[14.5px] font-medium text-white hover:bg-ink/85 ${focusRing}`}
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
