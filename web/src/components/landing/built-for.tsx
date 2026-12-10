import { useTranslations } from "next-intl";

import { Pill } from "@/components/ui/pill";

import { Container, SectionTitle } from "./container";
import { useStart } from "./start";

type Key = "candidates" | "ridings" | "offices" | "advocacy";

// Who Writ is for, as a row of tall cards: each a sky with its title at the
// top and a few words at the foot, and nothing else. A card can set its
// own line breaks (cardTitle, with a newline) apart from the menus' title. On large screens the
// row fills the content width, its right edge level with the button
// above, and each card overlaps the one before it; hovering one moves the
// cards after it right, uncovering it, while the cards before it stay put.
// Smaller screens scroll the row sideways. Cards rather than customer
// quotes: there are no customers yet, and no quote is invented.
export function BuiltFor() {
  const t = useTranslations("Landing.builtFor");
  const start = useStart(t("cta"));
  const cards: { key: Key; sky: string }[] = [
    { key: "candidates", sky: "bg-sky" },
    { key: "ridings", sky: "bg-dawn" },
    { key: "offices", sky: "bg-sage" },
    { key: "advocacy", sky: "bg-lavender" },
  ];

  return (
    <section id="built-for" className="py-28 sm:py-36">
      <Container>
        <div className="flex flex-col gap-8 sm:flex-row sm:items-end sm:justify-between">
          <SectionTitle className="max-w-[640px]">
            {t("title1")}
            <br />
            {t("title2")}
          </SectionTitle>
          <Pill variant="outline" size="feature" href={start.href}>
            {start.label}
          </Pill>
        </div>

        <div className="-mx-5 mt-14 flex snap-x snap-mandatory scroll-px-5 overflow-x-auto px-5 [scrollbar-width:none] sm:-mx-8 sm:scroll-px-8 sm:px-8 lg:mx-0 lg:overflow-visible lg:px-0 [&::-webkit-scrollbar]:hidden">
          {cards.map(({ key, sky }, i) => (
            <article
              key={key}
              className={`${sky} peer relative flex h-[400px] w-[80vw] max-w-[320px] shrink-0 snap-start flex-col overflow-hidden transition-transform duration-500 ease-[cubic-bezier(0.22,1,0.36,1)] not-first:-ml-6 motion-reduce:transition-none sm:h-[420px] sm:w-[330px] sm:max-w-none lg:w-auto lg:min-w-0 lg:flex-1 lg:shrink lg:not-first:-ml-10 lg:peer-hover:translate-x-8`}
              style={{ zIndex: i + 1 }}
            >
              <h3 className="px-7 pt-8 text-[32px] leading-none tracking-[-0.035em] whitespace-pre-line sm:text-[36px]">
                {key === "ridings" ? t("ridings.cardTitle") : t(`${key}.title`)}
              </h3>
              <p className="mt-auto px-7 pb-8 text-[19px] leading-[25px] tracking-[-0.01em] text-ink/80">{t(`${key}.desc`)}</p>
            </article>
          ))}
        </div>
      </Container>
    </section>
  );
}
