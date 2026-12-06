"use client";

import { useFormatter, useTranslations } from "next-intl";
import { useCallback, useEffect, useRef, useState, type ComponentType, type ReactNode, type SVGProps } from "react";

import { BriefcaseSolid, BuildingSolid, ChatSolid, Check, ListSolid, MailSolid, UsersSolid } from "@/components/ui/icons";
import { Pill } from "@/components/ui/pill";

import { BrandLogo } from "./brand-logos";
import { Container, SectionTitle } from "./container";

type IconType = ComponentType<SVGProps<SVGSVGElement>>;
type Key = "candidates" | "ridings" | "offices" | "advocacy";

// Who Writ is for, as a row of tall cards that runs off the right edge and
// scrolls sideways: each a sky with its title on top and a window of Writ
// below, showing what that kind of team would see. Each card overlaps the
// one before it a little; on large screens, hovering one moves the cards
// before it left and those after it right, uncovering it. Every name and number
// is fictional. Cards rather than customer quotes: there are no customers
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

  const cards: { key: Key; icon: IconType; sky: string; Window: ComponentType }[] = [
    { key: "candidates", icon: UsersSolid, sky: "bg-sky", Window: CandidatesWindow },
    { key: "ridings", icon: BuildingSolid, sky: "bg-dawn", Window: RidingsWindow },
    { key: "offices", icon: BriefcaseSolid, sky: "bg-sage", Window: OfficesWindow },
    { key: "advocacy", icon: ChatSolid, sky: "bg-lavender", Window: AdvocacyWindow },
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
        {cards.map(({ key, icon: Icon, sky, Window }, i) => (
          <article
            key={key}
            className={`${sky} peer relative flex h-[520px] w-[86vw] max-w-[420px] shrink-0 snap-start flex-col overflow-hidden rounded-[12px] transition-transform duration-500 ease-[cubic-bezier(0.22,1,0.36,1)] not-first:-ml-4 motion-reduce:transition-none sm:h-[560px] sm:w-[460px] sm:max-w-none lg:w-[540px] lg:not-first:-ml-6 lg:peer-hover:translate-x-6 lg:[&:has(~article:hover)]:-translate-x-6`}
            style={{ zIndex: i + 1 }}
          >
            <div className="px-7 pt-8 pb-6">
              <h3 className="text-[32px] leading-none tracking-[-0.035em] sm:text-[36px]">{t(`${key}.title`)}</h3>
            </div>
            {/* A window of Writ, running off the right and bottom edges. */}
            <div className="ml-7 flex min-h-0 flex-1 flex-col rounded-tl-[10px] bg-white shadow-[0_10px_40px_-12px_rgb(24_39_75/0.25)]">
              <div className="flex items-center gap-3 border-b border-line px-4 py-3">
                <span aria-hidden="true" className="flex gap-1.5">
                  <span className="size-2 rounded-full bg-ink/15" />
                  <span className="size-2 rounded-full bg-ink/15" />
                  <span className="size-2 rounded-full bg-ink/15" />
                </span>
                <span className="flex items-center gap-2 text-[13px] text-ink/70">
                  <Icon className="size-3.5" />
                  {t(`${key}.window`)}
                </span>
              </div>
              <div className="min-h-0 flex-1 overflow-hidden px-5 pt-4">
                <p className="text-[14px] leading-snug text-muted">{t(`${key}.desc`)}</p>
                <div aria-hidden="true" className="mt-5">
                  <Window />
                </div>
              </div>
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

// Shared pieces of the windows.

function Heading({ children }: { children: ReactNode }) {
  return <p className="mb-1 text-[13px] text-muted">{children}</p>;
}

function Row({ icon, title, note, aside }: { icon: ReactNode; title: string; note: string; aside?: ReactNode }) {
  return (
    <li className="flex items-start gap-3 py-2">
      <span className="mt-0.5 flex size-5 shrink-0 items-center justify-center text-ink/60">{icon}</span>
      <span className="min-w-0 flex-1">
        <span className="block truncate text-[15px] leading-5">{title}</span>
        <span className="block truncate text-[13px] leading-5 text-muted">{note}</span>
      </span>
      {aside}
    </li>
  );
}

function Tag({ children, tone = "neutral" }: { children: ReactNode; tone?: "neutral" | "warning" | "positive" }) {
  const tones = {
    neutral: "bg-panel text-ink/60",
    warning: "bg-[#fff4e5] text-warning",
    positive: "bg-positive-soft text-positive",
  };
  return <span className={`shrink-0 rounded-full px-2 py-0.5 text-[12px] leading-4 font-medium whitespace-nowrap ${tones[tone]}`}>{children}</span>;
}

// Candidates: saved lists for the campaign, each a filter that keeps
// itself up to date.
function CandidatesWindow() {
  const w = useTranslations("Landing.builtFor.candidates.w");
  const format = useFormatter();
  const lists = [
    { name: w("l1"), rule: w("r1"), count: 412 },
    { name: w("l2"), rule: w("r2"), count: 86 },
    { name: w("l3"), rule: w("r3"), count: 38 },
    { name: w("l4"), rule: w("r4"), count: 1204 },
  ];
  return (
    <>
      <Heading>{w("heading")}</Heading>
      <ul>
        {lists.map((l) => (
          <Row key={l.name} icon={<ListSolid className="size-4" />} title={l.name} note={l.rule} aside={<Tag>{format.number(l.count)}</Tag>} />
        ))}
      </ul>
    </>
  );
}

// Riding associations: a members' email waiting for approval, and the
// membership form that feeds the list.
function RidingsWindow() {
  const w = useTranslations("Landing.builtFor.ridings.w");
  const format = useFormatter();
  const added = (n: number) => format.number(n, { signDisplay: "always" });
  return (
    <>
      <div className="rounded-[12px] border border-line p-4">
        <p className="flex items-center justify-between gap-2">
          <span className="truncate text-[15px] font-medium">{w("subject")}</span>
          <Tag tone="warning">{w("ready")}</Tag>
        </p>
        <dl className="mt-3 grid grid-cols-[auto_minmax(0,1fr)] gap-x-4 gap-y-1.5 border-t border-line pt-3 text-[13px]">
          <dt className="text-muted">{w("to")}</dt>
          <dd className="truncate">{w("toValue")}</dd>
          <dt className="text-muted">{w("reach")}</dt>
          <dd className="truncate">{w("reachValue")}</dd>
        </dl>
        <p className="mt-3 flex items-center gap-2 text-[13px] text-ink/70">
          <Check strokeWidth={2} className="size-3.5 shrink-0 text-positive" />
          {w("consent")}
        </p>
      </div>
      <div className="mt-4">
        <Heading>{w("forms")}</Heading>
        <ul>
          <Row icon={<MailSolid className="size-4" />} title={w("form1")} note={w("form1Note")} aside={<Tag tone="positive">{added(23)}</Tag>} />
          <Row icon={<MailSolid className="size-4" />} title={w("form2")} note={w("form2Note")} aside={<Tag tone="positive">{added(9)}</Tag>} />
        </ul>
      </div>
    </>
  );
}

// Constituency offices: what needs doing today, then the cases.
function OfficesWindow() {
  const w = useTranslations("Landing.builtFor.offices.w");
  return (
    <>
      <div className="rounded-[12px] bg-panel px-4 py-3">
        <p className="text-[13px] text-muted">{w("today")}</p>
        <p className="mt-0.5 text-[15px]">{w("todayValue")}</p>
      </div>
      <div className="mt-4">
        <Heading>{w("cases")}</Heading>
        <ul>
          <Row icon={<BriefcaseSolid className="size-4" />} title={w("c1")} note={w("c1Note")} aside={<Tag tone="warning">{w("overdue")}</Tag>} />
          <Row icon={<BriefcaseSolid className="size-4" />} title={w("c2")} note={w("c2Note")} aside={<Tag>{w("waiting")}</Tag>} />
          <Row icon={<BriefcaseSolid className="size-4" />} title={w("c3")} note={w("c3Note")} aside={<Tag tone="positive">{w("closed")}</Tag>} />
        </ul>
      </div>
    </>
  );
}

// Advocacy groups: messages from Facebook and Instagram matched to
// people, and a post waiting for approval.
function AdvocacyWindow() {
  const w = useTranslations("Landing.builtFor.advocacy.w");
  const mark = (name: "facebook" | "instagram") => <BrandLogo name={name} className="size-4" />;
  return (
    <>
      <Heading>{w("inbox")}</Heading>
      <ul>
        <Row icon={mark("instagram")} title={w("m1")} note={w("m1Note")} />
        <Row icon={mark("facebook")} title={w("m2")} note={w("m2Note")} />
      </ul>
      <div className="mt-3 rounded-[12px] border border-line p-4">
        <p className="flex items-center justify-between gap-2">
          <span className="text-[13px] text-muted">{w("post")}</span>
          <Tag tone="warning">{w("waiting")}</Tag>
        </p>
        <p className="mt-2 line-clamp-2 text-[14px] leading-5">{w("postText")}</p>
        <div className="mt-3 flex gap-2">
          <span className="rounded-full bg-ink px-3 py-1.5 text-[13px] text-white">{w("approve")}</span>
          <span className="rounded-full bg-panel px-3 py-1.5 text-[13px]">{w("sendBack")}</span>
        </div>
      </div>
    </>
  );
}
