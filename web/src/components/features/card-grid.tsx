import { useTranslations } from "next-intl";
import type { ComponentType } from "react";

import { Container } from "@/components/landing/container";
import { Avatar, people, type Person } from "@/components/landing/mocks";
import { Check } from "@/components/ui/icons";

type CardKey = "contacts" | "lists" | "casework" | "automatic" | "consent" | "forms" | "payments" | "tasks" | "volunteers" | "petitions" | "memberships";

// Each card's number follows its place here. `span` is its place in the
// three columns on a large screen: "tall" takes two rows, "wide" two
// columns. "pair" fills a row of two on a medium one.
const CARDS: { key: CardKey; Picture: ComponentType; span?: "tall" | "wide" | "pair" }[] = [
  { key: "contacts", Picture: Contacts },
  { key: "casework", Picture: Casework, span: "tall" },
  { key: "automatic", Picture: Automatic },
  { key: "lists", Picture: Lists },
  { key: "consent", Picture: Consent },
  { key: "forms", Picture: Forms, span: "tall" },
  { key: "payments", Picture: Payments, span: "wide" },
  { key: "tasks", Picture: Tasks },
  { key: "volunteers", Picture: Shifts },
  { key: "petitions", Picture: Petition, span: "pair" },
  { key: "memberships", Picture: Memberships, span: "wide" },
];

const SPANS = {
  tall: "sm:row-span-2",
  wide: "sm:col-span-2",
  pair: "sm:max-lg:col-span-2",
} as const;

// The grid of cards: number at the top, a small drawn picture, then a
// title and a sentence. The pictures are hidden from screen readers.
export function CardGrid() {
  const t = useTranslations("Features.cards");
  return (
    <section id="overview" className="scroll-mt-16 pb-12 lg:pb-20">
      <Container>
        <ul className="mx-auto grid max-w-[1020px] grid-flow-dense auto-rows-[minmax(300px,auto)] gap-4 sm:grid-cols-2 lg:grid-cols-3">
          {CARDS.map(({ key, Picture, span }, i) => (
            <li
              key={key}
              id={key}
              className={`group relative flex min-w-0 scroll-mt-20 flex-col overflow-hidden rounded-[20px] border border-ink/[0.09] bg-white transition-colors duration-300 hover:border-ink/25 ${span ? SPANS[span] : ""} ${span === "tall" ? "max-sm:min-h-[460px]" : ""}`}
            >
              <span aria-hidden="true" className="px-6 pt-5 text-[13px] leading-5 font-medium text-ink/40 tabular-nums">
                {String(i + 1).padStart(2, "0")}
              </span>
              <div aria-hidden="true" className="relative flex min-h-0 flex-1 flex-col justify-center py-4 text-[13px] leading-5">
                <Picture />
              </div>
              <div className="px-6 pb-6">
                <h2 className="text-[15.5px] leading-[23px] font-medium">{t(`${key}.title`)}</h2>
                <p className="mt-1 max-w-[460px] text-[15px] leading-[21.75px] text-ink/60">{t(`${key}.desc`)}</p>
              </div>
            </li>
          ))}
        </ul>
      </Container>
    </section>
  );
}

// The white panel the pictures are drawn on.
const SHEET = "rounded-2xl bg-white ring-1 ring-ink/[0.08] shadow-[0_10px_24px_-14px_rgb(24_39_75/0.22)]";

function usePicture() {
  return useTranslations("Features.pictures");
}

function Contacts() {
  const t = usePicture();
  const rows: [Person, string][] = [
    [people.marie, t("household")],
    [people.owen, t("household")],
    [people.priya, t("volunteer")],
  ];
  return (
    <ul className={`${SHEET} mx-6 divide-y divide-ink/[0.06] px-3`}>
      {rows.map(([person, note]) => (
        <li key={person.name} className="flex items-center gap-2.5 py-1.5">
          <Avatar person={person} />
          <span className="truncate">{person.name}</span>
          <span className="ml-auto shrink-0 text-[11px] text-ink/50">{note}</span>
        </li>
      ))}
    </ul>
  );
}

// A case on its way: lines come in from the right edge to its steps.
function Casework() {
  const t = usePicture();
  const steps = ["step1", "step2", "step3", "step4"] as const;
  return (
    <div className="flex flex-1 flex-col justify-end pl-11">
      <svg viewBox="0 0 280 200" preserveAspectRatio="xMaxYMin slice" fill="none" className="absolute inset-x-0 -top-10 h-[200px] w-full text-accent-bright">
        {[0, 1, 2, 3].map((i) => (
          <path key={i} d={`M280 ${30 + i * 40} H${226 - i * 46} a12 12 0 0 0 -12 12 V200`} stroke="currentColor" strokeOpacity={0.75} />
        ))}
      </svg>
      <div className={`${SHEET} relative rounded-r-none px-5 pt-5 pb-3`}>
        <span className="inline-block rounded-md bg-accent px-2 py-1 text-[11px] leading-4 font-semibold text-white">{t("case")}</span>
        <p className="mt-3 text-[14px] font-medium">{t("caseTitle")}</p>
        <ul className="mt-2 divide-y divide-ink/[0.06] text-[13.5px]">
          {steps.map((step, i) => (
            <li key={step} className={`flex items-center justify-between py-2.5 ${i === 3 ? "font-semibold" : "text-ink/65"}`}>
              {t(step)}
              <span className={`inline-flex size-[18px] items-center justify-center rounded-full ${i === 3 ? "bg-good text-white" : "bg-accent-soft text-accent"}`}>
                <Check strokeWidth={2.5} className="size-2.5" />
              </span>
            </li>
          ))}
        </ul>
      </div>
    </div>
  );
}

function Automatic() {
  const t = usePicture();
  const rows = [
    ["auto1", true],
    ["auto2", true],
    ["auto3", false],
  ] as const;
  return (
    <ul className={`${SHEET} mx-6 divide-y divide-ink/[0.06] px-3.5`}>
      {rows.map(([key, on]) => (
        <li key={key} className="flex items-center justify-between gap-3 py-2">
          <span className={on ? "" : "text-ink/50"}>{t(key)}</span>
          <span className={`flex h-[18px] w-8 shrink-0 items-center rounded-full p-0.5 ${on ? "justify-end bg-accent" : "bg-ink/15"}`}>
            <span className="size-3.5 rounded-full bg-white" />
          </span>
        </li>
      ))}
    </ul>
  );
}

function Lists() {
  const t = usePicture();
  return (
    <div className="px-6">
      <div className="flex flex-wrap gap-1.5">
        {(["tag1", "tag2", "tag3"] as const).map((key) => (
          <span key={key} className="rounded-full bg-accent-soft px-2.5 py-1 text-[12px] leading-4 text-accent">
            {t(key)}
          </span>
        ))}
      </div>
      <div className={`${SHEET} mt-3 flex items-center justify-between gap-3 px-3.5 py-2.5`}>
        <span className="truncate font-medium">{t("list")}</span>
        <span className="shrink-0 text-[12px] text-ink/50">{t("listCount")}</span>
      </div>
    </div>
  );
}

function Consent() {
  const t = usePicture();
  const rows = [
    ["email", "yes"],
    ["phone", "yes"],
    ["sms", "no"],
  ] as const;
  return (
    <ul className="mx-6 rounded-2xl border border-dashed border-ink/20 px-3.5 py-1">
      {rows.map(([channel, answer]) => (
        <li key={channel} className="flex items-center justify-between gap-3 py-1.5">
          <span>{t(channel)}</span>
          <span className={answer === "yes" ? "text-good" : "text-bad"}>{t(answer)}</span>
        </li>
      ))}
    </ul>
  );
}

// The same form twice, in each language. The words are in the form's own
// language whichever one the page is in.
function Forms() {
  const t = usePicture();
  return (
    <div className="flex flex-1 flex-col justify-evenly gap-5 pl-11">
      {(["en", "fr"] as const).map((lang) => (
        <div key={lang} lang={lang} className={`${SHEET} overflow-hidden rounded-r-none`}>
          <p className="flex items-center gap-1.5 border-b border-ink/[0.07] px-3.5 py-2 text-[11.5px] leading-4 text-ink/55">
            <span className="size-2 rounded-full bg-ink/15" />
            <span className="size-2 rounded-full bg-ink/15" />
            <span className="ml-1.5">{t(`form_${lang}.language`)}</span>
          </p>
          <div className="p-4">
            <p className="text-[13.5px] font-medium">{t(`form_${lang}.title`)}</p>
            <p className="mt-2.5 rounded-lg px-2.5 py-1.5 text-[12px] text-ink/45 ring-1 ring-ink/12">{t(`form_${lang}.field`)}</p>
            <p className="mt-2 inline-block rounded-full bg-ink px-3 py-1 text-[11.5px] leading-4 font-medium text-white">{t(`form_${lang}.button`)}</p>
          </div>
        </div>
      ))}
    </div>
  );
}

function Payments() {
  const t = usePicture();
  return (
    <div className="relative mx-6 flex flex-col gap-3 sm:mx-12">
      <svg viewBox="0 0 420 110" preserveAspectRatio="none" fill="none" className="absolute inset-x-6 inset-y-3 text-accent-bright max-sm:hidden" style={{ width: "calc(100% - 48px)", height: "calc(100% - 24px)" }}>
        <path d="M0 16 H170 a14 14 0 0 1 14 14 V80 a14 14 0 0 0 14 14 H420" stroke="currentColor" vectorEffect="non-scaling-stroke" />
      </svg>
      <p className="relative self-start rounded-full bg-ink px-4 py-2 text-[12.5px] leading-4 font-medium text-white">{t("payLink")}</p>
      <div className={`${SHEET} relative flex items-center gap-3 px-4 py-3 sm:w-[300px] sm:self-end`}>
        <Avatar person={people.sam} size="h-8 w-8 text-[11px]" />
        <span className="min-w-0">
          <span className="block truncate font-medium">{people.sam.name}</span>
          <span className="block text-[12px] leading-4 text-ink/55">{t("payAmount")}</span>
        </span>
        <span className="ml-auto shrink-0 rounded-full bg-positive-soft px-2 py-0.5 text-[11px] font-medium text-good">{t("paid")}</span>
      </div>
    </div>
  );
}

function Tasks() {
  const t = usePicture();
  const rows: ["task1" | "task2" | "task3", boolean, Person][] = [
    ["task1", true, people.jordan],
    ["task2", false, people.dev],
    ["task3", false, people.priya],
  ];
  return (
    <ul className="mx-6 space-y-2">
      {rows.map(([key, done, person]) => (
        <li key={key} className={`${SHEET} flex items-center gap-2.5 rounded-xl px-3 py-1.5`}>
          <span className={`inline-flex size-4 shrink-0 items-center justify-center rounded-[5px] ${done ? "bg-accent text-white" : "ring-1 ring-ink/25"}`}>{done && <Check strokeWidth={3} className="size-2.5" />}</span>
          <span className={`truncate ${done ? "text-ink/40 line-through" : ""}`}>{t(key)}</span>
          <Avatar person={person} size="ml-auto h-5 w-5 text-[8px]" />
        </li>
      ))}
    </ul>
  );
}

function Shifts() {
  const t = usePicture();
  return (
    <div className={`${SHEET} mx-6 p-4`}>
      <p className="font-medium">{t("shift")}</p>
      <p className="text-[12px] text-ink/55">{t("shiftWhen")}</p>
      <div className="mt-3 flex items-center">
        {[people.owen, people.marie, people.sam].map((person) => (
          <span key={person.name} className="-mr-1.5 rounded-full ring-2 ring-white">
            <Avatar person={person} size="h-7 w-7 text-[10px]" />
          </span>
        ))}
        <span className="h-7 w-7 rounded-full border border-dashed border-ink/30 bg-white" />
        <span className="ml-auto text-[12px] text-ink/55">{t("shiftSpots")}</span>
      </div>
    </div>
  );
}

function Petition() {
  const t = usePicture();
  return (
    <div className={`${SHEET} ml-11 rounded-r-none p-4`}>
      <p className="font-medium">{t("petition")}</p>
      <div className="mt-3 h-2 overflow-hidden rounded-full bg-ink/[0.07]">
        <div className="h-full w-[72%] rounded-full bg-accent" />
      </div>
      <p className="mt-2 text-[12px] text-ink/55">{t("petitionCount")}</p>
    </div>
  );
}

// Two rows of members drifting in opposite directions. Each row is written
// twice so that it loops without a gap.
function Memberships() {
  const t = usePicture();
  const states = [
    ["active", people.marie],
    ["renewed", people.owen],
    ["ending", people.priya],
    ["active", people.dev],
    ["renewed", people.sam],
    ["ending", people.jordan],
  ] as const;
  return (
    <div className="space-y-3 overflow-hidden py-2 [mask-image:linear-gradient(90deg,transparent,#000_10%,#000_90%,transparent)]">
      {[states, [...states].reverse()].map((row, r) => (
        <div key={r} className={`flex w-max animate-marquee motion-reduce:animate-none ${r === 1 ? "[animation-direction:reverse]" : ""}`}>
          {[...row, ...row].map(([state, person], i) => (
            <span key={i} className="mr-2.5 flex items-center gap-2 rounded-full py-1.5 pr-4 pl-1.5 whitespace-nowrap ring-1 ring-ink/10 ring-inset">
              <Avatar person={person} />
              {person.name}
              <span className={`text-[12px] ${state === "ending" ? "text-star" : "text-good"}`}>{t(state)}</span>
            </span>
          ))}
        </div>
      ))}
    </div>
  );
}
