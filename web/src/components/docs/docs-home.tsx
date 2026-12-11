import { useLocale, useTranslations } from "next-intl";

import { HelpLayout } from "@/components/help/help-layout";
import { Closing } from "@/components/landing/sections";
import { ArrowRight } from "@/components/ui/icons";
import { Pill } from "@/components/ui/pill";
import { docs } from "@/content/docs";
import { DOC_GROUPS, type DocSlug } from "@/content/docs/nav";
import type { LegalSlug } from "@/content/legal/types";
import { Link } from "@/i18n/navigation";
import type { Locale } from "@/i18n/routing";
import { mailTo } from "@/lib/contact";

import { ResourceTabs, useDocGroups } from "./docs-nav";
import { ART } from "./iso-art";

const CARDS: { slug: DocSlug; art: keyof typeof ART }[] = [
  { slug: "quickstart", art: "laptop" },
  { slug: "contacts", art: "cards" },
  { slug: "casework", art: "steps" },
  { slug: "email", art: "envelope" },
];

// The faint grid behind the heading and the drawings.
const GRID =
  "[background-image:linear-gradient(rgb(44_106_143/0.09)_1px,transparent_1px),linear-gradient(90deg,rgb(44_106_143/0.09)_1px,transparent_1px)] [background-size:28px_28px] [background-position:center]";

/** The documentation's first page. */
export function DocsHome({ legal }: { legal: Record<LegalSlug, string> }) {
  const t = useTranslations("Docs");
  const contact = useTranslations("Contact");
  const locale = useLocale() as Locale;
  return (
    <HelpLayout bar={<ResourceTabs current="docs" />} groups={useDocGroups("introduction")} sections={[]} legal={legal} after={<Closing demoHref={mailTo(contact("cards.demo.title"))} />}>
      <div className="max-w-[920px]">
        <header className="relative overflow-hidden rounded-[28px] bg-[linear-gradient(180deg,#d9edfd_0%,#eef5fb_45%,#fdf1e6_100%)] px-6 pt-10 pb-12 text-center md:px-10 md:pt-14">
          <div aria-hidden="true" className={`absolute inset-0 opacity-60 [mask-image:radial-gradient(70%_80%_at_50%_30%,black,transparent)] ${GRID}`} />
          <p className="relative text-[13.5px] leading-5 font-medium text-accent">{t("tabs.docs")}</p>
          <h1 className="relative mx-auto mt-3 max-w-[620px] text-[clamp(34px,4.2vw,52px)] leading-[1.05] font-medium tracking-[-0.045em] text-balance">{t("title")}</h1>
          <p className="relative mx-auto mt-4 max-w-[560px] text-[17px] leading-[1.55] tracking-[-0.015em] text-pretty text-ink/65">{t("subtitle")}</p>
          <div className="relative mt-7 flex flex-wrap justify-center gap-2.5">
            <Pill size="md" href="/docs/quickstart">
              {t("start")}
              <ArrowRight className="size-4" />
            </Pill>
            <Pill size="md" href="/docs/casework" variant="solid-inverse" className="ring-1 ring-ink/10">
              {t("second")}
            </Pill>
          </div>
        </header>

        <ul className="mt-8 grid gap-x-5 gap-y-8 sm:grid-cols-2">
          {CARDS.map(({ slug, art }) => {
            const Art = ART[art];
            return (
              <li key={slug}>
                <Link href={`/docs/${slug}`} className="group block rounded-[20px]">
                  <div className={`flex aspect-[16/10] items-center justify-center overflow-hidden rounded-[20px] bg-accent-soft/50 ring-1 ring-accent/[0.12] transition-shadow duration-300 ring-inset group-hover:ring-accent/30 ${GRID}`}>
                    <Art />
                  </div>
                  <p className="mt-4 flex items-center gap-1.5 text-[17px] leading-6 font-medium tracking-[-0.02em]">
                    {docs[locale][slug].title}
                    <ArrowRight className="size-4 -translate-x-1 text-accent opacity-0 transition group-hover:translate-x-0 group-hover:opacity-100 motion-reduce:transition-none" />
                  </p>
                  <p className="mt-1 text-[15px] leading-[1.55] text-ink/60">{docs[locale][slug].description}</p>
                </Link>
              </li>
            );
          })}
        </ul>

        <h2 className="mt-16 text-2xl font-medium tracking-[-0.03em]">{t("browse")}</h2>
        <div className="mt-6 grid gap-10 sm:grid-cols-2">
          {DOC_GROUPS.map(({ key, pages }) => (
            <section key={key} aria-labelledby={`topic-${key}`}>
              <h3 id={`topic-${key}`} className="text-[13px] font-semibold">
                {t(`groups.${key}`)}
              </h3>
              <ul className="mt-3 space-y-2.5">
                {pages.map((slug) => (
                  <li key={slug}>
                    <Link href={`/docs/${slug}`} className="group block">
                      <span className="text-[14.5px] font-medium text-ink/85 transition-colors group-hover:text-accent">{docs[locale][slug].title}</span>
                      <span className="mt-0.5 block text-[13.5px] leading-[1.45] text-ink/55">{docs[locale][slug].description}</span>
                    </Link>
                  </li>
                ))}
              </ul>
            </section>
          ))}
        </div>

        <div className="mt-16 flex flex-wrap items-center justify-between gap-4 rounded-[20px] bg-chrome/60 p-6 ring-1 ring-ink/[0.06] ring-inset sm:px-7">
          <div>
            <p className="text-base font-medium tracking-[-0.015em]">{t("stuck.title")}</p>
            <p className="mt-1 text-[14.5px] text-ink/60">{t("stuck.body")}</p>
          </div>
          <Pill size="md" href={mailTo(t("stuck.subject"))} variant="solid-inverse" className="ring-1 ring-ink/10">
            {t("stuck.button")}
          </Pill>
        </div>
      </div>
    </HelpLayout>
  );
}
