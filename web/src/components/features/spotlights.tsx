import { useFormatter, useLocale, useTranslations } from "next-intl";

import { BrandLogo } from "@/components/landing/brand-logos";
import { Avatar, people, type Person } from "@/components/landing/mocks";
import { Check, Lock, MailSolid, PhoneSolid } from "@/components/ui/icons";

// The pictures beside the larger feature sections, here and on the
// landing page: each a different shape, so no two look alike. Fictional
// people and numbers. Hidden from screen readers by the section that holds
// them, which says the same in words.

const SHADOW = "shadow-[0_24px_48px_-20px_rgb(24_39_75/0.28),0_4px_12px_-4px_rgb(24_39_75/0.08)]";

// Email: the message itself as a letter, its copy in the other language
// fanned out behind it, and how the send went underneath.
export function MailingPicture() {
  const t = useTranslations("Features.pictures.mailing");
  const other = useTranslations("Features.pictures.mailingOther");
  const format = useFormatter();
  const locale = useLocale();
  const otherLang = locale === "fr" ? "English" : "Français";
  return (
    <div className="flex w-full max-w-[400px] flex-col items-center text-[12.5px] leading-[18px]">
      <div className="relative mt-10 w-full">
        {/* The same email in the other language, behind. */}
        <div className="absolute inset-x-4 -top-10 bottom-6 rotate-[2.5deg] rounded-[20px] bg-white/75 shadow-[0_12px_30px_-16px_rgb(24_39_75/0.3)]">
          <p className="flex items-center justify-between gap-3 px-5 pt-2.5 text-[11px] text-ink/45">
            <span className="truncate font-medium text-ink/60">{other("subject")}</span>
            <span className="shrink-0 rounded-full bg-ink/[0.06] px-2 py-0.5">{otherLang}</span>
          </p>
        </div>

        <div className={`relative overflow-hidden rounded-[20px] bg-white ${SHADOW}`}>
          <div className="flex items-center gap-2.5 bg-[linear-gradient(120deg,#b5daee,#e4eff6_55%,#fdf1e7)] px-5 py-3.5">
            <span className="inline-flex size-8 items-center justify-center rounded-full bg-white text-[10.5px] font-semibold text-accent shadow-sm">LC</span>
            <span className="min-w-0">
              <span className="block truncate font-medium">{t("from")}</span>
              <span className="block text-[11px] text-ink/50">{t("to")}</span>
            </span>
            <span className="ml-auto shrink-0 rounded-full bg-white/80 px-2 py-0.5 text-[11px] font-medium">{locale === "fr" ? "Français" : "English"}</span>
          </div>
          <div className="px-5 pt-4 pb-5">
            <p className="text-[18px] leading-6 font-semibold tracking-[-0.015em]">{t("subject")}</p>
            <div className="mt-3 flex items-center gap-3 rounded-xl ring-1 ring-ink/[0.07] p-2.5">
              <span className="flex w-11 shrink-0 flex-col items-center rounded-lg bg-accent-soft py-1.5 leading-none">
                <span className="text-[9px] font-semibold text-accent uppercase">{t("month")}</span>
                <span className="mt-0.5 text-[17px] font-semibold">12</span>
              </span>
              <span className="min-w-0">
                <span className="block font-medium">{t("when")}</span>
                <span className="block text-[11.5px] text-ink/55">{t("where")}</span>
              </span>
            </div>
            <p className="mt-3.5">{t("greeting")}</p>
            <p className="mt-1 text-ink/60">{t("body")}</p>
            <div className="mt-4 flex items-center justify-between gap-3">
              <span className="rounded-full bg-accent px-4 py-2 text-[12px] leading-4 font-medium whitespace-nowrap text-white">{t("button")}</span>
              <span className="text-[10.5px] text-ink/40 underline underline-offset-2">{t("unsubscribe")}</span>
            </div>
          </div>
        </div>
      </div>

      {/* How the send went: one bar, mostly delivered. */}
      <div className={`mt-3 w-full rounded-2xl bg-white/90 px-4 py-3 backdrop-blur ${SHADOW}`}>
        <div className="flex items-baseline justify-between gap-3">
          <span className="flex items-center gap-1.5 font-medium">
            <Check strokeWidth={2.5} className="size-3.5 text-good" />
            {t("delivered", { count: format.number(1169) })}
          </span>
          <span className="text-[11.5px] text-ink/50">{t("skippedNote", { count: format.number(41) })}</span>
        </div>
        <div className="mt-2 flex h-1.5 gap-0.5 overflow-hidden rounded-full">
          <span className="w-[96.6%] rounded-full bg-good" />
          <span className="flex-1 rounded-full bg-ink/15" />
        </div>
      </div>
    </div>
  );
}

// Social inbox: the conversation itself, straight on the sky, and the
// person it was matched to.
export function InboxPicture() {
  const t = useTranslations("Features.pictures.inbox");
  return (
    <div className="flex w-full max-w-[420px] flex-col gap-3 text-[13.5px] leading-5">
      <div className={`flex items-center gap-2.5 self-center rounded-full bg-white/85 py-1.5 pr-4 pl-1.5 backdrop-blur ${SHADOW}`}>
        <Avatar person={people.priya} size="h-8 w-8 text-[11px]" />
        <span className="min-w-0">
          <span className="block text-[11px] leading-4 text-ink/50">{t("matched")}</span>
          <span className="block truncate font-medium">{people.priya.name}</span>
        </span>
        <span className="ml-1 rounded-full bg-positive-soft px-2 py-0.5 text-[11px] text-good">{t("consent")}</span>
      </div>
      <div className="flex items-end gap-2">
        <span className="inline-flex size-7 shrink-0 items-center justify-center rounded-full bg-white text-[#d62976]">
          <BrandLogo name="instagram" className="size-3.5" />
        </span>
        <p className={`max-w-[78%] rounded-[20px] rounded-bl-md bg-white px-4 py-2.5 ${SHADOW}`}>{t("question")}</p>
      </div>
      <div className="ml-auto max-w-[80%]">
        <p className={`rounded-[20px] rounded-br-md bg-accent px-4 py-2.5 text-white ${SHADOW}`}>{t("reply")}</p>
        <p className="mt-1.5 flex items-center justify-end gap-1 text-[11.5px] text-ink/55">
          <Check strokeWidth={2.5} className="size-3 text-good" />
          {t("sentBy")}
        </p>
      </div>
      <div className="flex items-end gap-2">
        <span className="inline-flex size-7 shrink-0 items-center justify-center rounded-full bg-white text-[#d62976]">
          <BrandLogo name="instagram" className="size-3.5" />
        </span>
        <p className={`rounded-[20px] rounded-bl-md bg-white px-4 py-2.5 ${SHADOW}`}>{t("thanks")}</p>
      </div>
    </div>
  );
}

// Casework: a board of cases by status, each with its topic and when it
// is due. One waiting case has gone quiet; another is being moved to
// Closed, tilted as it is dragged.
export function CasePicture() {
  const t = useTranslations("Features.pictures.caseCard");
  const topics = {
    housing: "bg-[#e7f0f8] text-accent",
    benefits: "bg-[#eef6ec] text-good",
    travel: "bg-[#f3ecfa] text-[#6b4ea0]",
    roads: "bg-[#fbf0e4] text-[#9a5b13]",
  } as const;
  type Case = { n: number; title: "c1" | "c2" | "c3" | "c4" | "c5"; topic: keyof typeof topics; person: Person; due?: "d1" | "d2" | "d4" | "d5"; flag?: boolean };
  const columns: { key: "open" | "waiting" | "closed"; cases: Case[] }[] = [
    { key: "open", cases: [{ n: 151, title: "c1", topic: "housing", person: people.owen, due: "d1" }, { n: 149, title: "c2", topic: "benefits", person: people.sam, due: "d2" }] },
    { key: "waiting", cases: [{ n: 142, title: "c3", topic: "travel", person: people.marie, flag: true }] },
    { key: "closed", cases: [{ n: 131, title: "c5", topic: "roads", person: people.jordan, due: "d5" }] },
  ];
  const card = ({ n, title, topic, person, due, flag }: Case, closed = false) => (
    <>
      <span className="flex items-center justify-between gap-2">
        <span className={`rounded-md px-1.5 py-0.5 text-[10px] font-medium ${topics[topic]}`}>{t(topic)}</span>
        <span className="text-[10px] text-ink/35 tabular-nums">#{n}</span>
      </span>
      <span className={`mt-1.5 block font-medium ${closed ? "text-ink/45 line-through" : ""}`}>{t(title)}</span>
      <span className="mt-2.5 flex items-center gap-1.5 text-[10.5px] text-ink/45">
        <Avatar person={person} size="h-[18px] w-[18px] text-[7px]" />
        {flag ? (<span className="ml-auto rounded-full bg-[#fff4e5] px-1.5 py-0.5 font-medium text-warning">{t("quietFlag")}</span>) : (due && <span className="ml-auto">{t(due)}</span>)}
      </span>
    </>
  );
  return (
    <div className="w-full max-w-[470px] text-[12px] leading-4">
      <div className="mb-3 flex items-center justify-between gap-3 px-1">
        <span className="text-[14px] font-semibold">{t("board")}</span>
        <span className="flex gap-1.5">
          {(["mine", "all"] as const).map((key) => (
            <span key={key} className={`rounded-full px-2.5 py-1 text-[11px] ${key === "all" ? "bg-ink text-white" : "bg-white/70 text-ink/60"}`}>
              {t(key)}
            </span>
          ))}
        </span>
      </div>
      <div className="relative grid grid-cols-2 gap-2.5 sm:grid-cols-3 lg:max-xl:grid-cols-2">
        {columns.map(({ key, cases }) => (
          <div key={key} className={`min-h-[230px] rounded-2xl bg-white/50 p-2 ring-1 ring-white/70 backdrop-blur ${key === "closed" ? "max-sm:hidden lg:max-xl:hidden" : ""}`}>
            <p className="flex items-center gap-1.5 px-1.5 pt-0.5 pb-2 font-medium">
              <span className={`size-1.5 rounded-full ${key === "open" ? "bg-accent" : key === "waiting" ? "bg-warning" : "bg-good"}`} />
              {t(key)}
              <span className="ml-auto text-ink/35 tabular-nums">{cases.length + (key === "waiting" ? 1 : 0)}</span>
            </p>
            <ul className="space-y-2">
              {cases.map((c) => (
                <li key={c.n} className={`rounded-xl bg-white p-2.5 ${c.flag ? "ring-[1.5px] ring-warning/50" : "ring-1 ring-ink/[0.05]"} shadow-[0_6px_14px_-8px_rgb(24_39_75/0.25)]`}>
                  {card(c, key === "closed")}
                </li>
              ))}
              {key === "closed" && <li className="h-[78px] rounded-xl border-[1.5px] border-dashed border-good/35 bg-good/[0.04]" />}
            </ul>
          </div>
        ))}
        {/* The case being dragged from Waiting to Closed. */}
        <div className={`absolute top-[150px] left-[52%] w-[31%] rotate-[5deg] rounded-xl bg-white p-2.5 ring-1 ring-ink/[0.06] max-sm:hidden lg:max-xl:hidden ${SHADOW}`}>
          {card({ n: 138, title: "c4", topic: "benefits", person: people.dev, due: "d4" })}
          <svg viewBox="0 0 24 24" className="absolute -right-2 -bottom-3 size-5 -rotate-[5deg] drop-shadow" aria-hidden="true">
            <path d="M5 3l14 7-6 1.6L10 18z" fill="white" stroke="black" strokeWidth="1.4" strokeLinejoin="round" />
          </svg>
        </div>
      </div>
    </div>
  );
}

// Roles: the contact list as a volunteer sees it. Only her lists show; the
// rest are locked away.
export function RolesPicture() {
  const t = useTranslations("Features.pictures.roles");
  const rows: [Person, boolean][] = [
    [people.owen, true],
    [people.sam, true],
    [people.marie, false],
    [people.dev, false],
    [people.jordan, false],
  ];
  return (
    <div className={`w-full max-w-[400px] overflow-hidden rounded-2xl bg-white text-[13px] leading-5 ${SHADOW}`}>
      <div className="flex items-center justify-between gap-3 border-b border-ink/[0.07] px-4 py-3">
        <span className="flex items-center gap-2">
          <Avatar person={people.priya} size="h-7 w-7 text-[10px]" />
          <span className="font-medium">{t("seesTitle", { name: "Priya" })}</span>
        </span>
        <span className="shrink-0 rounded-full bg-accent px-2 py-0.5 text-[11px] text-white">{t("volunteer")}</span>
      </div>
      <ul className="relative px-4 py-1">
        {rows.map(([person, visible]) => (
          <li key={person.name} className={`flex items-center gap-2.5 border-b border-ink/[0.05] py-2 last:border-0 ${visible ? "" : "blur-[3px] select-none"}`}>
            <Avatar person={person} />
            {person.name}
            <span className="ml-auto text-[11.5px] text-ink/45">{visible ? t("list1") : "••••••"}</span>
          </li>
        ))}
        <li className="absolute inset-x-4 bottom-3 flex justify-center">
          <span className={`flex items-center gap-1.5 rounded-full bg-white px-3 py-1.5 text-[12px] font-medium ${SHADOW}`}>
            <Lock className="size-3.5" />
            {t("hidden")}
          </span>
        </li>
      </ul>
    </div>
  );
}

// Consent: one tile for each channel, each with its own answer and where
// it came from.
export function ConsentPicture() {
  const t = useTranslations("Features.pictures.consentCard");
  const tiles = [
    { key: "email", answer: "yes", Icon: MailSolid },
    { key: "sms", answer: "no", Icon: ChatBubble },
    { key: "phone", answer: "yes", Icon: PhoneSolid },
    { key: "mail", answer: "unknown", Icon: Envelope },
  ] as const;
  const tone = { yes: "text-good", no: "text-bad", unknown: "text-ink/40" } as const;
  return (
    <div className="w-full max-w-[400px] text-[12.5px] leading-[18px]">
      <p className="mb-3 flex items-center gap-2">
        <Avatar person={people.marie} />
        <span className="font-medium">{people.marie.name}</span>
      </p>
      <ul className="grid grid-cols-2 gap-2.5">
        {tiles.map(({ key, answer, Icon }) => (
          <li key={key} className={`rounded-2xl bg-white p-3.5 ${SHADOW}`}>
            <Icon className="size-4 text-ink/70" />
            <span className="mt-3 block text-ink/55">{t(key)}</span>
            <span className={`block text-[17px] leading-6 font-medium ${tone[answer]}`}>{t(answer)}</span>
            <span className="mt-1 block text-[11px] leading-4 text-ink/40">{t(`${key}Source`)}</span>
          </li>
        ))}
      </ul>
    </div>
  );
}

function ChatBubble(props: { className?: string }) {
  return (
    <svg viewBox="0 0 24 24" fill="currentColor" aria-hidden="true" {...props}>
      <path d="M4 5.5A2.5 2.5 0 0 1 6.5 3h11A2.5 2.5 0 0 1 20 5.5v8a2.5 2.5 0 0 1-2.5 2.5H10l-4.2 3.6A.5.5 0 0 1 5 19.2V16a2.5 2.5 0 0 1-1-2z" />
    </svg>
  );
}

function Envelope(props: { className?: string }) {
  return (
    <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.8" aria-hidden="true" {...props}>
      <rect x="3" y="5" width="18" height="14" rx="2" />
      <path d="M3 9h18M8 13h4" />
    </svg>
  );
}
