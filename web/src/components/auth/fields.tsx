"use client";

import { useTranslations } from "next-intl";
import { useState } from "react";

/** The site's text inputs (waitlist and contact forms). */
export const inputStyle =
  "h-11 w-full rounded-[10px] border border-line bg-white px-3.5 text-[15px] outline-none transition-shadow placeholder:text-faint focus:border-ink focus:ring-3 focus:ring-ink/10";

// "Continue with Google" and "Continue with Facebook", above the button
// that continues to Writ's sign-in page. Both companies allow their marks on sign-in buttons that follow
// their branding guidelines: the full-colour Google "G" on a white button
// with the words "Continue with Google", and the Facebook "f" logo with
// "Continue with Facebook". Keep the marks unaltered.
// Not connected yet: in Zitadel these become identity providers.
export function SocialLogin() {
  const t = useTranslations("Auth");
  const [tried, setTried] = useState(false);
  const button =
    "flex h-11 w-full items-center justify-center gap-3 rounded-full border border-line bg-white text-[15px] font-medium transition-colors hover:bg-panel focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ink";

  return (
    <div>
      <div className="grid gap-3">
        <button type="button" className={button} onClick={() => setTried(true)}>
          <GoogleMark className="size-[18px]" />
          {t("social.google")}
        </button>
        <button type="button" className={button} onClick={() => setTried(true)}>
          <FacebookMark className="size-5" />
          {t("social.facebook")}
        </button>
      </div>
      {tried && (
        <p role="status" className="mt-3 text-center text-[13px] text-muted">
          {t("notConnected")}
        </p>
      )}
      <div className="my-6 flex items-center gap-3 text-[13px] text-muted">
        <span className="h-px flex-1 bg-line" />
        {t("social.or")}
        <span className="h-px flex-1 bg-line" />
      </div>
    </div>
  );
}

function GoogleMark({ className }: { className?: string }) {
  return (
    <svg viewBox="0 0 48 48" className={className} aria-hidden="true">
      <path fill="#EA4335" d="M24 9.5c3.54 0 6.71 1.22 9.21 3.6l6.85-6.85C35.9 2.38 30.47 0 24 0 14.62 0 6.51 5.38 2.56 13.22l7.98 6.19C12.43 13.72 17.74 9.5 24 9.5z" />
      <path fill="#4285F4" d="M46.98 24.55c0-1.57-.15-3.09-.38-4.55H24v9.02h12.94c-.58 2.96-2.26 5.48-4.78 7.18l7.73 6c4.51-4.18 7.09-10.36 7.09-17.65z" />
      <path fill="#FBBC05" d="M10.53 28.59c-.48-1.45-.76-2.99-.76-4.59s.27-3.14.76-4.59l-7.98-6.19C.92 16.46 0 20.12 0 24c0 3.88.92 7.54 2.56 10.78l7.97-6.19z" />
      <path fill="#34A853" d="M24 48c6.48 0 11.93-2.13 15.89-5.81l-7.73-6c-2.15 1.45-4.92 2.3-8.16 2.3-6.26 0-11.57-4.22-13.47-9.91l-7.98 6.19C6.51 42.62 14.62 48 24 48z" />
    </svg>
  );
}

function FacebookMark({ className }: { className?: string }) {
  return (
    <svg viewBox="0 0 24 24" className={className} aria-hidden="true">
      <path
        fill="#0866FF"
        d="M24 12.073c0-6.627-5.373-12-12-12s-12 5.373-12 12c0 5.99 4.388 10.954 10.125 11.854v-8.385H7.078v-3.47h3.047V9.43c0-3.007 1.792-4.669 4.533-4.669 1.312 0 2.686.235 2.686.235v2.953H15.83c-1.491 0-1.956.925-1.956 1.874v2.25h3.328l-.532 3.47h-2.796v8.385C19.612 23.027 24 18.062 24 12.073z"
      />
    </svg>
  );
}
