import { Info } from "@/components/ui/icons";
import { textLink } from "@/components/help/help-layout";
import type { DocBlock } from "@/content/docs/markdown";
import { Link } from "@/i18n/navigation";

/** A line of the documentation, with its **bold** words and [links](/docs). */
function Inline({ text, link = textLink }: { text: string; link?: string }) {
  return text.split(/(\*\*[^*]+\*\*|\[[^\]]+\]\([^)]+\))/).map((part, i) => {
    const m = /^\[([^\]]+)\]\(([^)]+)\)$/.exec(part);
    if (m?.[2]) {
      return (
        <Link key={i} href={m[2]} className={link}>
          {m[1]}
        </Link>
      );
    }
    if (part.startsWith("**")) {
      return (
        <strong key={i} className="font-medium text-ink">
          {part.slice(2, -2)}
        </strong>
      );
    }
    return part;
  });
}

export function DocText({ block }: { block: DocBlock }) {
  if (block.kind === "text") {
    return (
      <p>
        <Inline text={block.text} />
      </p>
    );
  }
  if (block.kind === "list") {
    return (
      <ul className="list-disc space-y-2 pl-[22px] marker:text-accent">
        {block.items.map((item) => (
          <li key={item} className="pl-1">
            <Inline text={item} />
          </li>
        ))}
      </ul>
    );
  }
  if (block.kind === "steps") {
    return (
      <ol className="py-2">
        {block.steps.map((s, i) => (
          <li key={s.title} className="relative flex gap-5 pb-8 last:pb-0">
            {i < block.steps.length - 1 && <span aria-hidden="true" className="absolute top-9 bottom-1 left-[15px] w-px bg-line" />}
            <span aria-hidden="true" className="flex size-8 shrink-0 items-center justify-center rounded-full bg-white text-[13px] font-medium text-accent ring-1 ring-accent/25">
              {i + 1}
            </span>
            <div className="min-w-0 pt-1">
              <p className="text-[17px] leading-6 font-medium tracking-[-0.02em] text-ink">{s.title}</p>
              <p className="mt-1.5 text-[15.5px] leading-[1.65] text-ink/70">
                <Inline text={s.text} />
              </p>
            </div>
          </li>
        ))}
      </ol>
    );
  }
  if (block.kind === "note") {
    const look = block.tip ? "bg-[#f1faf4] text-[#1d7a45] ring-[#1f8a4c]/15" : "bg-accent-soft/60 text-accent-deep ring-accent/15";
    return (
      <div className={`flex gap-3 rounded-2xl px-5 py-4 text-[15px] leading-6 ring-1 ring-inset ${look}`}>
        {block.tip ? <Bulb /> : <Info className="mt-0.5 size-5 shrink-0" />}
        <div className="min-w-0">
          <p className="font-medium">{block.title}</p>
          <p>
            <Inline text={block.text} link="font-medium underline underline-offset-4" />
          </p>
        </div>
      </div>
    );
  }
  return (
    <div className="overflow-x-auto rounded-2xl ring-1 ring-line">
      <table className="w-full border-collapse text-left text-[15px] leading-[22px]">
        <thead>
          <tr>
            {block.head.map((h) => (
              <th key={h} scope="col" className="border-b border-line bg-panel px-4 py-3 font-medium">
                {h}
              </th>
            ))}
          </tr>
        </thead>
        <tbody>
          {block.rows.map(([first, ...rest]) => (
            <tr key={first} className="border-b border-line last:border-0">
              <th scope="row" className="px-4 py-3 text-left align-top font-medium">
                {first}
              </th>
              {rest.map((cell) => (
                <td key={cell} className="px-4 py-3 align-top text-ink/75">
                  <Inline text={cell} />
                </td>
              ))}
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

function Bulb() {
  return (
    <svg className="mt-0.5 size-5 shrink-0" viewBox="0 0 20 20" fill="none" stroke="currentColor" strokeWidth="1.4" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
      <path d="M7.5 13c-1.3-.9-2-2.1-2-3.6a4.5 4.5 0 0 1 9 0c0 1.5-.7 2.7-2 3.6v1.5h-5zM8.5 17h3M10 1.5v1M3.5 4l.8.7M16.5 4l-.8.7M2 9.5h1M17 9.5h1" />
    </svg>
  );
}
