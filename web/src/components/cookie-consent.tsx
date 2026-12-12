"use client";

import { useTranslations } from "next-intl";
import { usePathname } from "next/navigation";
import { useEffect, useState, useSyncExternalStore } from "react";

import { Link } from "@/i18n/navigation";
import { CONSENT_EVENT, type Consent, consentBoxHidden, consentCookie, readConsent } from "@/lib/consent";

// The cookie box on the public website (decision 0072). It asks once, on
// the first visit, and again after 180 days or from "Cookie settings" in
// the footer. It never blocks the page: it sits in a corner until the
// visitor chooses. The site's own needed cookies are set either way;
// "Accept all" also allows error reports from the browser.

const OPEN_EVENT = "writ-cookie-box-open";

function subscribe(callback: () => void) {
  window.addEventListener(CONSENT_EVENT, callback);
  return () => window.removeEventListener(CONSENT_EVENT, callback);
}

const button =
  "inline-flex h-9 items-center justify-center rounded-full px-4 text-sm font-medium transition-colors focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ink";

export function CookieConsent() {
  const t = useTranslations("Cookies");
  const pathname = usePathname();
  // The server renders nothing; the browser reads the cookie after hydration.
  const choice = useSyncExternalStore<Consent | null | undefined>(
    subscribe,
    () => readConsent(document.cookie),
    () => undefined,
  );
  const [reopened, setReopened] = useState(false);

  useEffect(() => {
    const open = () => setReopened(true);
    window.addEventListener(OPEN_EVENT, open);
    return () => window.removeEventListener(OPEN_EVENT, open);
  }, []);

  if (choice === undefined || consentBoxHidden(pathname)) return null;
  if (choice !== null && !reopened) return null;

  const choose = (value: Consent) => {
    document.cookie = consentCookie(value, window.location.protocol === "https:");
    setReopened(false);
    window.dispatchEvent(new Event(CONSENT_EVENT));
  };

  return (
    <section
      aria-labelledby="cookie-box-title"
      data-cookie-box
      className="fixed inset-x-3 bottom-3 z-50 rounded-2xl border border-ink/10 bg-white p-5 text-ink shadow-[0_12px_40px_rgba(0,0,0,0.14)] sm:right-auto sm:bottom-5 sm:left-5 sm:max-w-sm"
    >
      <h2 id="cookie-box-title" className="text-base font-medium">
        {t("title")}
      </h2>
      <p className="mt-2 text-sm leading-relaxed text-ink/70">
        {t.rich("body", {
          policy: (chunks) => (
            <Link href="/cookies" className="underline underline-offset-2 hover:text-ink">
              {chunks}
            </Link>
          ),
        })}
      </p>
      <div className="mt-4 flex flex-wrap gap-2">
        <button type="button" data-cookie-all onClick={() => choose("all")} className={`${button} bg-ink text-white hover:bg-ink-soft/85`}>
          {t("acceptAll")}
        </button>
        <button
          type="button"
          data-cookie-necessary
          onClick={() => choose("necessary")}
          className={`${button} border border-ink/30 hover:border-ink`}
        >
          {t("necessaryOnly")}
        </button>
      </div>
    </section>
  );
}

/** "Cookie settings" in the footer: shows the box again. */
export function CookieSettingsButton({ className = "" }: { className?: string }) {
  const t = useTranslations("Cookies");
  return (
    <button type="button" data-cookie-settings onClick={() => window.dispatchEvent(new Event(OPEN_EVENT))} className={className}>
      {t("settings")}
    </button>
  );
}
