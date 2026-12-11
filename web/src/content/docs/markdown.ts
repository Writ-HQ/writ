// The little Markdown the documentation is written in:
//
//   ## Heading
//   - a bullet
//   1. **Step** what to do
//   > **Note** worth knowing      >! **Tip** worth trying
//   | a | table |                 (its first row is the heading)
//
// with **bold** and [links](/docs/lists) in the text. One line is one
// paragraph, bullet, step, note or row; blank lines mean nothing.

export type DocBlock =
  | { kind: "text"; text: string }
  | { kind: "list"; items: string[] }
  | { kind: "steps"; steps: { title: string; text: string }[] }
  | { kind: "note"; tip: boolean; title: string; text: string }
  | { kind: "table"; head: string[]; rows: string[][] };

export type DocSection = { id: string; title: string; blocks: DocBlock[] };

/** A heading as an anchor: "Importer un fichier" -> "importer-un-fichier". */
export function anchor(heading: string): string {
  return heading
    .normalize("NFD")
    .replace(/\p{M}/gu, "")
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, "-")
    .replace(/^-|-$/g, "");
}

const titled = (s: string) => {
  const m = /^\*\*(.+?)\*\*\s*(.*)$/.exec(s);
  return { title: m?.[1] ?? "", text: m?.[2] ?? s };
};

/** Reads a page: what comes before its first heading, then its sections. */
export function parseDoc(body: string): { intro: DocBlock[]; sections: DocSection[] } {
  const intro: DocBlock[] = [];
  const sections: DocSection[] = [];
  let into = intro;
  for (const line of body.split("\n").map((l) => l.trim())) {
    const last = into.at(-1);
    let m: RegExpExecArray | null;
    if (!line) continue;
    if (line.startsWith("## ")) {
      const title = line.slice(3);
      into = [];
      sections.push({ id: anchor(title), title, blocks: into });
    } else if (line.startsWith("- ")) {
      if (last?.kind === "list") last.items.push(line.slice(2));
      else into.push({ kind: "list", items: [line.slice(2)] });
    } else if ((m = /^\d+\. (.+)$/.exec(line))) {
      if (last?.kind === "steps") last.steps.push(titled(m[1] ?? ""));
      else into.push({ kind: "steps", steps: [titled(m[1] ?? "")] });
    } else if ((m = /^>(!?) (.+)$/.exec(line))) {
      into.push({ kind: "note", tip: m[1] === "!", ...titled(m[2] ?? "") });
    } else if (line.startsWith("|")) {
      const cells = line.split("|").slice(1, -1).map((c) => c.trim());
      if (last?.kind === "table") last.rows.push(cells);
      else into.push({ kind: "table", head: cells, rows: [] });
    } else {
      into.push({ kind: "text", text: line });
    }
  }
  return { intro, sections };
}

/** The page as standard Markdown, for "Copy page". */
export function toMarkdown(doc: { title: string; description: string; body: string }): string {
  const lines: string[] = [`# ${doc.title}`, doc.description];
  const { intro, sections } = parseDoc(doc.body);
  const add = (b: DocBlock) => {
    if (b.kind === "text") lines.push(b.text);
    if (b.kind === "list") lines.push(b.items.map((i) => `- ${i}`).join("\n"));
    if (b.kind === "steps") lines.push(b.steps.map((s, i) => `${i + 1}. **${s.title}** ${s.text}`).join("\n"));
    if (b.kind === "note") lines.push(`> **${b.title}** ${b.text}`);
    if (b.kind === "table") lines.push([b.head, b.head.map(() => "---"), ...b.rows].map((r) => `| ${r.join(" | ")} |`).join("\n"));
  };
  intro.forEach(add);
  for (const s of sections) {
    lines.push(`## ${s.title}`);
    s.blocks.forEach(add);
  }
  return `${lines.join("\n\n")}\n`;
}
