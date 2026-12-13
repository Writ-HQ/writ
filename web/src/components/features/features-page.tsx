import { useTranslations } from "next-intl";
import type { ReactNode } from "react";

import { Container } from "@/components/landing/container";
import { FluidDashboard } from "@/components/landing/fluid-dashboard";
import { Closing } from "@/components/landing/sections";
import { useStart } from "@/components/landing/start";
import { Check } from "@/components/ui/icons";
import { WritMark } from "@/components/ui/logo";
import { Pill } from "@/components/ui/pill";

import { CardGrid } from "./card-grid";

// The features page: a sky with the page's title, a grid of numbered
// cards, six core screens as they really look, a comparison with other CRMs, and
// the landing page's closing band.
export function FeaturesPage() {
  return (
    <main>
      <Hero />
      <CardGrid />
      <Screens />
      <Compared />
      <Closing />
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

// A feature shown larger: its picture on one side, what it does on
// the other.
const SCREENS = ["contacts", "casework", "email", "inbox", "events", "tasks"] as const;
const SKIES = ["bg-sky", "bg-sage", "bg-dawn", "bg-lavender", "bg-haze", "bg-sky"];

// Writ's core screens, each as it really looks: the app's own view with
// fictional data (/[locale]/preview/<screen>), full width on a sky, and
// what it does underneath.
function Screens() {
  const t = useTranslations("Features.screens");
  return (
    <section id="screens" className="scroll-mt-16 py-12 lg:py-20">
      <Container>
        <p className="text-sm leading-[21px] font-medium text-accent">{t("eyebrow")}</p>
        <h2 className="mt-3 max-w-[720px] text-[30px] leading-[1.1] font-normal tracking-[-0.03em] text-balance sm:text-[44px] sm:leading-[1.05]">{t("title")}</h2>
        <div className="mt-14 divide-y divide-black/[0.06]">
          {SCREENS.map((key, i) => (
            <article key={key} id={key} className="scroll-mt-20 py-20 first:pt-0 last:pb-0 lg:py-32">
              <div aria-hidden="true" className={`${SKIES[i]} rounded-[24px] p-3 sm:p-8 lg:p-14`}>
                <div className="mx-auto max-w-[1180px]">
                  <FluidDashboard path={`/preview/${key}`} />
                </div>
              </div>
              <div className="mt-10 grid gap-8 lg:grid-cols-2 lg:gap-16">
                <div>
                  <p className="text-sm leading-[21px] font-medium text-accent">{t(`${key}.eyebrow`)}</p>
                  <h3 className="mt-3 max-w-[560px] text-[30px] leading-[1.1] font-normal tracking-[-0.03em] text-balance sm:text-[36px]">{t(`${key}.title`)}</h3>
                </div>
                <div>
                  <p className="max-w-[560px] text-[17px] leading-[27px] text-ink/65">{t(`${key}.body`)}</p>
                  <ul className="mt-6 max-w-[560px] space-y-3">
                    {(["b1", "b2", "b3"] as const).map((b) => (
                      <li key={b} className="flex gap-3 text-[15.5px] leading-[23px]">
                        <Tick />
                        {t(`${key}.${b}`)}
                      </li>
                    ))}
                  </ul>
                </div>
              </div>
            </article>
          ))}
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

// What CRMs in general do, without naming any. "varies": some do, some
// don't; "addon": usually bought or set up separately; "rarely": few do.
const COMPARED = [
  { key: "r1", others: "yes" },
  { key: "r2", others: "addon" },
  { key: "r3", others: "varies" },
  { key: "r4", others: "varies" },
  { key: "r5", others: "varies" },
  { key: "r6", others: "addon" },
  { key: "r7", others: "rarely" },
] as const;

// What other CRMs do and what Writ does, in a table.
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
                <th scope="col" className="w-[88px] py-4 text-center font-medium sm:w-[140px]">{t("others")}</th>
                <th scope="col" className="w-[64px] py-4 pr-2 text-center font-medium text-accent sm:w-[140px] sm:pr-6">Writ</th>
              </tr>
            </thead>
            <tbody>
              {COMPARED.map(({ key, others }) => (
                <tr key={key} className="border-t border-ink/[0.07]">
                  <th scope="row" className="px-4 py-[15px] font-normal text-ink/80 sm:px-6">{t(key)}</th>
                  <td className="text-center text-[13.5px] text-ink/55">
                    {others === "yes" ? yes : t(others)}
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
