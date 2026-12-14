import { useTranslations } from "next-intl";

import { Pill } from "@/components/ui/pill";
import { Link } from "@/i18n/navigation";

import { Container, SectionTitle } from "./container";
import { useStart } from "./start";

type Key = "offices" | "campaigns" | "advocacy" | "charities" | "businesses";

// Who Writ is for, as a row of tall cards: each a sky with its title at the
// top and a few words at the foot, and nothing else. On large screens the
// row fills the content width, its right edge level with the button
// above, and each card overlaps the one before it; hovering one moves the
// cards after it right, uncovering it, while the cards before it stay put.
// Smaller screens scroll the row sideways. Each card opens its kind's
// use-case page, which shows the same row without itself. Cards rather
// than customer quotes: there are no customers yet, and no quote is
// invented.
export function BuiltFor() {
  const t = useTranslations("Landing.builtFor");
  const start = useStart();

  return (
    <section id="built-for" className="py-28 sm:py-36">
      <Container>
        <div className="flex flex-col items-start gap-8 sm:flex-row sm:items-end sm:justify-between">
          <SectionTitle className="max-w-[640px]">
            {t("title1")}
            <br />
            {t("title2")}
          </SectionTitle>
          <Pill variant="outline" size="feature" href={start.href}>
            {start.label}
          </Pill>
        </div>

        <BuiltForCards grainy className="mt-14" />
      </Container>
    </section>
  );
}

const CARDS: { key: Key; sky: string; grain: string }[] = [
  { key: "offices", sky: "bg-sage", grain: "bg-grain-sage" },
  { key: "campaigns", sky: "bg-sky", grain: "bg-grain-1" },
  { key: "advocacy", sky: "bg-lavender", grain: "bg-grain-violet" },
  { key: "charities", sky: "bg-dawn", grain: "bg-grain-sand" },
  { key: "businesses", sky: "bg-haze", grain: "bg-grain-slate" },
];

/**
 * The row of sky cards, each linking to its use-case page; `except` leaves
 * one out, and `grainy` swaps the pastel skies for deeper grainy ones, as
 * strong as the use-case pages' feature cards, each kind keeping its own hue.
 */
export function BuiltForCards({ except, grainy = false, className = "" }: { except?: Key; grainy?: boolean; className?: string }) {
  const t = useTranslations("Landing.builtFor");
  return (
    <div className={`-mx-5 flex snap-x snap-mandatory scroll-px-5 overflow-x-auto px-5 [scrollbar-width:none] sm:-mx-8 sm:scroll-px-8 sm:px-8 xl:mx-0 xl:overflow-visible xl:px-0 [&::-webkit-scrollbar]:hidden ${className}`}>
      {CARDS.filter(({ key }) => key !== except).map(({ key, sky, grain }, i) => (
        <Link
          key={key}
          href={`/use-cases/${key}`}
          className={`${grainy ? grain : sky} peer relative flex h-[400px] w-[80vw] max-w-[320px] shrink-0 snap-start flex-col overflow-hidden transition-transform duration-500 ease-[cubic-bezier(0.22,1,0.36,1)] not-first:-ml-6 motion-reduce:transition-none sm:h-[420px] sm:w-[330px] sm:max-w-none xl:w-auto xl:min-w-0 xl:flex-1 xl:shrink xl:not-first:-ml-10 xl:peer-hover:translate-x-8`}
          style={{ zIndex: i + 1 }}
        >
          <h3 className="relative px-7 pt-8 xl:pr-14 text-[32px] leading-none tracking-[-0.035em] sm:text-[36px] xl:text-[28px]">{t(`${key}.title`)}</h3>
          <p className={`relative mt-auto min-h-[calc(3lh+2rem)] ${except ? "" : "xl:min-h-[calc(4lh+2rem)]"} px-7 pb-8 text-[19px] leading-[25px] xl:pr-14 xl:text-[17px] xl:leading-[23px] tracking-[-0.01em] text-ink/80`}>{t(`${key}.desc`)}</p>
        </Link>
      ))}
    </div>
  );
}
