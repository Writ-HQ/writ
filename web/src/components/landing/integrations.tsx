import { useTranslations } from "next-intl";

import { Pill } from "@/components/ui/pill";

import { BrandLogo, type LogoKey } from "./brand-logos";
import { Container, SectionTitle } from "./container";
import { useStart } from "./start";

// What Writ works with: a heading, a sentence and two buttons on the left;
// on the right, the tools as their own logos and names. Those Writ works
// with today and those planned look the same; screen readers hear
// "(planned)" after a planned one. Microsoft sign-in is
// in the sentence, not a tile: Simple Icons no longer carries Microsoft's
// logos. WhatsApp is never listed (decision 0046).

// logo "card": Helcim, which Simple Icons does not carry, as a plain card
// until Helcim's own logo is added from its brand kit.
type Tool = { name: string; logo: LogoKey | "card"; planned?: boolean };

// Brand names as their owners write them, not translated.
const TOOLS: Tool[] = [
  { name: "Facebook", logo: "facebook" },
  { name: "Instagram", logo: "instagram" },
  { name: "Helcim", logo: "card" },
  { name: "Google", logo: "google" },
  { name: "Google Sheets", logo: "googleSheets" },
  { name: "Gmail", logo: "gmail", planned: true },
  { name: "Google Calendar", logo: "googleCalendar", planned: true },
  { name: "Google Drive", logo: "googleDrive", planned: true },
  { name: "Mailchimp", logo: "mailchimp", planned: true },
  { name: "Zapier", logo: "zapier", planned: true },
  { name: "QuickBooks", logo: "quickbooks", planned: true },
  { name: "Zoom", logo: "zoom", planned: true },
  { name: "Calendly", logo: "calendly", planned: true },
  { name: "Dropbox", logo: "dropbox", planned: true },
  { name: "X", logo: "x", planned: true },
];

export function Integrations() {
  const t = useTranslations("Landing.integrations");
  const nav = useTranslations("Landing.nav");
  const start = useStart();
  return (
    <section id="integrations" className="py-24 lg:py-32">
      <Container>
        <div className="grid gap-16 lg:grid-cols-[minmax(0,5fr)_minmax(0,6fr)] lg:items-center lg:gap-20">
          <div>
            <SectionTitle>
              {t("title1")}
              <br />
              <span className="text-ink/45">{t("title2")}</span>
            </SectionTitle>
            <p className="mt-6 max-w-[520px] text-[17px] leading-[26px] text-ink/70">{t("sub")}</p>
            <div className="mt-9 flex flex-wrap gap-3">
              <Pill size="lg" href={start.href}>
                {start.label}
              </Pill>
              <Pill variant="outline" size="lg" href="/demo">
                {nav("demo")}
              </Pill>
            </div>
          </div>

          <div className="lg:-translate-y-2">
            <ul aria-label={t("label")} className="grid grid-cols-2 gap-x-8 gap-y-9 sm:grid-cols-3">
              {TOOLS.map((tool) => (
                <li key={tool.logo} className="flex items-center gap-3 text-ink">
                  <Mark tool={tool} />
                  <span className="text-[19px] leading-tight font-medium tracking-[-0.02em]">
                    {tool.name}
                    {tool.planned && <span className="sr-only"> ({t("planned")})</span>}
                  </span>
                </li>
              ))}
            </ul>
          </div>
        </div>
      </Container>
    </section>
  );
}

function Mark({ tool }: { tool: Tool }) {
  return tool.logo === "card" ? <CardSolid className="size-7 shrink-0" /> : <BrandLogo name={tool.logo} className="size-7 shrink-0" />;
}

/** Times the list repeats in each half of the loop: enough to be wider than the widest screen. */
const REPEAT = Math.max(1, Math.ceil(10 / TOOLS.length));

// The same tools as a moving band, as the home page's hero band: two
// copies of the list slide left forever and pause on hover; the second
// copy is hidden from screen readers. Used in the use-case pages' heroes.
export function IntegrationsBand({ className = "" }: { className?: string }) {
  const t = useTranslations("Landing.integrations");
  const half = Array.from({ length: REPEAT }, () => TOOLS).flat();
  const items = (copy: number) =>
    half.map((tool, i) => (
      <li
        key={`${copy}-${i}`}
        aria-hidden={copy > 0 || i >= TOOLS.length || undefined}
        className="flex shrink-0 items-center gap-3 pr-[80px] whitespace-nowrap text-ink"
      >
        <Mark tool={tool} />
        <span className="text-[22px] font-semibold tracking-[-0.02em]">
          {tool.name}
          {tool.planned && <span className="sr-only"> ({t("planned")})</span>}
        </span>
      </li>
    ));
  return (
    <div className={`group flex min-h-[64px] items-center overflow-hidden [mask-image:linear-gradient(to_right,transparent,black_8%,black_92%,transparent)] ${className}`}>
      <ul aria-label={t("label")} className="animate-marquee flex w-max [animation-duration:70s] group-hover:[animation-play-state:paused]">
        {items(0)}
        {items(1)}
      </ul>
    </div>
  );
}

// A payment card, for Helcim (see Tool above).
function CardSolid({ className }: { className: string }) {
  return (
    <svg viewBox="0 0 24 24" fill="currentColor" aria-hidden="true" focusable="false" className={className}>
      <path d="M2 7a3 3 0 0 1 3-3h14a3 3 0 0 1 3 3v1H2V7Zm0 4h20v6a3 3 0 0 1-3 3H5a3 3 0 0 1-3-3v-6Zm3 4.5a1 1 0 0 0 1 1h4a1 1 0 1 0 0-2H6a1 1 0 0 0-1 1Z" />
    </svg>
  );
}
