import { useId } from "react";

import { LOGO_PATHS, type LogoKey } from "@/components/landing/brand-logos";
import type { Mark } from "@/lib/integrations/catalog";

// The integrations page's logos, in their owners' own colours: the
// one-colour shapes from Simple Icons (see brand-logos.tsx) filled with each
// brand's colour, and the logos that are several colours (Google's,
// Microsoft's, Instagram's) drawn as their owners show them. Like the
// shapes, they are used only to say that Writ works with them, within each
// owner's brand guidelines (checked before launch: docs/before-launch.md).
// Writ's own marks (the API, webhooks) and the stand-ins for brands with
// no logo here (a card for Helcim, a pin for Canada Post) stay ink.

/** Each one-colour brand's colour. */
const COLOUR: Partial<Record<LogoKey, string>> = {
  facebook: "#0866FF",
  x: "#000000",
  zoom: "#0B5CFF",
  calendly: "#006BFF",
  quickbooks: "#2CA01C",
  googleSheets: "#34A853",
  dropbox: "#0061FF",
  zapier: "#FF4F00",
};

const PLAIN: Record<Exclude<Mark, LogoKey>, string> = {
  // A payment card, for Helcim, which Simple Icons does not carry.
  card: "M2 7a3 3 0 0 1 3-3h14a3 3 0 0 1 3 3v1H2V7Zm0 4h20v6a3 3 0 0 1-3 3H5a3 3 0 0 1-3-3v-6Zm3 4.5a1 1 0 0 0 1 1h4a1 1 0 1 0 0-2H6a1 1 0 0 0-1 1Z",
  // Microsoft's four squares; their colours are drawn in BrandMark.
  microsoft: "M1 1h10.5v10.5H1zM12.5 1H23v10.5H12.5zM1 12.5h10.5V23H1zM12.5 12.5H23V23H12.5z",
  // Angle brackets, for the API.
  code: "M8.7 5.3a1 1 0 0 1 0 1.4L3.4 12l5.3 5.3a1 1 0 1 1-1.4 1.4l-6-6a1 1 0 0 1 0-1.4l6-6a1 1 0 0 1 1.4 0Zm6.6 0a1 1 0 0 1 1.4 0l6 6a1 1 0 0 1 0 1.4l-6 6a1 1 0 1 1-1.4-1.4l5.3-5.3-5.3-5.3a1 1 0 0 1 0-1.4Z",
  // Three joined dots, for webhooks.
  webhook: "M12 2a4 4 0 0 1 1.9 7.52l2.66 4.6A4 4 0 1 1 15 21.46a1 1 0 0 1 .17-1.99A2 2 0 1 0 14.72 15l-3.5-6.05a1 1 0 0 1 .5-1.44A2 2 0 1 0 9.5 6.3a1 1 0 1 1-1.86-.73A4 4 0 0 1 12 2ZM6 14a1 1 0 0 1 0 2 2 2 0 1 0 2 2 1 1 0 0 1 1-1h6.2a1 1 0 1 1 0 2H8.9A4 4 0 1 1 6 14Z",
  // A map pin, for Canada Post's address lookup.
  pin: "M12 2a8 8 0 0 1 8 8c0 5.4-6.3 11.2-7.4 12.1a1 1 0 0 1-1.2 0C10.3 21.2 4 15.4 4 10a8 8 0 0 1 8-8Zm0 5a3 3 0 1 0 0 6 3 3 0 0 0 0-6Z",
};

const svg = { "aria-hidden": true, focusable: false } as const;

export function BrandMark({ mark, className }: { mark: Mark; className: string }) {
  const id = useId();
  switch (mark) {
    case "google":
      return (
        <svg viewBox="0 0 48 48" className={className} {...svg}>
          <path fill="#EA4335" d="M24 9.5c3.54 0 6.71 1.22 9.21 3.6l6.85-6.85C35.9 2.38 30.47 0 24 0 14.62 0 6.51 5.38 2.56 13.22l7.98 6.19C12.43 13.72 17.74 9.5 24 9.5z" />
          <path fill="#4285F4" d="M46.98 24.55c0-1.57-.15-3.09-.38-4.55H24v9.02h12.94c-.58 2.96-2.26 5.48-4.78 7.18l7.73 6c4.51-4.18 7.09-10.36 7.09-17.65z" />
          <path fill="#FBBC05" d="M10.53 28.59c-.48-1.45-.76-2.99-.76-4.59s.27-3.14.76-4.59l-7.98-6.19C.92 16.46 0 20.12 0 24c0 3.88.92 7.54 2.56 10.78l7.97-6.19z" />
          <path fill="#34A853" d="M24 48c6.48 0 11.93-2.13 15.89-5.81l-7.73-6c-2.15 1.45-4.92 2.3-8.16 2.3-6.26 0-11.57-4.22-13.47-9.91l-7.98 6.19C6.51 42.62 14.62 48 24 48z" />
        </svg>
      );
    case "gmail":
      return (
        <svg viewBox="52 42 88 66" className={className} {...svg}>
          <path fill="#4285F4" d="M58 108h14V74L52 59v43c0 3.32 2.69 6 6 6" />
          <path fill="#34A853" d="M120 108h14c3.32 0 6-2.69 6-6V59l-20 15" />
          <path fill="#FBBC04" d="M120 48v26l20-15v-8c0-7.42-8.47-11.65-14.4-7.2" />
          <path fill="#EA4335" d="M72 74V48l24 18 24-18v26L96 92" />
          <path fill="#C5221F" d="M52 51v8l20 15V48l-5.6-4.2c-5.94-4.45-14.4-.22-14.4 7.2" />
        </svg>
      );
    case "googleDrive":
      return (
        <svg viewBox="0 0 87.3 78" className={className} {...svg}>
          <path fill="#0066DA" d="m6.6 66.85 3.85 6.65c.8 1.4 1.95 2.5 3.3 3.3l13.75-23.8h-27.5c0 1.55.4 3.1 1.2 4.5z" />
          <path fill="#00AC47" d="m43.65 25-13.75-23.8c-1.35.8-2.5 1.9-3.3 3.3l-25.4 44a9.06 9.06 0 0 0 -1.2 4.5h27.5z" />
          <path fill="#EA4335" d="m73.55 76.8c1.35-.8 2.5-1.9 3.3-3.3l1.6-2.75 7.65-13.25c.8-1.4 1.2-2.95 1.2-4.5h-27.502l5.852 11.5z" />
          <path fill="#00832D" d="m43.65 25 13.75-23.8c-1.35-.8-2.9-1.2-4.5-1.2h-18.5c-1.6 0-3.15.45-4.5 1.2z" />
          <path fill="#2684FC" d="m59.8 53h-32.3l-13.75 23.8c1.35.8 2.9 1.2 4.5 1.2h50.8c1.6 0 3.15-.45 4.5-1.2z" />
          <path fill="#FFBA00" d="m73.4 26.5-12.7-22c-.8-1.4-1.95-2.5-3.3-3.3l-13.75 23.8 16.15 28h27.45c0-1.55-.4-3.1-1.2-4.5z" />
        </svg>
      );
    case "googleCalendar":
      return (
        <svg viewBox="0 0 200 200" className={className} {...svg}>
          <path fill="#FFFFFF" d="M47.368 47.368h105.264v105.264H47.368z" />
          <path fill="#4285F4" d="M152.632 0H15.789A15.79 15.79 0 0 0 0 15.789v136.843h47.368V47.368h105.264z" />
          <path fill="#1967D2" d="M200 47.368V15.79A15.79 15.79 0 0 0 184.211 0h-31.579v47.368z" />
          <path fill="#FBBC04" d="M200 47.368h-47.368v105.264H200z" />
          <path fill="#34A853" d="M152.632 152.632H47.368V200h105.264z" />
          <path fill="#188038" d="M0 152.632v31.578A15.79 15.79 0 0 0 15.789 200h31.579v-47.368z" />
          <path fill="#EA4335" d="M152.632 200 200 152.632h-47.368z" />
          <text x="100" y="124" textAnchor="middle" fontFamily="Arial, Helvetica, sans-serif" fontSize="66" fontWeight="700" fill="#4285F4">
            31
          </text>
        </svg>
      );
    case "microsoft":
      return (
        <svg viewBox="0 0 24 24" className={className} {...svg}>
          <path fill="#F25022" d="M1 1h10.5v10.5H1z" />
          <path fill="#7FBA00" d="M12.5 1H23v10.5H12.5z" />
          <path fill="#00A4EF" d="M1 12.5h10.5V23H1z" />
          <path fill="#FFB900" d="M12.5 12.5H23V23H12.5z" />
        </svg>
      );
    case "instagram":
      return (
        <svg viewBox="0 0 24 24" className={className} {...svg}>
          <defs>
            <radialGradient id={id} cx="30%" cy="107%" r="150%">
              <stop offset="0" stopColor="#FDF497" />
              <stop offset="0.05" stopColor="#FDF497" />
              <stop offset="0.45" stopColor="#FD5949" />
              <stop offset="0.6" stopColor="#D6249F" />
              <stop offset="0.9" stopColor="#285AEB" />
            </radialGradient>
          </defs>
          <path fill={`url(#${id})`} d={LOGO_PATHS.instagram} />
        </svg>
      );
    case "mailchimp":
      // Freddie in black on Mailchimp's yellow, as its own icon shows him.
      return (
        <svg viewBox="0 0 24 24" className={className} {...svg}>
          <rect width="24" height="24" rx="6" fill="#FFE01B" />
          <path fill="#241C15" transform="translate(4 4) scale(0.6667)" d={LOGO_PATHS.mailchimp} />
        </svg>
      );
  }
  if (mark in PLAIN) {
    return (
      <svg viewBox="0 0 24 24" fill="currentColor" className={`text-ink ${className}`} {...svg}>
        <path d={PLAIN[mark as keyof typeof PLAIN]} />
      </svg>
    );
  }
  const key = mark as LogoKey;
  return (
    <svg viewBox="0 0 24 24" fill={COLOUR[key] ?? "currentColor"} className={className} {...svg}>
      <path d={LOGO_PATHS[key]} />
    </svg>
  );
}
