"use client";

import { useTranslations } from "next-intl";
import { useCallback, useEffect, useRef, useState, type ComponentType, type ReactNode } from "react";

import { Check } from "@/components/ui/icons";
import { Pill } from "@/components/ui/pill";

import { BrandLogo } from "./brand-logos";
import { Container, SectionTitle } from "./container";
import { Avatar, people } from "./mocks";

type Key = "candidates" | "ridings" | "offices" | "advocacy";

// Who Writ is for, as a row of tall cards that runs off the right edge and
// scrolls sideways: each a sky with its title and a line on top, and below
// an object from that team's day, drawn in code: a canvass clipboard, a
// membership card, a reply letter, a phone. Each card overlaps the one
// before it a little; on large screens, hovering one moves the cards after
// it right, uncovering it, and lifts its object. The cards before it stay
// put. Every name, place and number is fictional. Cards rather than customer quotes: there are no customers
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

  const cards: { key: Key; sky: string; Scene: ComponentType }[] = [
    { key: "candidates", sky: "bg-sky", Scene: Clipboard },
    { key: "ridings", sky: "bg-dawn", Scene: MemberCard },
    { key: "offices", sky: "bg-sage", Scene: Letter },
    { key: "advocacy", sky: "bg-lavender", Scene: Phone },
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
        {cards.map(({ key, sky, Scene }, i) => (
          <article
            key={key}
            className={`${sky} group peer relative flex h-[520px] w-[80vw] max-w-[320px] shrink-0 snap-start flex-col overflow-hidden rounded-[12px] transition-transform duration-500 ease-[cubic-bezier(0.22,1,0.36,1)] not-first:-ml-4 motion-reduce:transition-none sm:h-[560px] sm:w-[330px] sm:max-w-none lg:w-[360px] lg:not-first:-ml-6 lg:peer-hover:translate-x-6`}
            style={{ zIndex: i + 1 }}
          >
            <div className="px-7 pt-8">
              <h3 className="text-[32px] leading-none tracking-[-0.035em] sm:text-[36px]">{t(`${key}.title`)}</h3>
              <p className="mt-3 text-[15px] leading-snug text-ink/75">{t(`${key}.desc`)}</p>
            </div>
            <div aria-hidden="true" className="relative min-h-0 flex-1">
              <Scene />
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

// The objects. Each sits on its sky, slightly turned, and straightens and
// lifts while its card is hovered (still for people who ask for less
// motion), with a small white tag floating beside it.

const lift =
  "transition-transform duration-500 ease-[cubic-bezier(0.22,1,0.36,1)] motion-reduce:transition-none group-hover:-translate-y-2 group-hover:rotate-0";
const shadow = "shadow-[0_18px_50px_-14px_rgb(24_39_75/0.35)]";

function Tag({ children, className = "" }: { children: ReactNode; className?: string }) {
  return (
    <span
      className={`absolute z-10 flex items-center gap-2 rounded-full bg-white py-1.5 pr-3 pl-1.5 text-[13px] whitespace-nowrap shadow-[0_8px_24px_-10px_rgb(24_39_75/0.35)] ${className}`}
    >
      {children}
    </span>
  );
}

function Tick({ done }: { done: boolean }) {
  return (
    <span className={`flex size-4 shrink-0 items-center justify-center rounded-[4px] border ${done ? "border-ink bg-ink text-white" : "border-ink/25"}`}>
      {done && <Check strokeWidth={2.5} className="size-3" />}
    </span>
  );
}

// Candidates: the clipboard for Saturday's canvass, doors ticked off.
function Clipboard() {
  const s = useTranslations("Landing.builtFor.candidates.scene");
  const doors = [
    { address: s("d1"), done: true },
    { address: s("d2"), done: true },
    { address: s("d3"), done: true },
    { address: s("d4"), done: false },
    { address: s("d5"), done: false },
  ];
  return (
    <>
      <div className={`absolute top-8 left-1/2 w-[230px] -translate-x-1/2 rotate-[-4deg] rounded-[16px] bg-[#cfc6b8] p-3 pt-6 ${shadow} ${lift}`}>
        <span className="absolute -top-2 left-1/2 h-6 w-20 -translate-x-1/2 rounded-[6px] bg-ink/80" />
        <div className="rounded-[8px] bg-white px-4 pt-4 pb-5">
          <p className="text-[15px] font-medium tracking-[-0.01em]">{s("title")}</p>
          <p className="text-[12px] text-muted">{s("street")}</p>
          <ul className="mt-3 space-y-2.5">
            {doors.map(({ address, done }) => (
              <li key={address} className="flex items-center gap-2.5 text-[13px]">
                <Tick done={done} />
                <span className={done ? "text-ink/45 line-through decoration-ink/30" : ""}>{address}</span>
              </li>
            ))}
          </ul>
        </div>
      </div>
      <Tag className="right-5 bottom-10">
        <span className="flex size-6 items-center justify-center rounded-full bg-accent-soft text-[11px] font-semibold">412</span>
        {s("tag")}
      </Tag>
    </>
  );
}

// Riding associations: a member's card, with a volunteer's behind it.
function MemberCard() {
  const s = useTranslations("Landing.builtFor.ridings.scene");
  return (
    <>
      <div className={`absolute top-6 left-1/2 h-[150px] w-[240px] -translate-x-[40%] rotate-[8deg] rounded-[16px] bg-white p-5 ${shadow}`}>
        <p className="text-right text-[11px] tracking-[0.08em] text-muted uppercase">{s("volunteer")}</p>
      </div>
      <div className={`absolute top-16 left-1/2 flex h-[160px] w-[250px] -translate-x-1/2 rotate-[-5deg] flex-col justify-between rounded-[16px] bg-ink p-5 text-white ${shadow} ${lift}`}>
        <div className="flex items-start justify-between gap-3">
          <p className="text-[12px] leading-4 text-white/70">{s("association")}</p>
          <span className="text-[11px] tracking-[0.08em] text-white/60 uppercase">{s("member")}</span>
        </div>
        <div>
          <p className="text-[20px] leading-6 tracking-[-0.02em]">{people.marie.name}</p>
          <p className="mt-1 text-[12px] text-white/60">{s("since")}</p>
        </div>
      </div>
      <Tag className="bottom-12 left-6">
        <Avatar person={people.marie} />
        {s("tag")}
      </Tag>
    </>
  );
}

// Constituency offices: the reply to a constituent, stamped closed.
function Letter() {
  const s = useTranslations("Landing.builtFor.offices.scene");
  const line = "h-[5px] rounded-full bg-ink/10";
  return (
    <>
      <div className={`absolute top-6 left-1/2 w-[230px] -translate-x-1/2 rotate-[3deg] rounded-[6px] bg-white px-5 pt-5 pb-7 ${shadow} ${lift}`}>
        <p className="text-[11px] text-muted">{s("from")}</p>
        <p className="mt-4 text-[14px]">{s("dear")}</p>
        <p className="mt-2 text-[13px] leading-[18px] text-ink/80">{s("body")}</p>
        <div className="mt-3 space-y-2">
          <div className={`${line} w-full`} />
          <div className={`${line} w-[85%]`} />
          <div className={`${line} w-[60%]`} />
        </div>
        <p className="mt-4 text-[13px] text-ink/70">{s("signoff")}</p>
        <span className="absolute right-4 bottom-5 rotate-[-12deg] rounded-[6px] border-2 border-positive/70 px-2 py-1 text-[11px] font-semibold tracking-[0.06em] text-positive/80 uppercase">
          {s("stamp")}
        </span>
      </div>
      <Tag className="right-5 bottom-8">
        <span className="flex size-6 items-center justify-center rounded-full bg-positive-soft text-positive">
          <Check strokeWidth={2.5} className="size-3.5" />
        </span>
        {s("tag")}
      </Tag>
    </>
  );
}

// Advocacy groups: a supporter's message on a phone, and the reply.
function Phone() {
  const s = useTranslations("Landing.builtFor.advocacy.scene");
  return (
    <>
      <div className={`absolute top-6 left-1/2 h-[330px] w-[200px] -translate-x-1/2 rotate-[-3deg] rounded-[34px] bg-ink p-2 ${shadow} ${lift}`}>
        <div className="flex h-full flex-col rounded-[27px] bg-white px-3 pt-3">
          <span className="mx-auto h-4 w-16 rounded-full bg-ink" />
          <p className="mt-3 flex items-center gap-1.5 border-b border-line pb-2 text-[12px] font-medium">
            <BrandLogo name="instagram" className="size-3.5" />
            {s("account")}
          </p>
          <div className="mt-3 space-y-2 text-[12px] leading-4">
            <p className="max-w-[80%] rounded-[14px] rounded-bl-[4px] bg-panel px-3 py-2">{s("incoming")}</p>
            <p className="ml-auto max-w-[80%] rounded-[14px] rounded-br-[4px] bg-ink px-3 py-2 text-white">{s("reply")}</p>
            <p className="max-w-[80%] rounded-[14px] rounded-bl-[4px] bg-panel px-3 py-2">{s("thanks")}</p>
          </div>
        </div>
      </div>
      <Tag className="bottom-12 left-5">
        <Avatar person={people.dev} />
        {s("tag")}
      </Tag>
    </>
  );
}
