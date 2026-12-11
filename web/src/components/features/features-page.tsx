import { useTranslations } from "next-intl";
import type { ComponentType, ReactNode } from "react";

import { Container } from "@/components/landing/container";
import { EmailBurst } from "@/components/landing/illustrations";
import { SocialPanel } from "@/components/landing/live-mocks";
import { useStart } from "@/components/landing/start";
import { Check } from "@/components/ui/icons";
import { WritMark } from "@/components/ui/logo";
import { Pill } from "@/components/ui/pill";

import { CardGrid } from "./card-grid";

// The features page: a sky with the page's title, a grid of numbered
// cards, two features shown larger, a comparison with a spreadsheet, and
// a closing card.
export function FeaturesPage() {
  return (
    <main>
      <Hero />
      <CardGrid />
      <Spotlight feature="email" Picture={EmailBurst} sky="bg-dawn" />
      <Spotlight feature="social" Picture={SocialPanel} sky="bg-lavender" flip />
      <Compared />
      <ClosingCard />
    </main>
  );
}

// Pulled up by the navbar's height, so the sky runs behind it.
function Hero() {
  const t = useTranslations("Features");
  return (
    <section className="-mt-16 bg-[linear-gradient(#b5daee_0%,#d3e9f5_40%,#fdf1e7_76%,#ffffff_100%)] pt-16">
      <Container className="flex flex-col items-center pt-20 pb-24 text-center lg:pt-24 lg:pb-28">
        <p className="inline-flex h-8 items-center gap-2 rounded-full bg-white/60 pr-3.5 pl-2.5 text-[13px] font-medium">
          <WritMark className="h-2.5 w-auto" />
          {t("badge")}
        </p>
        <h1 className="mt-6 max-w-[920px] text-[44px] leading-[1.03] font-normal tracking-[-0.04em] text-balance sm:text-[60px] lg:text-[76px]">{t("title")}</h1>
        <p className="mt-6 max-w-[600px] text-lg leading-7 text-balance text-ink/65">{t("subtitle")}</p>
        <Actions className="mt-9" />
      </Container>
    </section>
  );
}

function Actions({ className }: { className: string }) {
  const nav = useTranslations("Landing.nav");
  const start = useStart();
  return (
    <div className={`flex flex-wrap justify-center gap-3 ${className}`}>
      <Pill size="lg" href={start.href}>
        {start.label}
      </Pill>
      <Pill variant="solid-inverse" size="lg" href="/contact" className="ring-1 ring-ink/10">
        {nav("demo")}
      </Pill>
    </div>
  );
}

// A feature shown larger: its moving picture on one side, what it does on
// the other.
function Spotlight({ feature, Picture, sky, flip = false }: { feature: "email" | "social"; Picture: ComponentType; sky: string; flip?: boolean }) {
  const t = useTranslations(`Landing.features.${feature}`);
  const more = useTranslations("Features.spotlight");
  return (
    <section id={feature} className="scroll-mt-16 py-12 lg:py-20">
      <Container className="grid items-center gap-10 lg:grid-cols-2 lg:gap-16">
        <div aria-hidden="true" className={`${sky} relative h-[360px] overflow-hidden rounded-[24px] sm:h-[500px] ${flip ? "lg:order-2" : ""}`}>
          <Picture />
        </div>
        <div>
          <p className="text-sm leading-[21px] font-medium text-accent">{t("eyebrow")}</p>
          <h2 className="mt-3 max-w-[560px] text-[30px] leading-[1.1] font-normal tracking-[-0.03em] text-balance sm:text-[36px]">{t("title")}</h2>
          <p className="mt-4 max-w-[500px] text-[17px] leading-[27px] text-ink/65">{more(feature)}</p>
          <ul className="mt-6 max-w-[540px] space-y-3">
            {(["b1", "b2", "b3"] as const).map((b) => (
              <li key={b} className="flex gap-3 text-[15.5px] leading-[23px]">
                <Tick />
                {t(b)}
              </li>
            ))}
          </ul>
        </div>
      </Container>
    </section>
  );
}

function Tick({ children }: { children?: ReactNode }) {
  return (
    <span className="mt-px inline-flex size-[22px] shrink-0 items-center justify-center rounded-full bg-accent-soft text-accent">
      <Check strokeWidth={2.25} className="size-3" aria-hidden="true" />
      {children}
    </span>
  );
}

// "no": a spreadsheet does not do it; "hand": only if someone does it.
const COMPARED = [
  { key: "r1", sheet: "yes" },
  { key: "r2", sheet: "hand" },
  { key: "r3", sheet: "hand" },
  { key: "r4", sheet: "no" },
  { key: "r5", sheet: "no" },
  { key: "r6", sheet: "no" },
  { key: "r7", sheet: "no" },
] as const;

// What a spreadsheet does and what Writ does, in a table.
function Compared() {
  const t = useTranslations("Features.compared");
  const yes = <Tick><span className="sr-only">{t("yes")}</span></Tick>;
  return (
    <section className="py-12 lg:py-20">
      <Container>
        <p className="text-sm leading-[21px] font-medium text-accent">{t("eyebrow")}</p>
        <h2 className="mt-3 max-w-[720px] text-[36px] leading-[1.06] font-normal tracking-[-0.035em] text-balance sm:text-[48px]">{t("title")}</h2>
        <p className="mt-4 max-w-[720px] text-[17.5px] leading-[27px] text-ink/65">{t("intro")}</p>
        <div className="relative mt-10 overflow-hidden rounded-[24px] ring-1 ring-ink/[0.08] ring-inset">
          <table className="w-full text-left text-[15px] leading-[22px]">
            <thead className="bg-chrome/60 text-[13px]">
              <tr>
                <th scope="col" className="px-4 py-4 font-medium sm:px-6">
                  <span className="sr-only">{t("what")}</span>
                </th>
                <th scope="col" className="w-[88px] py-4 text-center font-medium sm:w-[140px]">{t("sheet")}</th>
                <th scope="col" className="w-[64px] py-4 pr-2 text-center font-medium text-accent sm:w-[140px] sm:pr-6">Writ</th>
              </tr>
            </thead>
            <tbody>
              {COMPARED.map(({ key, sheet }) => (
                <tr key={key} className="border-t border-ink/[0.07]">
                  <th scope="row" className="px-4 py-[15px] font-normal text-ink/80 sm:px-6">{t(key)}</th>
                  <td className="text-center text-[13.5px] text-ink/55">
                    {sheet === "yes" ? yes : sheet === "hand" ? t("hand") : <><span aria-hidden="true">–</span><span className="sr-only">{t("no")}</span></>}
                  </td>
                  <td className="pr-2 text-center sm:pr-6">{yes}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      </Container>
    </section>
  );
}

// The last word: a rounded sky with rings around the mark.
function ClosingCard() {
  const t = useTranslations("Features.closing");
  return (
    <section className="pt-8 pb-24 lg:pt-12 lg:pb-32">
      <Container>
        <div className="relative isolate overflow-hidden rounded-[32px] bg-[linear-gradient(#a9d4ec_0%,#d3e9f5_50%,#fdf1e7_100%)] px-6 py-16 text-center lg:py-20">
          <div aria-hidden="true" className="absolute top-[108px] left-1/2 -z-10 lg:top-[124px]">
            {[220, 340, 470, 610].map((size) => (
              <span key={size} style={{ width: size, height: size }} className="absolute -translate-x-1/2 -translate-y-1/2 rounded-full border border-white/70" />
            ))}
          </div>
          <span aria-hidden="true" className="mx-auto flex size-[88px] items-center justify-center rounded-[24px] bg-white shadow-[0_16px_32px_-12px_rgb(24_39_75/0.25)]">
            <WritMark className="h-8 w-auto" />
          </span>
          <h2 className="mx-auto mt-8 max-w-[680px] text-[36px] leading-[1.06] font-normal tracking-[-0.035em] text-balance sm:text-[48px]">{t("title")}</h2>
          <p className="mx-auto mt-4 max-w-[460px] text-[17px] leading-[26px] text-balance text-ink/65">{t("body")}</p>
          <Actions className="mt-8" />
        </div>
      </Container>
    </section>
  );
}
