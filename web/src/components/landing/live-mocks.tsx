"use client";

import { useTranslations } from "next-intl";
import { useEffect, useRef, useState, type ReactNode } from "react";

import { CalendarSolid, ClipboardSolid, HomeSolid, MailSolid } from "@/components/ui/icons";
import { useReducedMotion } from "@/lib/motion";

import { BrandLogo } from "./brand-logos";
import { Avatar, people, type Person } from "./mocks";

// The app-screen mock-ups beside the Contacts and social inbox features,
// as small living demos after altitude.xyz: every few seconds something
// happens, the way it would in Writ. The other features have pictures of
// their own (illustrations.tsx). They run only while on screen, and stand still for people
// who ask for less motion. Every name and message is fictional.

const STEP = 2800;

/** A counter that ticks every `ms` while the element is on screen. */
export function useTick(ms = STEP) {
  const ref = useRef<HTMLDivElement>(null);
  const reduce = useReducedMotion();
  const [tick, setTick] = useState(0);
  useEffect(() => {
    const el = ref.current;
    if (!el || reduce) return;
    let timer = 0;
    const io = new IntersectionObserver(([entry]) => {
      if (entry?.isIntersecting) {
        if (!timer) timer = window.setInterval(() => setTick((n) => n + 1), ms);
      } else {
        window.clearInterval(timer);
        timer = 0;
      }
    });
    io.observe(el);
    return () => {
      io.disconnect();
      window.clearInterval(timer);
    };
  }, [ms, reduce]);
  return [ref, tick] as const;
}

type Platform = "facebook" | "instagram";

/** A platform's own mark in its own colours. */
function PlatformMark({ platform, size = 18 }: { platform: Platform; size?: number }) {
  if (platform === "instagram")
    return (
      <span
        className="flex shrink-0 items-center justify-center rounded-[28%] text-white"
        style={{ width: size, height: size, background: "radial-gradient(circle at 30% 107%, #fdf497 0%, #fdf497 5%, #fd5949 45%, #d6249f 60%, #285aeb 90%)" }}
      >
        <BrandLogo name="instagram" style={{ width: size * 0.64, height: size * 0.64 }} />
      </span>
    );
  return (
    <BrandLogo
      name={platform}
      className={`shrink-0 ${platform === "facebook" ? "text-[#0866FF]" : "text-[#25D366]"}`}
      style={{ width: size, height: size }}
    />
  );
}

/** A status pill at the large mock-up size. */
function Status({ children, tone = "positive" }: { children: ReactNode; tone?: "positive" | "warning" | "neutral" }) {
  const tones = {
    positive: "bg-positive-soft text-positive ring-positive/10",
    warning: "bg-[#fff4e5] text-warning ring-warning/10",
    neutral: "bg-panel text-ink/60 ring-line",
  };
  return <span className={`inline-block rounded-full px-2.5 py-1 text-[13px] leading-4 font-medium whitespace-nowrap ring-1 ${tones[tone]}`}>{children}</span>;
}

// Social, laid out after the reference's invoicing picture: a card near the
// top with one conversation, where it came from and the contact it was
// matched to; below it, the inbox in a large card running off the left and
// bottom edges, its messages' first letters cut off by the left edge. The newest message has a Reply button; the rest are
// answered. Every 2.8s the matched contact fades in again, as it would
// when a message arrives.
export function SocialPanel() {
  const t = useTranslations("Landing.mock");
  const s = useTranslations("Landing.mock.social");
  const [ref, tick] = useTick();
  const [matched, setMatched] = useState(-1);
  useEffect(() => {
    const id = window.setTimeout(() => setMatched(tick), 700);
    return () => window.clearTimeout(id);
  }, [tick]);
  const shown = matched === tick;
  const rows: { text: string; person: Person; platform: Platform; when: string; replied: boolean }[] = [
    { text: t("m1"), person: people.priya, platform: "instagram", when: t("t1"), replied: false },
    { text: t("m2"), person: people.owen, platform: "facebook", when: t("t3"), replied: true },
    { text: t("m4"), person: people.sam, platform: "facebook", when: t("t4"), replied: true },
    { text: t("m5"), person: people.jordan, platform: "instagram", when: t("t5"), replied: true },
    { text: t("m3"), person: people.dev, platform: "instagram", when: t("t5"), replied: true },
  ];
  const label = "text-[11px] leading-4 font-medium tracking-[0.02em] text-muted uppercase";

  return (
    <div ref={ref} className="absolute inset-0 text-ink">
      {/* The conversation card. */}
      <div className="absolute top-[12%] left-[17.5%] w-[65%] bg-white shadow-[0_8px_24px_-12px_rgb(24_39_75/0.18)]">
        <div className="flex items-start gap-8 border-b border-line px-[6%] py-3">
          <div className="min-w-0 flex-1">
            <p className={label}>{s("conversation")}</p>
            <p className="mt-0.5 text-[12.5px] font-medium">C-00418</p>
          </div>
          <div>
            <p className={label}>{s("received")}</p>
            <p className="mt-0.5 text-[12.5px] font-medium whitespace-nowrap">{s("receivedValue")}</p>
          </div>
          <div className="max-sm:hidden">
            <p className={label}>{s("channel")}</p>
            <p className="mt-0.5 text-[12.5px] font-medium">Instagram</p>
          </div>
        </div>
        <div className="grid grid-cols-2">
          <div className="border-r border-line px-[12%] pt-3.5 pb-4">
            <p className={label}>{s("from")}</p>
            <span className="mt-2 flex size-10 items-center justify-center rounded-[8px] bg-[#fbe3ef]">
              <PlatformMark platform="instagram" size={22} />
            </span>
            <p className="mt-3 truncate text-[17px] leading-6 tracking-[-0.02em]">@priya.lakeview</p>
            <p className="truncate text-[12px] text-muted">{s("directMessage")}</p>
          </div>
          <div className="px-[12%] pt-3.5 pb-4">
            <p className={label}>{s("matchedTo")}</p>
            <div className={`transition-opacity duration-500 ${shown ? "opacity-100" : "opacity-0"} motion-reduce:opacity-100`}>
              <span className={`mt-2 flex size-10 items-center justify-center rounded-[8px] text-[13px] font-semibold text-ink/70 ${people.priya.tint}`}>
                {people.priya.initials}
              </span>
              <p className="mt-3 truncate text-[17px] leading-6 tracking-[-0.02em]">{people.priya.name}</p>
              <p className="truncate text-[12px] text-muted">{s("contactMeta")}</p>
            </div>
          </div>
        </div>
      </div>

      {/* The inbox, running off the left and bottom edges. */}
      <div className="absolute top-[45%] bottom-0 -left-12 w-[calc(94%+3rem)] rounded-tr-[32px] bg-white pt-3 pr-5 pl-6 shadow-[0_-4px_10px_0_rgb(0_0_0/0.03),0_12px_40px_-8px_rgb(24_39_75/0.18)]">
        <ul>
          {rows.map(({ text, person, platform, when, replied }) => (
            <li key={person.initials + platform} className="grid h-[62px] grid-cols-[minmax(0,1fr)_auto_auto] items-center gap-x-5 text-[14px] sm:grid-cols-[minmax(0,1fr)_8.5rem_auto]">
              <span className="truncate text-ink/80">{text}</span>
              <span className="flex min-w-0 items-center gap-2 max-sm:hidden">
                <PlatformMark platform={platform} />
                <span className="truncate font-medium">{person.name}</span>
              </span>
              <span className="flex items-center gap-2.5 whitespace-nowrap">
                <span className="text-muted">{when}</span>
                {replied ? (
                  <Status>{s("replied")}</Status>
                ) : (
                  <span className="rounded-full px-3.5 py-1.5 text-[13px] leading-4 font-medium ring-1 ring-line">{s("reply")}</span>
                )}
              </span>
            </li>
          ))}
        </ul>
      </div>
    </div>
  );
}

// Contacts, laid out like altitude.xyz's bill-pay panel: a large white card
// anchored to the bottom left, running off the left and bottom edges with
// one big rounded corner; two grey pill buttons, a table whose names run
// off the left edge, and a last row still importing. Behind it on the
// right, lanes of tag and source chips drift sideways in turn.

type Chip = { label: string; icon: ReactNode };

function ChipIcon({ tint, children }: { tint: string; children: ReactNode }) {
  return <span className={`flex size-[22px] shrink-0 items-center justify-center rounded-full ${tint}`}>{children}</span>;
}

function Lane({ chips, seconds, reverse }: { chips: Chip[]; seconds: number; reverse?: boolean }) {
  const row = (copy: number) =>
    chips.map((c, i) => (
      <span
        key={`${copy}-${i}`}
        className="mr-2.5 flex h-[38px] shrink-0 items-center gap-2 rounded-full bg-white px-3 text-[12.5px] font-medium whitespace-nowrap text-ink shadow-[0_1px_2px_rgb(0_0_0/0.06),0_4px_12px_-4px_rgb(24_39_75/0.12)]"
      >
        {c.icon}
        {c.label}
      </span>
    ));
  return (
    <div className="flex w-max animate-marquee" style={{ animationDuration: `${seconds}s`, animationDirection: reverse ? "reverse" : "normal" }}>
      {row(0)}
      {row(1)}
    </div>
  );
}

function Spinner() {
  return (
    <svg viewBox="0 0 16 16" className="size-3.5 animate-spin text-ink/50 motion-reduce:animate-none" fill="none" stroke="currentColor" strokeWidth="1.6" strokeLinecap="round" aria-hidden="true">
      {[0, 45, 90, 135, 180, 225, 270, 315].map((a, i) => (
        <path key={a} d="M8 1.8v2.4" transform={`rotate(${a} 8 8)`} opacity={0.25 + (i / 8) * 0.75} />
      ))}
    </svg>
  );
}

export function ContactsPanel() {
  const t = useTranslations("Landing.mock.contacts");
  // The platforms' own marks in their own colours (shapes from Simple
  // Icons, see brand-logos.tsx): Facebook's blue disc and Instagram's
  // glyph on its gradient tile. No WhatsApp: its policy prohibits
  // political use, so Writ does not connect to it (CLAUDE.md).
  const fb = <BrandLogo name="facebook" className="size-[22px] shrink-0 text-[#0866FF]" />;
  const ig = (
    <span
      className="flex size-[22px] shrink-0 items-center justify-center rounded-[6px] text-white"
      style={{ background: "radial-gradient(circle at 30% 107%, #fdf497 0%, #fdf497 5%, #fd5949 45%, #d6249f 60%, #285aeb 90%)" }}
    >
      <BrandLogo name="instagram" className="size-[14px]" />
    </span>
  );
  const dot = (tint: string) => <ChipIcon tint={tint}><span className="size-2 rounded-full bg-white/90" /></ChipIcon>;
  const glyph = (tint: string, g: string) => (
    <ChipIcon tint={tint}>
      <span className="text-[10px] font-semibold text-ink/70">{g}</span>
    </ChipIcon>
  );
  const icon = (tint: string, Icon: (p: { className?: string }) => ReactNode) => (
    <ChipIcon tint={tint}>
      <Icon className="size-3 text-ink/70" />
    </ChipIcon>
  );
  const Sign = ({ className }: { className?: string }) => (
    <svg viewBox="0 0 16 16" className={className} fill="currentColor" aria-hidden="true">
      <path d="M2.5 2.5h11v7h-11zM7.2 9.5h1.6v4.5H7.2z" />
    </svg>
  );
  const lanes: Chip[][] = [
    [
      { label: t("chips.volunteer"), icon: dot("bg-positive") },
      { label: "Facebook", icon: fb },
      { label: t("chips.ward3"), icon: glyph("bg-[#e7e0a9]", "3") },
      { label: t("chips.newsletter"), icon: icon("bg-[#bcd7ec]", MailSolid) },
    ],
    [
      { label: t("chips.lawnSign"), icon: icon("bg-[#f3d3b8]", Sign) },
      { label: "Instagram", icon: ig },
      { label: t("chips.french"), icon: glyph("bg-[#d8c6e8]", "Fr") },
      { label: t("chips.canvass"), icon: icon("bg-[#c7d9b0]", HomeSolid) },
    ],
    [
      { label: t("chips.signup"), icon: icon("bg-[#c9e3dc]", ClipboardSolid) },
      { label: "Instagram", icon: ig },
      { label: t("chips.ward7"), icon: glyph("bg-[#e7e0a9]", "7") },
      { label: t("chips.email"), icon: icon("bg-[#bcd7ec]", MailSolid) },
    ],
    [
      { label: t("chips.townHall"), icon: icon("bg-[#f3d3b8]", CalendarSolid) },
      { label: t("chips.volunteer"), icon: dot("bg-positive") },
      { label: "Facebook", icon: fb },
      { label: t("chips.lawnSign"), icon: icon("bg-[#f3d3b8]", Sign) },
    ],
    [
      { label: t("chips.french"), icon: glyph("bg-[#d8c6e8]", "Fr") },
      { label: t("chips.signup"), icon: icon("bg-[#c9e3dc]", ClipboardSolid) },
      { label: "Facebook", icon: fb },
      { label: t("chips.ward3"), icon: glyph("bg-[#e7e0a9]", "3") },
    ],
  ];
  const tones = {
    positive: "bg-positive-soft text-positive ring-positive/15",
    warning: "bg-[#fff4e5] text-warning ring-warning/15",
  } as const;
  const rows = [
    { person: people.marie, state: t("states.volunteer"), tone: "positive" as const, when: t("when.today") },
    { person: people.owen, state: t("states.followUp"), tone: "warning" as const, when: t("when.twoDays") },
    { person: people.priya, state: t("states.supporter"), tone: "positive" as const, when: t("when.yesterday") },
    { person: people.dev, state: t("states.duplicate"), tone: "warning" as const, when: t("when.threeDays") },
  ];

  return (
    <div className="absolute inset-0">
      {/* Lanes of chips, behind the card on the right. */}
      <div className="absolute top-[38%] right-0 bottom-0 left-[38%] flex flex-col justify-around overflow-hidden py-2 motion-reduce:[&_*]:animate-none">
        {lanes.map((lane, i) => (
          <Lane key={i} chips={lane} seconds={38 + i * 7} reverse={i % 2 === 1} />
        ))}
      </div>

      {/* The card, running off the left and bottom edges. */}
      <div className="absolute top-[15%] bottom-0 -left-12 w-[calc(66%+3rem)] rounded-tr-[32px] bg-white px-7 pt-6 text-ink shadow-[0_-4px_10px_0_rgb(0_0_0/0.03),0_12px_40px_-8px_rgb(24_39_75/0.18)]">
        <div className="flex justify-end gap-2">
          <span className="flex h-9 items-center gap-2 rounded-full bg-[#f0f0f0] px-3.5 text-[12.5px] font-medium whitespace-nowrap">
            <svg viewBox="0 0 16 16" className="size-3.5" fill="none" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
              <path d="M8 10.5V2.5M5 5.5l3-3 3 3M2.5 10v3h11v-3" />
            </svg>
            {t("importSheet")}
          </span>
          <span className="flex h-9 items-center gap-1.5 rounded-full bg-[#f0f0f0] px-3.5 text-[12.5px] font-medium whitespace-nowrap">
            <span className="text-[15px] leading-none">+</span>
            {t("addContact")}
          </span>
        </div>
        <div className="mt-6 grid grid-cols-[1fr_auto_auto] items-center gap-x-6 text-[12px]">
          <span />
          <span className="text-muted">{t("status")}</span>
          <span className="text-right text-muted">{t("lastContact")}</span>
          {rows.map((r) => (
            <div key={r.person.initials} className="contents">
              <span className="flex h-[54px] items-center gap-2.5 truncate text-[13px] text-ink/60">
                <Avatar person={r.person} size="h-7 w-7 text-[9px]" />
                {r.person.name}
              </span>
              <span>
                <span className={`inline-flex rounded-full px-2.5 py-1 text-[12px] font-medium ring-1 ${tones[r.tone]}`}>{r.state}</span>
              </span>
              <span className="text-right text-[13px] tabular-nums">{r.when}</span>
            </div>
          ))}
          <span className="h-[54px]" />
          <span>
            <span className="inline-flex items-center gap-1.5 rounded-full bg-[#f3f3f3] px-2.5 py-1 text-[12px] font-medium text-ink/60 ring-1 ring-line">
              <Spinner />
              {t("importing")}
            </span>
          </span>
          <span className="flex justify-end">
            <Spinner />
          </span>
        </div>
      </div>
    </div>
  );
}
