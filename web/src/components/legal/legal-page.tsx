import { useFormatter, useLocale, useTranslations } from "next-intl";
import type { ReactNode } from "react";

import { AbuseContact } from "@/components/abuse-contact";
import { CopyPage } from "@/components/help/copy-page";
import { HelpLayout, HelpTabs, PageHeading, PageSectionBlock, prose } from "@/components/help/help-layout";
import { Building, Info } from "@/components/ui/icons";
import { facts } from "@/content/legal/facts";
import { LEGAL_DOCS, type Block, type FactKey, type LegalDoc, type LegalSlug } from "@/content/legal/types";
import type { Locale } from "@/i18n/routing";

// A legal page, in the help layout (help-layout.tsx): every legal page as
// tabs and in the left column, the page's sections on the right, and an
// optional "short version" in a tinted box.

const TOKEN = /\{(\w+)\}/g;

/** Text with {tokens} filled in from facts.ts; unknown facts show as a highlighted blank. */
function Filled({ text }: { text: string }) {
  const t = useTranslations("Legal.missing");
  const locale = useLocale() as Locale;
  const parts: ReactNode[] = [];
  let last = 0;
  for (const m of text.matchAll(TOKEN)) {
    const key = m[1] as FactKey;
    parts.push(text.slice(last, m.index));
    const fact = facts[key];
    const value = fact == null ? null : typeof fact === "string" ? fact : fact[locale];
    parts.push(
      value ?? (
        <mark key={m.index} className="rounded-[4px] bg-star/15 px-1 text-ink">
          [{t(key)}]
        </mark>
      ),
    );
    last = (m.index ?? 0) + m[0].length;
  }
  parts.push(text.slice(last));
  return <>{parts}</>;
}

function BlockView({ block }: { block: Block }) {
  if (typeof block === "string") {
    return (
      <p>
        <Filled text={block} />
      </p>
    );
  }
  if ("list" in block) {
    return (
      <ul className="list-disc space-y-2 pl-[22px] marker:text-accent">
        {block.list.map((item) => (
          <li key={item} className="pl-1">
            <Filled text={item} />
          </li>
        ))}
      </ul>
    );
  }
  return (
    <div className="overflow-x-auto rounded-2xl ring-1 ring-line">
      <table className="w-full min-w-[560px] border-collapse text-left text-[15px] leading-[22px]">
        <thead>
          <tr>
            {block.table.head.map((h) => (
              <th key={h} className="border-b border-line bg-panel px-4 py-3 font-medium">
                {h}
              </th>
            ))}
          </tr>
        </thead>
        <tbody>
          {block.table.rows.map((row, i) => (
            <tr key={i} className="border-b border-line last:border-0">
              {row.map((cell, j) => (
                <td key={j} className="px-4 py-3 align-top text-ink/80">
                  <Filled text={cell} />
                </td>
              ))}
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

/** Text with {tokens} filled in from facts.ts, as plain text. */
function useFill() {
  const t = useTranslations("Legal.missing");
  const locale = useLocale() as Locale;
  return (text: string) =>
    text.replace(TOKEN, (_, key: FactKey) => {
      const fact = facts[key];
      return (fact == null ? null : typeof fact === "string" ? fact : fact[locale]) ?? `[${t(key)}]`;
    });
}

/** The whole page as Markdown, for "Copy page". */
function markdown(doc: LegalDoc, updated: string, shortTitle: string): string {
  const list = (items: string[]) => items.map((i) => `- ${i}`).join("\n");
  const row = (cells: string[]) => `| ${cells.map((c) => c.replaceAll("|", "\\|")).join(" | ")} |`;
  const block = (b: Block) =>
    typeof b === "string" ? b : "list" in b ? list(b.list) : [row(b.table.head), row(b.table.head.map(() => "---")), ...b.table.rows.map(row)].join("\n");
  return [
    `# ${doc.title}`,
    updated,
    ...doc.intro,
    ...(doc.short ? [`## ${shortTitle}`, list(doc.short)] : []),
    ...doc.sections.flatMap((s) => [`## ${s.title}`, ...s.body.map(block)]),
  ].join("\n\n");
}

export function LegalPage({
  slug,
  doc,
  titles,
  updated,
}: {
  slug: LegalSlug;
  doc: LegalDoc;
  /** Every legal page's title. */
  titles: Record<LegalSlug, string>;
  /** YYYY-MM-DD. */
  updated: string;
}) {
  const t = useTranslations("Legal");
  const contact = useTranslations("Contact.nav");
  const format = useFormatter();
  const fill = useFill();
  const date = format.dateTime(new Date(`${updated}T12:00:00Z`), { day: "numeric", month: "long", year: "numeric", timeZone: "UTC" });
  const lastUpdated = t("updated", { date });
  const links = LEGAL_DOCS.map((s) => ({ label: titles[s], href: `/${s}`, current: s === slug }));
  const id = (i: number) => `section-${i + 1}`;

  return (
    <HelpLayout
      bar={<HelpTabs label={t("policies")} tabs={links} />}
      groups={[
        { title: t("policies"), links },
        {
          title: t("related"),
          links: [
            { label: contact("contact"), href: "/contact" },
            { label: contact("security"), href: "/#security" },
          ],
        },
      ]}
      sections={doc.sections.map((s, i) => ({ id: id(i), label: s.title }))}
      legal={titles}
    >
      <article>
        <PageHeading
          eyebrow={t("eyebrow")}
          title={doc.title}
          subtitle={doc.description}
          action={<CopyPage markdown={fill(markdown(doc, lastUpdated, t("shortTitle")))} file={`writ-${slug}.md`} />}
        />
        <p className="mt-4 flex flex-wrap gap-x-5 gap-y-1 text-[13.5px] leading-5 text-ink/55">
          <span className="flex items-center gap-1.5">
            <CalendarLine />
            {lastUpdated}
          </span>
          {facts.entity && (
            <span className="flex items-center gap-1.5">
              <Building className="size-4" />
              <Filled text="{entity}" />
            </span>
          )}
        </p>

        <div className={`mt-10 space-y-4 ${prose}`}>
          {doc.intro.map((p) => (
            <p key={p}>
              <Filled text={p} />
            </p>
          ))}
        </div>

        {doc.short && (
          <section className="mt-6 flex gap-4 rounded-2xl bg-accent-soft/60 px-5 py-4 text-[15px] leading-6 text-accent-deep ring-1 ring-accent/15">
            <Info className="mt-0.5 size-5 shrink-0" />
            <div className="min-w-0">
              <h2 className="font-medium">{t("shortTitle")}</h2>
              <ul className="mt-1 list-disc space-y-1 pl-4">
                {doc.short.map((item) => (
                  <li key={item}>
                    <Filled text={item} />
                  </li>
                ))}
              </ul>
            </div>
          </section>
        )}

        {doc.sections.map((s, i) => (
          <PageSectionBlock key={s.title} id={id(i)} title={s.title}>
            <div className={`mt-3 space-y-4 ${prose}`}>
              {s.body.map((b, j) => (
                <BlockView key={j} block={b} />
              ))}
            </div>
          </PageSectionBlock>
        ))}
        <AbuseContact className={`mt-14 rounded-2xl bg-chrome/60 px-5 py-4 ring-1 ring-line ${prose}`} linkClassName="text-ink" />
      </article>
    </HelpLayout>
  );
}

function CalendarLine() {
  return (
    <svg className="size-4" viewBox="0 0 16 16" fill="none" stroke="currentColor" strokeWidth="1.2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
      <path d="M2.5 3.5h11v10h-11zM2.5 6.5h11M5.5 2v2.5M10.5 2v2.5M8 9v1.5" />
    </svg>
  );
}
