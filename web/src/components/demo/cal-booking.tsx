"use client";

import { useTranslations } from "next-intl";
import { useEffect, useRef, useState } from "react";

import { CalendarSolid } from "@/components/ui/icons";
import { CAL_ELEMENT_ID, CAL_EMBED_SCRIPT, CAL_NAMESPACE, CAL_ORIGIN, calendarSettings } from "@/lib/booking";

// Cal.com's embed API, as its loader puts it on window: a function that
// queues calls until embed.js arrives, with a namespace per embed.
type CalFn = ((...args: unknown[]) => void) & {
  loaded?: boolean;
  ns: Record<string, (...args: unknown[]) => void>;
  q: unknown[];
};

declare global {
  interface Window {
    Cal?: CalFn;
  }
}

/**
 * Cal.com's inline embed loader, written out from the code Cal.com gives:
 * it defines window.Cal, which queues every call, and adds embed.js to the
 * page on the first one.
 */
function installCal(w: Window, src: string) {
  if (w.Cal) return w.Cal;
  const push = (api: { q: unknown[] }, args: unknown) => api.q.push(args);
  const cal = function (...args: unknown[]) {
    const self = w.Cal!;
    if (!self.loaded) {
      self.ns = {};
      self.q = self.q || [];
      const script = w.document.createElement("script");
      script.src = src;
      script.async = true;
      w.document.head.appendChild(script);
      self.loaded = true;
    }
    if (args[0] === "init") {
      const namespace = args[1];
      const api = Object.assign((...a: unknown[]) => push(api, a), { q: [] as unknown[] });
      if (typeof namespace === "string") {
        self.ns[namespace] = self.ns[namespace] || api;
        push(self.ns[namespace] as unknown as { q: unknown[] }, args);
        push(self, ["initNamespace", namespace]);
      } else push(self, args);
      return;
    }
    push(self, args);
  } as CalFn;
  cal.q = [];
  cal.ns = {};
  w.Cal = cal;
  return cal;
}

/**
 * The booking calendar. Cal.com is a third party, so nothing loads from it
 * until the visitor presses the button: before that the page sends Cal.com
 * nothing and Cal.com sets no cookie.
 */
export function CalBooking() {
  const t = useTranslations("Demo.book");
  const [shown, setShown] = useState(false);
  // Drawn once per visit to the page, even when React runs the effect twice.
  const drawn = useRef(false);

  useEffect(() => {
    if (!shown || drawn.current) return;
    drawn.current = true;
    const cal = installCal(window, CAL_EMBED_SCRIPT);
    const settings = calendarSettings();
    cal("init", CAL_NAMESPACE, { origin: CAL_ORIGIN });
    const embed = cal.ns[CAL_NAMESPACE];
    embed?.("inline", settings.inline);
    embed?.("ui", settings.ui);
  }, [shown]);

  if (!shown) {
    return (
      <div className="mt-6 flex flex-col items-center gap-4 rounded-[20px] bg-white px-6 py-12 text-center ring-1 ring-ink/[0.08]">
        <span className="flex size-12 items-center justify-center rounded-xl bg-accent-soft text-accent">
          <CalendarSolid className="size-6" />
        </span>
        <p className="max-w-md text-[15px] leading-[22.5px] text-ink/70">{t("notice")}</p>
        <button
          type="button"
          onClick={() => setShown(true)}
          className="inline-flex h-12 items-center justify-center rounded-full bg-ink px-5 text-base leading-[18px] font-medium text-white transition-colors hover:bg-ink-soft/85 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ink"
        >
          {t("show")}
        </button>
      </div>
    );
  }

  return (
    <div
      id={CAL_ELEMENT_ID}
      aria-label={t("calendar")}
      className="mt-6 min-h-[640px] w-full overflow-auto rounded-[20px] bg-white ring-1 ring-ink/[0.08]"
    />
  );
}
