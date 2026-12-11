import { useFormatter, useLocale, useTranslations } from "next-intl";

import { ResourceTabs } from "@/components/docs/docs-nav";
import { HelpLayout, PageHeading } from "@/components/help/help-layout";
import { useStart } from "@/components/landing/start";
import { entries } from "@/content/changelog/entries";
import type { LegalSlug } from "@/content/legal/types";
import { Link } from "@/i18n/navigation";
import type { Locale } from "@/i18n/routing";

// The changelog, in the help layout: dates down both sides, and each
// entry's date and tags beside what changed, staying in sight while it
// is read.
export function ChangelogPage({ legal }: { legal: Record<LegalSlug, string> }) {
  const t = useTranslations("Changelog");
  const docs = useTranslations("Docs");
  const contact = useTranslations("Contact.nav");
  const locale = useLocale() as Locale;
  const format = useFormatter();
  const start = useStart();
  const dated = entries.map((e) => ({
    ...e,
    label: format.dateTime(new Date(`${e.date}T12:00:00Z`), { day: "numeric", month: "long", year: "numeric", timeZone: "UTC" }),
  }));

  return (
    <HelpLayout
      bar={<ResourceTabs current="changelog" />}
      groups={[
        { title: t("title"), links: dated.map(({ date, label }) => ({ label, href: `/changelog#${date}` })) },
        {
          title: docs("resources"),
          links: [
            { label: docs("tabs.docs"), href: "/docs" },
            { label: contact("faq"), href: "/#faq" },
            { label: contact("contact"), href: "/contact" },
          ],
        },
      ]}
      sections={dated.map(({ date, label }) => ({ id: date, label }))}
      legal={legal}
    >
      <PageHeading eyebrow={docs("resources")} title={t("title")} subtitle={t("subtitle")} />
      <div className="mt-12">
        {dated.map((e) => (
          <section
            key={e.date}
            id={e.date}
            aria-labelledby={`title-${e.date}`}
            className="grid scroll-mt-16 gap-x-10 gap-y-3 border-t border-ink/[0.07] py-10 first:border-t-0 first:pt-0 md:grid-cols-[170px_1fr]"
          >
            <div className="md:sticky md:top-[150px] md:self-start">
              <time dateTime={e.date} className="block text-sm leading-[21px] font-medium">
                {e.label}
              </time>
              <ul className="mt-2 flex flex-wrap gap-1.5">
                {e.tags.map((tag) => (
                  <li key={tag} className="rounded-full bg-accent-soft px-2.5 py-0.5 text-xs leading-[18px] font-medium text-accent">
                    {t(`tags.${tag}`)}
                  </li>
                ))}
              </ul>
            </div>
            <div className="min-w-0">
              <h2 id={`title-${e.date}`} className="text-[22px] leading-[33px] font-medium tracking-[-0.03em] text-balance">
                {e[locale].title}
              </h2>
              <ul className="mt-4 space-y-3">
                {e[locale].items.map((item) => (
                  <li key={item} className="flex gap-3 text-[15.5px] leading-[1.6] text-ink/70">
                    <span aria-hidden="true" className="mt-[9px] size-1.5 shrink-0 rounded-full bg-accent" />
                    {item}
                  </li>
                ))}
              </ul>
            </div>
          </section>
        ))}
      </div>
      <p className="mt-4 rounded-2xl bg-chrome/60 px-5 py-4 text-[14.5px] leading-[22px] text-ink/60 ring-1 ring-ink/5 ring-inset">
        {t("note")}{" "}
        <Link href={start.href} className="text-ink underline decoration-ink/25 underline-offset-4 hover:decoration-ink/60">
          {start.label}
        </Link>
      </p>
    </HelpLayout>
  );
}
