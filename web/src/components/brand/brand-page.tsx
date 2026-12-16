import { useFormatter, useTranslations } from "next-intl";
import Image from "next/image";
import type { ReactNode, SVGProps } from "react";

import { ART } from "@/components/docs/iso-art";
import { HelpLayout, PageHeading } from "@/components/help/help-layout";
import {
  ArrowRight,
  BoltSolid,
  Briefcase,
  Building,
  Chat,
  Check,
  Globe,
  Home,
  Inbox,
  KeyRound,
  Ledger,
  LifebuoySolid,
  Lock,
  Mail,
  Shield,
  Users,
} from "@/components/ui/icons";
import { Logo, WritMark } from "@/components/ui/logo";
import { Pill } from "@/components/ui/pill";
import { bestText, CORE, file, GRADIENT, gradient, KIT, LOGOS, rgb, SECTIONS, SKIES, SOCIAL } from "@/content/brand/brand";
import type { LegalSlug } from "@/content/legal/types";
import { mailTo } from "@/lib/contact";

import { Swatch } from "./swatch";

type SectionKey = (typeof SECTIONS)[number];

const CARD = "rounded-[20px] ring-1 ring-ink/[0.08] ring-inset";
const WELL = "flex items-center justify-center overflow-hidden rounded-[14px] ring-1 ring-ink/[0.05] ring-inset";
const GRID =
  "bg-accent-soft/50 [background-image:linear-gradient(rgb(44_106_143/0.09)_1px,transparent_1px),linear-gradient(90deg,rgb(44_106_143/0.09)_1px,transparent_1px)] [background-size:28px_28px] [background-position:center]";
const NIGHT = "linear-gradient(160deg, #3B4650, #000000)";

const DownloadIcon = (p: SVGProps<SVGSVGElement>) => (
  <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.75" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true" {...p}>
    <path d="M4 17v2a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2v-2M7 11l5 5 5-5M12 4v12" />
  </svg>
);

const Cross = ({ className }: { className: string }) => (
  <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" aria-hidden="true" className={className}>
    <path d="M6 6l12 12M18 6 6 18" />
  </svg>
);

/** How Writ looks and sounds, and its logo to download. */
export function BrandPage({ legal }: { legal: Record<LegalSlug, string> }) {
  const t = useTranslations("Brand");
  return (
    <HelpLayout
      bar={<p className="flex h-full items-center text-sm font-medium">{t("bar")}</p>}
      groups={[{ title: t("bar"), links: SECTIONS.map((id) => ({ label: t(`sections.${id}`), href: `/brand#${id}` })) }]}
      sections={[]}
      legal={legal}
    >
      <div className="max-w-[760px]">
        <PageHeading
          eyebrow={t("eyebrow")}
          title={t("title")}
          subtitle={t("subtitle")}
          action={
            <Pill href={file(KIT.file)}>
              <DownloadIcon className="size-4" />
              {t("kit")}
            </Pill>
          }
        />
      </div>
      <div className="mt-16">
        <Section id="overview">
          <Overview />
        </Section>
        <Section id="logo" intro>
          <Logos />
        </Section>
        <Section id="misuse" intro>
          <Misuse />
        </Section>
        <Section id="mark" intro>
          <Mark />
        </Section>
        <Section id="colour" intro>
          <Colour />
        </Section>
        <Section id="type" intro>
          <Type />
        </Section>
        <Section id="icons" intro>
          <Icons />
        </Section>
        <Section id="illustration" intro>
          <Illustration />
        </Section>
        <Section id="voice" intro>
          <Voice />
        </Section>
        <Section id="naming" intro>
          <Naming />
        </Section>
        <Section id="downloads" intro>
          <Downloads />
        </Section>
      </div>
    </HelpLayout>
  );
}

function Section({ id, intro, children }: { id: SectionKey; intro?: boolean; children: ReactNode }) {
  const t = useTranslations("Brand");
  return (
    <section id={id} className="mt-16 scroll-mt-16 border-t border-ink/[0.07] pt-12 first:mt-0 first:border-t-0 first:pt-0">
      <h2 className="text-[30px] leading-[1.15] font-medium tracking-[-0.035em]">{t(`sections.${id}`)}</h2>
      {intro && <p className="mt-2 max-w-[620px] text-base leading-[1.65] tracking-[-0.01em] text-ink/60">{t(`intros.${id as Exclude<SectionKey, "overview">}`)}</p>}
      <div className="mt-8">{children}</div>
    </section>
  );
}

function Overview() {
  const t = useTranslations("Brand.overview");
  const values = [
    { key: "simple", Icon: BoltSolid },
    { key: "trusted", Icon: Shield },
    { key: "warm", Icon: LifebuoySolid },
  ] as const;
  return (
    <>
      <div className="relative overflow-hidden rounded-[28px] px-6 py-10 sm:px-10 sm:py-14 md:min-h-[360px]" style={{ backgroundImage: gradient("180deg") }}>
        <div aria-hidden="true" className="absolute top-1/2 left-[75%] size-0 max-md:hidden">
          {[278, 378, 490].map((size, i) => (
            <span
              key={size}
              className="absolute -translate-1/2 rounded-full border-[1.5px] border-white"
              style={{ width: size, height: size, opacity: 0.9 - i * 0.25 }}
            />
          ))}
          <WritMark className="absolute h-[124px] w-auto max-w-none -translate-1/2" />
        </div>
        <div className="relative max-w-[450px]">
          <p className="text-xs leading-5 font-medium tracking-[0.14em] text-ink/55 uppercase">{t("idea")}</p>
          <p className="mt-3 text-[clamp(32px,4.2vw,48px)] leading-[1.05] font-medium tracking-[-0.04em] text-balance">{t("title")}</p>
          <p className="mt-4 text-[17px] leading-[1.6] tracking-[-0.01em] text-pretty text-ink/70">{t("body")}</p>
        </div>
      </div>
      <ul className="mt-5 grid gap-4 md:grid-cols-3">
        {values.map(({ key, Icon }) => (
          <li key={key} className={`${CARD} p-6`}>
            <span className="flex size-10 items-center justify-center rounded-xl bg-accent-soft text-accent">
              <Icon className="size-5" />
            </span>
            <p className="mt-4 text-[17px] font-medium tracking-[-0.02em]">{t(`${key}.title`)}</p>
            <p className="mt-1.5 text-[14.5px] leading-[1.6] text-ink/60">{t(`${key}.body`)}</p>
          </li>
        ))}
      </ul>
    </>
  );
}

/** A small button that downloads a picture. */
function PngButton({ name, label }: { name: string; label: string }) {
  const t = useTranslations("Brand");
  return (
    <a
      href={file(name)}
      download
      aria-label={t("download", { name: label })}
      className="press flex h-8 shrink-0 items-center gap-1.5 rounded-full bg-accent-soft px-3 text-[13px] font-medium text-accent transition-colors hover:bg-accent hover:text-white focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ink"
    >
      <DownloadIcon className="size-3.5" />
      PNG
    </a>
  );
}

function Logos() {
  const t = useTranslations("Brand.logo");
  const cards = [
    { key: "logo", background: "#fff", art: <Logo className="origin-center scale-[2.2]" /> },
    { key: "white", background: NIGHT, art: <Logo className="origin-center scale-[2.2] text-white" /> },
    { key: "mark", background: gradient("180deg"), art: <WritMark className="h-[76px] w-auto" /> },
    { key: "wordmark", background: "#f3f5f7", art: <span className="font-serif text-[76px] leading-none tracking-[-0.01em]">Writ</span> },
  ] as const;
  return (
    <>
      <ul className="grid gap-4 sm:grid-cols-2">
        {cards.map(({ key, background, art }) => (
          <li key={key} className={`${CARD} p-2`}>
            <div aria-hidden="true" className={`${WELL} h-52`} style={{ background }}>
              {art}
            </div>
            <div className="flex items-center justify-between gap-3 px-3 pt-4 pb-3">
              <div>
                <p className="text-[15px] font-medium">{t(`${key}.title`)}</p>
                <p className="text-[13.5px] text-ink/55">{t(`${key}.use`)}</p>
              </div>
              <PngButton name={LOGOS[key]} label={t(`${key}.title`)} />
            </div>
          </li>
        ))}
      </ul>
      <div className="mt-4 grid gap-4 lg:grid-cols-[1.4fr_1fr]">
        <div className={`${CARD} p-6`}>
          <h3 className="text-base font-medium">{t("space.title")}</h3>
          <p className="mt-1 text-[14.5px] leading-[1.55] text-ink/60">{t("space.body")}</p>
          <div aria-hidden="true" className={`${WELL} ${GRID} mt-5 h-[194px]`}>
            <div className="relative border border-dashed border-accent/60 p-10 text-xs text-accent">
              <Logo className="text-ink [zoom:1.6]" />
              <span className="absolute top-3 left-1/2 -translate-x-1/2">x</span>
              <span className="absolute bottom-3 left-1/2 -translate-x-1/2">x</span>
              <span className="absolute top-1/2 left-4 -translate-y-1/2">x</span>
              <span className="absolute top-1/2 right-4 -translate-y-1/2">x</span>
            </div>
          </div>
        </div>
        <div className={`${CARD} p-6`}>
          <h3 className="text-base font-medium">{t("size.title")}</h3>
          <p className="mt-1 text-[14.5px] leading-[1.55] text-ink/60">{t("size.body")}</p>
          <div className="mt-3 flex items-center justify-between gap-4 border-b border-ink/[0.07] py-5">
            <Logo />
            <span className="text-xs text-ink/55">{t("size.logo")}</span>
          </div>
          <div className="flex items-center justify-between gap-4 py-5">
            <WritMark className="w-4" />
            <span className="text-xs text-ink/55">{t("size.mark")}</span>
          </div>
        </div>
      </div>
    </>
  );
}

/** A tick or a cross before a caption. */
function Badge({ good }: { good: boolean }) {
  return (
    <span className={`flex size-5 shrink-0 items-center justify-center rounded-full ${good ? "bg-positive-soft text-good" : "bg-bad/10 text-bad"}`}>
      {good ? <Check className="size-3" /> : <Cross className="size-3" />}
    </span>
  );
}

function Misuse() {
  const t = useTranslations("Brand.misuse");
  const w = "h-14 w-auto";
  const items: { key: "stretch" | "recolour" | "rotate" | "effects" | "busy" | "contrast"; background: string; art: ReactNode }[] = [
    { key: "stretch", background: "#f3f5f7", art: <WritMark className={`${w} scale-x-150 scale-y-75`} /> },
    { key: "recolour", background: "#f3f5f7", art: <WritMark className={`${w} text-[#8a5cf6]`} /> },
    { key: "rotate", background: "#f3f5f7", art: <WritMark className={`${w} -rotate-[24deg]`} /> },
    { key: "effects", background: "#f3f5f7", art: <WritMark className={`${w} drop-shadow-[7px_7px_1px_rgb(0_0_0/0.35)]`} /> },
    { key: "busy", background: "repeating-linear-gradient(45deg, #3B4650 0 14px, #F4D6BE 14px 28px, #B4A3E0 28px 42px)", art: <WritMark className={w} /> },
    { key: "contrast", background: "#AFD7ED", art: <WritMark className={`${w} text-[#9ecbe4]`} /> },
  ];
  return (
    <ul className="grid gap-4 sm:grid-cols-2 lg:grid-cols-3">
      {items.map(({ key, background, art }) => (
        <li key={key} className={`${CARD} p-2`}>
          <div aria-hidden="true" className={`${WELL} h-36`} style={{ background }}>
            {art}
          </div>
          <p className="flex items-center gap-2 px-2.5 pt-3 pb-2 text-[13.5px] font-medium">
            <Badge good={false} />
            {t(key)}
          </p>
        </li>
      ))}
    </ul>
  );
}

function Mark() {
  const t = useTranslations("Brand.mark");
  const items = [
    { key: "white", background: "#fff", className: "" },
    { key: "sky", background: "#AFD7ED", className: "" },
    { key: "dawn", background: "#F4D6BE", className: "" },
    { key: "black", background: NIGHT, className: "text-white" },
  ] as const;
  return (
    <>
      <ul className="grid gap-4 sm:grid-cols-2 lg:grid-cols-4">
        {items.map(({ key, background, className }) => (
          <li key={key} className={`${CARD} p-2`}>
            <div aria-hidden="true" className={`${WELL} h-36`} style={{ background }}>
              <WritMark className={`h-14 w-auto ${className}`} />
            </div>
            <p className="flex items-center gap-2 px-2.5 pt-3 pb-2 text-[13.5px] font-medium">
              <Badge good />
              {t(key)}
            </p>
          </li>
        ))}
      </ul>
      <div className={`${CARD} mt-4 flex flex-wrap items-end justify-between gap-6 p-6`}>
        <ul aria-hidden="true" className="flex items-end gap-3 sm:gap-6">
          {[16, 24, 32, 48, 72].map((size) => (
            <li key={size} className="flex flex-col items-center gap-2 text-xs text-ink/55 tabular-nums">
              <WritMark className="text-ink" style={{ width: size }} />
              {size}
            </li>
          ))}
        </ul>
        <p className="max-w-[345px] text-[14.5px] leading-[1.55] text-ink/60">{t("sizes")}</p>
      </div>
    </>
  );
}

function Colour() {
  const t = useTranslations("Brand.colour");
  const format = useFormatter();
  const swatch = (key: (typeof CORE)[number]["key"] | (typeof SKIES)[number]["key"], hex: string) => {
    const { text, ratio } = bestText(hex);
    return (
      <li key={key} className={`${CARD} p-2`}>
        <Swatch
          hex={hex}
          text={text}
          ratio={`${format.number(ratio, { minimumFractionDigits: 1, maximumFractionDigits: 1 })}:1`}
          copy={t("copy", { hex, name: t(`names.${key}`) })}
          copied={t("copied")}
        />
        <div className="px-2 pt-3 pb-2">
          <p className="text-[15px] font-medium">{t(`names.${key}`)}</p>
          <p className="mt-0.5 text-xs leading-[18px] text-ink/55 tabular-nums">
            {hex} · <span className="whitespace-nowrap">{t("rgb", { value: rgb(hex).join(" ") })}</span>
          </p>
          <p className="mt-1.5 text-[13.5px] leading-[1.4] text-ink/60">{t(`uses.${key}`)}</p>
        </div>
      </li>
    );
  };
  return (
    <>
      <h3 className="text-[13.5px] font-medium">{t("core")}</h3>
      <ul className="mt-3 grid gap-4 sm:grid-cols-3">{CORE.map(({ key, hex }) => swatch(key, hex))}</ul>
      <h3 className="mt-8 text-[13.5px] font-medium">{t("skies")}</h3>
      <ul className="mt-3 grid grid-cols-2 gap-4 lg:grid-cols-5">{SKIES.map(({ key, hex }) => swatch(key, hex))}</ul>
      <div className={`${CARD} mt-6 p-6`}>
        <h3 className="text-base font-medium">{t("gradient")}</h3>
        <div aria-hidden="true" className="mt-4 h-20 rounded-[14px]" style={{ backgroundImage: gradient("90deg") }} />
        <ul className="mt-3 grid grid-cols-2 gap-x-3 gap-y-1 text-xs text-ink/55 tabular-nums sm:grid-cols-5">
          {GRADIENT.map(([hex, at]) => (
            <li key={hex}>
              {hex} · {at}%
            </li>
          ))}
        </ul>
        <h3 className="mt-6 text-[13.5px] font-medium">{t("proportion")}</h3>
        <div className="mt-2.5 flex h-9 overflow-hidden rounded-[10px] text-[11.5px] leading-9 ring-1 ring-ink/10">
          <span className="w-[55%] truncate bg-white px-3 text-ink/60">{t("parts.white")}</span>
          <span className="w-[20%] truncate bg-[#AFD7ED] px-3 max-sm:px-1">{t("parts.sky")}</span>
          <span className="w-[13%] truncate bg-ink px-3 text-white max-sm:px-1">{t("parts.ink")}</span>
          <span className="w-[12%] truncate bg-accent px-3 text-white max-sm:px-1">{t("parts.accent")}</span>
        </div>
      </div>
    </>
  );
}

const TYPE = [
  { key: "display", spec: "Host Grotesk Regular · 52 / 1.1 · −4%", className: "text-[36px] sm:text-[52px] leading-[1.1] tracking-[-0.04em]" },
  { key: "h1", spec: "Host Grotesk Medium · 42 / 1.08 · −4%", className: "text-[30px] sm:text-[42px] leading-[1.08] font-medium tracking-[-0.04em]" },
  { key: "h2", spec: "Host Grotesk Medium · 30 / 1.15 · −3.5%", className: "text-[26px] sm:text-[30px] leading-[1.15] font-medium tracking-[-0.035em]" },
  { key: "h3", spec: "Host Grotesk Medium · 22 / 1.5 · −3%", className: "text-[22px] leading-[1.5] font-medium tracking-[-0.03em]" },
  { key: "large", spec: "Host Grotesk Regular · 18 / 1.55 · −1.5%", className: "text-lg leading-[1.55] tracking-[-0.015em] text-ink/60" },
  { key: "body", spec: "Host Grotesk Regular · 16 / 1.75 · −1%", className: "text-base leading-7 tracking-[-0.01em] text-ink/[0.74]" },
  { key: "wordmark", spec: "Instrument Serif Regular · −1%", className: "font-serif text-[40px] leading-none tracking-[-0.01em]" },
] as const;

const FONTS = [
  { name: "Host Grotesk", use: "grotesk", href: "https://fonts.google.com/specimen/Host+Grotesk", className: "font-medium tracking-[-0.03em]" },
  { name: "Instrument Serif", use: "serif", href: "https://fonts.google.com/specimen/Instrument+Serif", className: "font-serif" },
] as const;

function Type() {
  const t = useTranslations("Brand.type");
  return (
    <>
      <div className={`${CARD} divide-y divide-ink/[0.07] px-6`}>
        {TYPE.map(({ key, spec, className }) => (
          <div key={key} className="grid items-baseline gap-x-8 gap-y-3 py-6 sm:grid-cols-[180px_1fr]">
            <div>
              <p className="text-sm font-medium">{t(`${key}.name`)}</p>
              <p className="mt-1 text-xs leading-[17px] text-ink/55 tabular-nums">{spec}</p>
            </div>
            <p className={`min-w-0 text-pretty ${className}`}>{key === "wordmark" ? "Writ" : t(`${key}.sample`)}</p>
          </div>
        ))}
      </div>
      <ul className="mt-4 grid gap-4 sm:grid-cols-2">
        {FONTS.map(({ name, use, href, className }) => (
          <li key={name}>
            <a href={href} target="_blank" rel="noreferrer" className={`${CARD} group flex items-center justify-between gap-4 p-5 transition-shadow hover:ring-accent/30`}>
              <span>
                <span className={`block text-2xl ${className}`}>{name}</span>
                <span className="mt-1 block text-[13.5px] text-ink/55">{t(use)}</span>
              </span>
              <ArrowRight className="size-4 shrink-0 text-accent transition-transform group-hover:translate-x-0.5 motion-reduce:transition-none" />
            </a>
          </li>
        ))}
      </ul>
    </>
  );
}

function Icons() {
  const icons = [Users, Briefcase, Mail, Chat, Inbox, Ledger, Building, Globe, Shield, Lock, KeyRound, Home];
  return (
    <ul aria-hidden="true" className="grid grid-cols-3 gap-px overflow-hidden rounded-[20px] bg-ink/[0.07] p-px sm:grid-cols-4 lg:grid-cols-6">
      {icons.map((Icon, i) => (
        <li key={i} className={`flex aspect-square items-center justify-center bg-white ${i === 2 || i === 7 || i === 9 ? "text-accent" : ""} ${CORNERS[i] ?? ""}`}>
          <Icon className="size-7" />
        </li>
      ))}
    </ul>
  );
}

// The grid's corners, rounded at the widest layout.
const CORNERS: Record<number, string> = { 0: "rounded-tl-[19px]", 5: "lg:rounded-tr-[19px]", 6: "lg:rounded-bl-[19px]", 11: "rounded-br-[19px]" };

function Illustration() {
  const t = useTranslations("Brand.illustration");
  return (
    <>
      <ul className="grid gap-4 sm:grid-cols-2">
        {(["laptop", "envelope"] as const).map((key) => {
          const Art = ART[key];
          return (
            <li key={key} className={`${CARD} group p-2`}>
              <div className={`${WELL} ${GRID} h-[300px]`}>
                <Art />
              </div>
              <p className="px-2.5 pt-3.5 pb-2.5 text-[13.5px] font-medium">{t(key)}</p>
            </li>
          );
        })}
      </ul>
      <ul className="mt-5 grid gap-3 text-[14.5px] text-ink/60 sm:grid-cols-3">
        {(["r1", "r2", "r3"] as const).map((key) => (
          <li key={key} className="flex gap-2.5">
            <Check className="mt-[3px] size-4 shrink-0 text-good" />
            {t(key)}
          </li>
        ))}
      </ul>
    </>
  );
}

function Voice() {
  const t = useTranslations("Brand.voice");
  const cell = "flex gap-2.5 text-[14.5px] leading-[1.55]";
  return (
    <div className={`${CARD} overflow-x-auto`}>
      <table className="w-full min-w-[640px] border-collapse text-left">
        <thead>
          <tr className="bg-chrome/60 text-[13px]">
            {(["principle", "say", "avoid"] as const).map((key) => (
              <th key={key} scope="col" className="px-5 py-3 font-medium first:w-[20%] first:rounded-tl-[20px] last:rounded-tr-[20px]">
                {t(key)}
              </th>
            ))}
          </tr>
        </thead>
        <tbody>
          {(["person", "short", "show", "sides"] as const).map((key) => (
            <tr key={key} className="border-t border-ink/[0.07] align-top">
              <th scope="row" className="px-5 py-4 text-[14.5px] leading-[1.55] font-medium">
                {t(`${key}.name`)}
              </th>
              <td className="w-[40%] px-5 py-4">
                <p className={`${cell} text-ink/75`}>
                  <Check className="mt-[3px] size-4 shrink-0 text-good" />
                  {t(`${key}.say`)}
                </p>
              </td>
              <td className="w-[40%] px-5 py-4">
                <p className={`${cell} text-ink/55`}>
                  <Cross className="mt-[4px] size-3.5 shrink-0 text-bad" />
                  {t(`${key}.avoid`)}
                </p>
              </td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

function Naming() {
  const t = useTranslations("Brand.naming");
  return (
    <dl className={`${CARD} divide-y divide-ink/[0.07]`}>
      {(["writ", "mark", "workspace", "people"] as const).map((key) => (
        <div key={key} className="grid gap-x-6 gap-y-1 px-6 py-5 sm:grid-cols-[180px_1.1fr_1fr]">
          <dt className="text-[15px] font-medium">{t(`${key}.name`)}</dt>
          <dd className="text-[14.5px] leading-[1.55] text-ink/60">{t(`${key}.body`)}</dd>
          <dd className="text-[14.5px] leading-[1.55] text-ink/55">
            <span className="sr-only">{t("not")} </span>
            <s className="decoration-bad/50">{t(`${key}.not`)}</s>
          </dd>
        </div>
      ))}
    </dl>
  );
}

function Downloads() {
  const t = useTranslations("Brand.downloads");
  return (
    <>
      <div className={`${CARD} flex flex-wrap items-center gap-4 p-6`}>
        <span aria-hidden="true" className="flex size-12 shrink-0 items-center justify-center rounded-xl" style={{ backgroundImage: gradient("180deg") }}>
          <WritMark className="w-7" />
        </span>
        <div className="min-w-0 flex-1 basis-52">
          <p className="text-base font-medium">{t("kit")}</p>
          <p className="text-[14px] text-ink/55">{t("kitBody")}</p>
        </div>
        <Pill size="sm" href={file(KIT.file)}>
          <DownloadIcon className="size-3.5" />
          {t("button")}
        </Pill>
      </div>
      <ul className="mt-4 grid gap-4 sm:grid-cols-2">
        {SOCIAL.map(({ key, file: name, width, height }) => (
          <li key={key} className={`${CARD} p-2`}>
            <div className={`${WELL} h-36 bg-chrome p-4`}>
              <Image
                src={file(name)}
                alt=""
                width={width}
                height={height}
                unoptimized
                className={`h-auto max-h-28 w-auto max-w-full object-contain ring-1 ring-ink/[0.06] ${key === "profile" ? "rounded-full" : "rounded-lg"}`}
              />
            </div>
            <div className="flex items-center justify-between gap-3 px-3 pt-4 pb-3">
              <div>
                <p className="text-[15px] font-medium">{t(key)}</p>
                <p className="text-xs text-ink/55 tabular-nums">
                  {width} × {height}
                </p>
              </div>
              <PngButton name={name} label={t(key)} />
            </div>
          </li>
        ))}
      </ul>
      <p className="mt-8 text-[15px] leading-[1.6] text-ink/60">
        {t.rich("ask", {
          link: (chunks) => (
            <a href={mailTo(t("subject"))} className="text-ink underline decoration-ink/25 underline-offset-4 hover:decoration-ink/60">
              {chunks}
            </a>
          ),
        })}
      </p>
    </>
  );
}
