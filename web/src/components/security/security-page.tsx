import { useTranslations } from "next-intl";
import type { ComponentType, ReactNode, SVGProps } from "react";

import { HelpLayout, PageHeading, PageSectionBlock, prose, textLink } from "@/components/help/help-layout";
import { Closing } from "@/components/landing/sections";
import { Check, KeyRound, Ledger, Lock, Mail, MapleLeaf, Phone, Shield, Users } from "@/components/ui/icons";
import { WritMark } from "@/components/ui/logo";
import { Pill } from "@/components/ui/pill";
import { gradient } from "@/content/brand/brand";
import { LEGAL_TABS, type LegalSlug } from "@/content/legal/types";
import { Link } from "@/i18n/navigation";
import { mailTo } from "@/lib/contact";

import { ACCESS, allowed, ROLES } from "./access";

const SECTIONS = ["apart", "canada", "signIn", "roles", "log", "files", "control", "status", "report"] as const;

const CARD = "rounded-[20px] ring-1 ring-ink/[0.08] ring-inset";

/** How Writ protects what organisations keep in it. */
export function SecurityPage({ legal }: { legal: Record<LegalSlug, string> }) {
  const t = useTranslations("Security");
  const contact = useTranslations("Contact");
  const link = (href: string) =>
    function TextLink(chunks: ReactNode) {
      return (
        <Link href={href} className={textLink}>
          {chunks}
        </Link>
      );
    };
  return (
    <HelpLayout
      bar={<p className="flex h-full items-center text-sm font-medium">{t("bar")}</p>}
      groups={[
        { title: t("bar"), links: SECTIONS.map((id) => ({ label: t(`sections.${id}`), href: `/security#${id}` })) },
        { title: t("policies"), links: LEGAL_TABS.map((slug) => ({ label: legal[slug], href: `/${slug}` })) },
      ]}
      sections={SECTIONS.map((id) => ({ id, label: t(`sections.${id}`) }))}
      legal={legal}
      after={<Closing demoHref={mailTo(contact("cards.demo.title"))} />}
    >
      <PageHeading
        eyebrow={t("bar")}
        title={t("title")}
        subtitle={t("subtitle")}
        action={
          <Pill href={mailTo(t("report.subject"))}>
            <Shield className="size-4" />
            {t("report.button")}
          </Pill>
        }
      />
      <Hero />

      <PageSectionBlock id="apart" title={t("sections.apart")}>
        <p className={`mt-3 ${prose}`}>{t("apart.intro")}</p>
        <Walls />
        <Points section="apart" keys={["p1", "p2", "p3"]} />
      </PageSectionBlock>

      <PageSectionBlock id="canada" title={t("sections.canada")}>
        <p className={`mt-3 ${prose}`}>{t("canada.intro")}</p>
        <Points section="canada" keys={["p1", "p2", "p3"]} />
        <p className={`mt-4 ${prose}`}>{t.rich("canada.more", { link: link("/subprocessors") })}</p>
      </PageSectionBlock>

      <PageSectionBlock id="signIn" title={t("sections.signIn")}>
        <p className={`mt-3 ${prose}`}>{t("signIn.intro")}</p>
        <Methods />
        <Points section="signIn" keys={["p1", "p2", "p3"]} />
        <p className={`mt-4 ${prose}`}>{t.rich("signIn.more", { link: link("/docs/sign-in") })}</p>
      </PageSectionBlock>

      <PageSectionBlock id="roles" title={t("sections.roles")}>
        <p className={`mt-3 ${prose}`}>{t("roles.intro")}</p>
        <Access />
      </PageSectionBlock>

      <PageSectionBlock id="log" title={t("sections.log")}>
        <p className={`mt-3 ${prose}`}>{t("log.intro")}</p>
        <Log />
      </PageSectionBlock>

      <PageSectionBlock id="files" title={t("sections.files")}>
        <p className={`mt-3 ${prose}`}>{t("files.intro")}</p>
        <Points section="files" keys={["p1", "p2", "p3", "p4"]} />
      </PageSectionBlock>

      <PageSectionBlock id="control" title={t("sections.control")}>
        <p className={`mt-3 ${prose}`}>{t("control.intro")}</p>
        <Points section="control" keys={["p1", "p2", "p3"]} />
        <p className={`mt-4 ${prose}`}>{t.rich("control.more", { link: link("/docs/privacy-data") })}</p>
      </PageSectionBlock>

      <PageSectionBlock id="status" title={t("sections.status")}>
        <p className={`mt-3 ${prose}`}>{t("status.intro")}</p>
        <dl className={`${CARD} mt-5 divide-y divide-ink/[0.07]`}>
          {(["test", "cert", "pilot"] as const).map((key) => (
            <div key={key} className="grid gap-x-6 gap-y-1 px-5 py-4 sm:grid-cols-[180px_1fr]">
              <dt className="text-[15px] font-medium">{t(`status.${key}.title`)}</dt>
              <dd className="text-[14.5px] leading-[1.6] text-ink/60">{t(`status.${key}.body`)}</dd>
            </div>
          ))}
        </dl>
      </PageSectionBlock>

      <PageSectionBlock id="report" title={t("sections.report")}>
        <p className={`mt-3 ${prose}`}>{t("report.intro")}</p>
        <Points section="report" keys={["p1", "p2", "p3"]} />
        <div className="mt-6 flex flex-wrap items-center gap-x-3 gap-y-4 rounded-[20px] bg-chrome/60 p-5 ring-1 ring-ink/[0.08]">
          <Mail className="size-5 shrink-0 text-accent" />
          <p className="min-w-[200px] flex-1 text-[15px] leading-[22.5px] text-ink/70">{t("report.strip")}</p>
          <Pill size="sm" href={mailTo(t("report.subject"))} className="h-9">
            {t("report.button")}
          </Pill>
        </div>
      </PageSectionBlock>
    </HelpLayout>
  );
}

function Hero() {
  const t = useTranslations("Security.hero");
  const cards: { key: "apart" | "canada" | "signIn"; Icon: ComponentType<SVGProps<SVGSVGElement>> }[] = [
    { key: "apart", Icon: Lock },
    { key: "canada", Icon: MapleLeaf },
    { key: "signIn", Icon: KeyRound },
  ];
  return (
    <>
      <div className="relative mt-10 overflow-hidden rounded-[28px] px-6 py-10 sm:px-10 sm:py-12" style={{ backgroundImage: gradient("180deg") }}>
        <div aria-hidden="true" className="absolute top-1/2 right-[18%] size-0 max-sm:hidden">
          {[150, 220, 300].map((size, i) => (
            <span
              key={size}
              className="absolute -translate-1/2 rounded-full border-[1.5px] border-white"
              style={{ width: size, height: size, opacity: 0.9 - i * 0.25 }}
            />
          ))}
          <svg viewBox="0 0 48 56" className="absolute h-[104px] w-auto max-w-none -translate-1/2">
            <path d="M24 2 44 9.5V27c0 13.5-8.6 22.6-20 27C12.6 49.6 4 40.5 4 27V9.5Z" fill="#fff" stroke="#2c6a8f" strokeWidth="1.5" strokeLinejoin="round" />
          </svg>
          <WritMark className="absolute h-[26px] w-auto max-w-none -translate-x-1/2 -translate-y-[58%]" />
        </div>
        <div className="relative max-w-[390px]">
          <p className="text-[clamp(28px,3.6vw,38px)] leading-[1.08] font-medium tracking-[-0.04em] text-balance">{t("title")}</p>
          <p className="mt-3 text-base leading-[1.6] tracking-[-0.01em] text-pretty text-ink/70">{t("body")}</p>
        </div>
      </div>
      <ul className="mt-4 grid gap-4 sm:grid-cols-3">
        {cards.map(({ key, Icon }) => (
          <li key={key} className={`${CARD} p-5`}>
            <span className="flex size-10 items-center justify-center rounded-xl bg-accent-soft text-accent">
              <Icon className="size-5" />
            </span>
            <p className="mt-4 text-base font-medium tracking-[-0.02em]">{t(`${key}.title`)}</p>
            <p className="mt-1 text-[14.5px] leading-[1.55] text-ink/60">{t(`${key}.body`)}</p>
          </li>
        ))}
      </ul>
    </>
  );
}

type Pointed = { apart: "p1" | "p2" | "p3"; canada: "p1" | "p2" | "p3"; signIn: "p1" | "p2" | "p3"; files: "p1" | "p2" | "p3" | "p4"; control: "p1" | "p2" | "p3"; report: "p1" | "p2" | "p3" };

function Points<S extends keyof Pointed>({ section, keys }: { section: S; keys: Pointed[S][] }) {
  const t = useTranslations("Security");
  return (
    <ul className="mt-5 space-y-3">
      {keys.map((key) => (
        <li key={key} className={`flex gap-3 ${prose}`}>
          <Check className="mt-1.5 size-4 shrink-0 text-good" />
          <span>{t.rich(`${section}.${key}` as "apart.p1", { b: (chunks) => <strong className="font-medium text-ink">{chunks}</strong> })}</span>
        </li>
      ))}
    </ul>
  );
}

// Three organisations side by side, one of them yours: the others' people
// are behind a wall. Names are fictional.
function Walls() {
  const t = useTranslations("Security.walls");
  return (
    <div
      role="img"
      aria-label={t("label")}
      className="mt-6 grid gap-3 rounded-[20px] bg-accent-soft/50 p-4 ring-1 ring-accent/10 ring-inset [background-image:linear-gradient(rgb(44_106_143/0.09)_1px,transparent_1px),linear-gradient(90deg,rgb(44_106_143/0.09)_1px,transparent_1px)] [background-position:center] [background-size:28px_28px] sm:grid-cols-3 sm:p-6"
    >
      {(["yours", "other1", "other2"] as const).map((key) => {
        const yours = key === "yours";
        return (
          <div key={key} className={`rounded-2xl bg-white p-4 ${yours ? "ring-[1.5px] ring-accent" : "ring-1 ring-ink/[0.08]"}`}>
            <p className="flex items-center gap-2 text-[13.5px] font-medium">
              {yours ? <Users className="size-4 text-accent" /> : <Lock className="size-4 text-ink/40" />}
              {t(key)}
            </p>
            <div className="mt-4 space-y-2.5">
              {[72, 56, 64].map((width) => (
                <div key={width} className="flex items-center gap-2">
                  <span className={`size-5 rounded-full ${yours ? "bg-accent-bright" : "bg-ink/[0.06]"}`} />
                  <span className={`h-2 rounded-full ${yours ? "bg-accent/25" : "bg-ink/[0.06]"}`} style={{ width: `${width}%` }} />
                </div>
              ))}
            </div>
            <p className={`mt-4 text-xs ${yours ? "text-accent" : "text-ink/55"}`}>{yours ? t("seen") : t("hidden")}</p>
          </div>
        );
      })}
    </div>
  );
}

function Methods() {
  const t = useTranslations("Security.signIn.methods");
  const items = [
    { key: "passkey", Icon: KeyRound },
    { key: "app", Icon: Phone },
    { key: "key", Icon: Lock },
  ] as const;
  return (
    <ul className="mt-5 grid gap-3 sm:grid-cols-3">
      {items.map(({ key, Icon }) => (
        <li key={key} className={`${CARD} p-4`}>
          <Icon className="size-5 text-accent" />
          <p className="mt-3 text-[15px] font-medium">{t(`${key}.title`)}</p>
          <p className="mt-0.5 text-[13.5px] leading-[1.5] text-ink/60">{t(`${key}.body`)}</p>
        </li>
      ))}
    </ul>
  );
}

function Access() {
  const t = useTranslations("Security.roles");
  return (
    <div className={`${CARD} relative mt-5 overflow-x-auto`}>
      <table className="w-full min-w-[560px] border-collapse text-left text-[14.5px]">
        <thead>
          <tr className="bg-chrome/60 text-[13px]">
            <th scope="col" className="rounded-tl-[20px] px-5 py-3 font-medium">
              {t("can")}
            </th>
            {ROLES.map((role) => (
              <th key={role} scope="col" className="px-2 py-3 text-center font-medium last:rounded-tr-[20px] last:pr-5">
                {t(`names.${role}`)}
              </th>
            ))}
          </tr>
        </thead>
        <tbody>
          {ACCESS.map(({ key, permissions }) => (
            <tr key={key} className="border-t border-ink/[0.07]">
              <th scope="row" className="px-5 py-3 leading-[1.45] font-normal text-ink/75">
                {t(`rows.${key}`)}
              </th>
              {ROLES.map((role) => (
                <td key={role} className="px-2 py-3 text-center last:pr-5">
                  {allowed(role, permissions) ? (
                    <>
                      <Check className="mx-auto size-4 text-good" />
                      <span className="sr-only">{t("yes")}</span>
                    </>
                  ) : (
                    <>
                      <span aria-hidden="true" className="text-ink/30">
                        –
                      </span>
                      <span className="sr-only">{t("no")}</span>
                    </>
                  )}
                </td>
              ))}
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

// A few lines of an activity log, with fictional people.
function Log() {
  const t = useTranslations("Security.log");
  return (
    <figure className={`${CARD} mt-5 p-2`}>
      <ul className="divide-y divide-ink/[0.06] rounded-[14px] bg-chrome/60 px-4">
        {(["e1", "e2", "e3"] as const).map((key) => (
          <li key={key} className="flex items-start gap-3 py-3.5">
            <Ledger className="mt-0.5 size-4 shrink-0 text-accent" />
            <span className="min-w-0 flex-1 text-[14.5px] leading-[1.45]">{t(`${key}.what`)}</span>
            <span className="shrink-0 text-xs leading-5 text-ink/55 tabular-nums">{t(`${key}.when`)}</span>
          </li>
        ))}
      </ul>
      <figcaption className="px-3 pt-3 pb-2 text-[13px] text-ink/55">{t("caption")}</figcaption>
    </figure>
  );
}
