import { useLocale, useTranslations } from "next-intl";

import { CopyPage } from "@/components/help/copy-page";
import { HelpLayout, PageHeading, PageSectionBlock, prose } from "@/components/help/help-layout";
import { Closing } from "@/components/landing/sections";
import { docs } from "@/content/docs";
import { parseDoc, toMarkdown } from "@/content/docs/markdown";
import { DOC_GROUPS, DOC_SLUGS, type DocSlug } from "@/content/docs/nav";
import type { LegalSlug } from "@/content/legal/types";
import { Link } from "@/i18n/navigation";
import type { Locale } from "@/i18n/routing";
import { mailTo } from "@/lib/contact";

import { DocText } from "./doc-text";
import { ResourceTabs, useDocGroups } from "./docs-nav";

/** One page of the documentation. */
export function DocPage({ slug, legal }: { slug: DocSlug; legal: Record<LegalSlug, string> }) {
  const t = useTranslations("Docs");
  const contact = useTranslations("Contact");
  const locale = useLocale() as Locale;
  const doc = docs[locale][slug];
  const { intro, sections } = parseDoc(doc.body);
  const group = DOC_GROUPS.find((g) => (g.pages as readonly DocSlug[]).includes(slug)) ?? DOC_GROUPS[0];

  const at = DOC_SLUGS.indexOf(slug);
  const link = (s: DocSlug) => ({ href: `/docs/${s}`, title: docs[locale][s].title });
  const [before, after] = [DOC_SLUGS[at - 1], DOC_SLUGS[at + 1]];
  const previous = before ? link(before) : { href: "/docs", title: t("introduction") };
  const next = after ? link(after) : null;

  return (
    <HelpLayout bar={<ResourceTabs current="docs" />} groups={useDocGroups(slug)} sections={sections.map(({ id, title }) => ({ id, label: title }))} legal={legal} after={<Closing demoHref={mailTo(contact("cards.demo.title"))} />}>
      <article className="max-w-[760px]">
        <PageHeading
          eyebrow={t(`groups.${group.key}`)}
          title={doc.title}
          subtitle={doc.description}
          action={<CopyPage markdown={toMarkdown(doc)} file={`writ-${slug}.md`} />}
        />
        {intro.length > 0 && (
          <div className={`mt-10 space-y-5 ${prose}`}>
            {intro.map((b, i) => (
              <DocText key={i} block={b} />
            ))}
          </div>
        )}
        {sections.map((s) => (
          <PageSectionBlock key={s.id} id={s.id} title={s.title}>
            <div className={`mt-3 space-y-5 ${prose}`}>
              {s.blocks.map((b, i) => (
                <DocText key={i} block={b} />
              ))}
            </div>
          </PageSectionBlock>
        ))}
        <nav aria-label={t("around")} className="mt-16 flex gap-4 border-t border-ink/[0.07] pt-8 max-sm:flex-col">
          <Around href={previous.href} label={t("previous")} title={previous.title} />
          {next ? <Around href={next.href} label={t("next")} title={next.title} forward /> : <span className="flex-1 max-sm:hidden" />}
        </nav>
      </article>
    </HelpLayout>
  );
}

function Around({ href, label, title, forward }: { href: string; label: string; title: string; forward?: boolean }) {
  return (
    <Link
      href={href}
      className={`group flex flex-1 flex-col rounded-2xl px-5 py-4 ring-1 ring-ink/[0.08] transition-shadow ring-inset hover:ring-accent/30 ${forward ? "items-end text-right" : ""}`}
    >
      <span className={`flex items-center gap-1 text-[12.5px] leading-[19px] text-ink/55 ${forward ? "flex-row-reverse" : ""}`}>
        <svg className={`size-3.5 ${forward ? "-scale-x-100" : ""}`} viewBox="0 0 16 16" fill="none" stroke="currentColor" strokeWidth="1.4" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
          <path d="M13 8H3M7 4L3 8l4 4" />
        </svg>
        {label}
      </span>
      <span className="mt-1 text-[15px] font-medium group-hover:text-accent">{title}</span>
    </Link>
  );
}
