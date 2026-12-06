"use client";

import { useTranslations } from "next-intl";
import { useCallback, useEffect, useRef, useState, type ComponentType, type SVGProps } from "react";

import { BriefcaseSolid, BuildingSolid, ChatSolid, UsersSolid } from "@/components/ui/icons";
import { Pill } from "@/components/ui/pill";

import { Container, SectionTitle } from "./container";

type Key = "candidates" | "ridings" | "offices" | "advocacy";
type IconType = ComponentType<SVGProps<SVGSVGElement>>;

// Who Writ is for, as a row of tall cards that runs off the right edge and
// scrolls sideways: each a sky with its title and a line on top, and a
// large frosted tile with that team's icon in the middle. Each card
// overlaps the one before it a little; on large screens, hovering one
// moves the cards after it right, uncovering it, and lifts and tilts its
// tile. The cards before it stay put. Cards rather than customer quotes: there are no customers
// yet, and no quote is invented.
export function BuiltFor() {
  const t = useTranslations("Landing.builtFor");
  const scroller = useRef<HTMLDivElement>(null);
  const [edge, setEdge] = useState({ start: true, end: false });

  const measure = useCallback(() => {
    const el = scroller.current;
    if (!el) return;
    setEdge({ start: el.scrollLeft <= 4, end: el.scrollLeft + el.clientWidth >= el.scrollWidth - 4 });
  }, []);
  useEffect(() => {
    measure();
    window.addEventListener("resize", measure);
    return () => window.removeEventListener("resize", measure);
  }, [measure]);

  const move = (dir: 1 | -1) => {
    const el = scroller.current;
    const cards = el?.querySelectorAll("article");
    if (!el || !cards || cards.length < 2) return;
    // One step is the distance between two cards, which overlap.
    const step = cards[1]!.getBoundingClientRect().left - cards[0]!.getBoundingClientRect().left;
    el.scrollBy({ left: dir * step, behavior: "smooth" });
  };

  const cards: { key: Key; sky: string; icon: IconType }[] = [
    { key: "candidates", sky: "bg-sky", icon: UsersSolid },
    { key: "ridings", sky: "bg-dawn", icon: BuildingSolid },
    { key: "offices", sky: "bg-sage", icon: BriefcaseSolid },
    { key: "advocacy", sky: "bg-lavender", icon: ChatSolid },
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
          <Pill variant="outline" size="feature" href="/waitlist">
            {t("cta")}
          </Pill>
        </div>
      </Container>

      {/* The cards start at the content's left edge and run off the right. */}
      <div
        ref={scroller}
        onScroll={measure}
        className="mt-14 flex snap-x snap-mandatory overflow-x-auto scroll-smooth [scrollbar-width:none] [&::-webkit-scrollbar]:hidden"
        style={{ paddingInline: "max(1.25rem, calc((100vw - 1440px) / 2 + 4rem))", scrollPaddingInline: "max(1.25rem, calc((100vw - 1440px) / 2 + 4rem))" }}
      >
        {cards.map(({ key, sky, icon: Icon }, i) => (
          <article
            key={key}
            className={`${sky} group peer relative flex h-[520px] w-[80vw] max-w-[320px] shrink-0 snap-start flex-col overflow-hidden rounded-[12px] transition-transform duration-500 ease-[cubic-bezier(0.22,1,0.36,1)] not-first:-ml-4 motion-reduce:transition-none sm:h-[560px] sm:w-[330px] sm:max-w-none lg:w-[360px] lg:not-first:-ml-6 lg:peer-hover:translate-x-6`}
            style={{ zIndex: i + 1 }}
          >
            <div className="px-7 pt-8">
              <h3 className="text-[32px] leading-none tracking-[-0.035em] sm:text-[36px]">{t(`${key}.title`)}</h3>
              <p className="mt-3 text-[15px] leading-snug text-ink/75">{t(`${key}.desc`)}</p>
            </div>
            <div aria-hidden="true" className="flex min-h-0 flex-1 items-center justify-center pb-6">
              {/* A frosted tile: white glass over the sky, a hairline of
                  light on its edge, the icon in ink. */}
              <span className="flex size-[148px] items-center justify-center rounded-[40px] bg-white/55 shadow-[0_24px_60px_-18px_rgb(24_39_75/0.35),inset_0_1px_0_rgb(255_255_255/0.9)] ring-1 ring-white/70 backdrop-blur-md transition-transform duration-500 ease-[cubic-bezier(0.22,1,0.36,1)] group-hover:-translate-y-2 group-hover:-rotate-6 motion-reduce:transition-none">
                <Icon className="size-[64px] text-ink" />
              </span>
            </div>
          </article>
        ))}
      </div>

      <Container>
        <div className="mt-6 flex justify-end gap-3">
          <ArrowButton label={t("previous")} disabled={edge.start} onClick={() => move(-1)} flip />
          <ArrowButton label={t("next")} disabled={edge.end} onClick={() => move(1)} />
        </div>
      </Container>
    </section>
  );
}

function ArrowButton({ label, disabled, onClick, flip }: { label: string; disabled: boolean; onClick: () => void; flip?: boolean }) {
  return (
    <button
      type="button"
      aria-label={label}
      disabled={disabled}
      onClick={onClick}
      className="flex size-11 items-center justify-center rounded-full border border-ink/15 text-ink transition-colors hover:bg-panel disabled:cursor-default disabled:text-ink/25 disabled:hover:bg-transparent"
    >
      <svg viewBox="0 0 16 16" className={`size-4 ${flip ? "rotate-180" : ""}`} fill="none" stroke="currentColor" strokeWidth="1.6" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
        <path d="M3 8h10M9 4l4 4-4 4" />
      </svg>
    </button>
  );
}

