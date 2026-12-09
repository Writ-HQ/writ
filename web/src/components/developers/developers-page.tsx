import type { ReactNode } from "react";

import { Container } from "@/components/landing/container";
import { samples } from "@/content/developers/samples";
import type { Block, DevGuide } from "@/content/developers/types";

// The developer guide (decision 0060): the sections listed on the left,
// sticky on large screens; on the right the guide, with code samples and a
// link to the reference the API serves.

/** Text with `code` spans, and {apiUrl} filled in. */
function Text({ text, apiUrl }: { text: string; apiUrl: string }) {
  const parts: ReactNode[] = [];
  text.split(/(`[^`]+`)/).forEach((part, i) => {
    if (part.startsWith("`") && part.endsWith("`") && part.length > 1) {
      parts.push(
        <code key={i} className="rounded-[5px] bg-panel px-1.5 py-0.5 font-mono text-[0.85em] text-ink ring-1 ring-line">
          {part.slice(1, -1)}
        </code>,
      );
    } else {
      parts.push(part.replaceAll("{apiUrl}", apiUrl));
    }
  });
  return <>{parts}</>;
}

function BlockView({ block, apiUrl }: { block: Block; apiUrl: string }) {
  if (typeof block === "string") {
    return (
      <p>
        <Text text={block} apiUrl={apiUrl} />
      </p>
    );
  }
  if ("code" in block) {
    return (
      <pre className="overflow-x-auto rounded-2xl bg-ink p-5 font-mono text-[13px] leading-[21px] text-white">
        <code>{samples[block.code]}</code>
      </pre>
    );
  }
  if ("list" in block) {
    return (
      <ul className="list-disc space-y-2 pl-6 marker:text-faint">
        {block.list.map((item) => (
          <li key={item} className="pl-1">
            <Text text={item} apiUrl={apiUrl} />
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
                  <Text text={cell} apiUrl={apiUrl} />
                </td>
              ))}
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

export function DevelopersPage({ guide, apiUrl }: { guide: DevGuide; apiUrl: string | null }) {
  const shown = apiUrl ?? guide.apiUrlUnknown;
  const reference = `${apiUrl ?? ""}/v1/openapi.json`;
  return (
    <Container>
      <div className="grid gap-12 py-16 lg:grid-cols-[260px_minmax(0,1fr)] lg:gap-20 lg:py-24">
        <nav aria-labelledby="dev-contents" className="lg:sticky lg:top-24 lg:self-start">
          <p id="dev-contents" className="text-[13px] tracking-[0.08em] text-muted uppercase">
            {guide.contents}
          </p>
          <ul className="mt-5 flex flex-wrap gap-x-6 gap-y-3 lg:flex-col lg:gap-5">
            {guide.sections.map((s) => (
              <li key={s.id}>
                <a href={`#${s.id}`} className="text-[17px] text-ink/70 transition-colors hover:text-ink">
                  {s.title}
                </a>
              </li>
            ))}
          </ul>
        </nav>

        <article className="max-w-[760px] min-w-0">
          <h1 className="text-[40px] leading-[1.05] font-normal tracking-[-0.035em] sm:text-[56px]">{guide.title}</h1>
          <div className="mt-12 space-y-6 text-[18px] leading-[30px] text-ink/80">
            {guide.intro.map((p) => (
              <p key={p}>
                <Text text={p} apiUrl={shown} />
              </p>
            ))}
          </div>

          {guide.sections.map((s) => (
            <section key={s.id} id={s.id} className="mt-16 scroll-mt-24">
              <h2 className="text-[28px] leading-tight font-normal tracking-[-0.02em] sm:text-[32px]">{s.title}</h2>
              <div className="mt-6 space-y-5 text-[18px] leading-[30px] text-ink/80">
                {s.body.map((b, j) => (
                  <BlockView key={j} block={b} apiUrl={shown} />
                ))}
              </div>
              {s.id === "reference" && apiUrl && (
                <a
                  href={reference}
                  className="mt-6 inline-flex rounded-full bg-ink px-5 py-3 text-[15px] font-medium text-white transition-colors hover:bg-ink/85"
                >
                  {guide.reference}
                </a>
              )}
            </section>
          ))}
        </article>
      </div>
    </Container>
  );
}
