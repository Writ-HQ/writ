import type { components } from "@/lib/api/schema.gen";

// The weekly briefing (decision 0097), read from a suggestion's body. The
// body is partly the assistant's, so it is checked here rather than
// trusted.

export type BriefingBody = components["schemas"]["BriefingBody"];
export type BriefingTheme = components["schemas"]["BriefingTheme"];
type Suggestion = components["schemas"]["Suggestion"];

const outcomes = ["prepared", "over_allowance", "failed"] as const;
const countKeys = ["opened", "opened_last", "closed", "closed_last", "open", "waiting", "overdue"] as const;

const num = (v: unknown): number => (typeof v === "number" && Number.isFinite(v) && v >= 0 ? Math.floor(v) : 0);

/** The body of a briefing, or null for one this app cannot read. */
export function readBriefing(s: Suggestion): BriefingBody | null {
  const b = s.body;
  if (!outcomes.includes(b.outcome as never) || typeof b.week_of !== "string" || typeof b.counts !== "object" || b.counts === null) return null;
  const c = b.counts as Record<string, unknown>;
  const counts = Object.fromEntries(countKeys.map((k) => [k, num(c[k])])) as BriefingBody["counts"];
  const list = (v: unknown): unknown[] => (Array.isArray(v) ? v : []);
  return {
    outcome: b.outcome as BriefingBody["outcome"],
    week_of: b.week_of,
    language: b.language === "fr" ? "fr" : "en",
    counts,
    topics: list(b.topics)
      .filter((t): t is { topic: string; cases: number } => typeof t === "object" && t !== null && typeof (t as { topic?: unknown }).topic === "string")
      .map((t) => ({ topic: t.topic, cases: num(t.cases) })),
    headline: typeof b.headline === "string" ? b.headline : "",
    themes: list(b.themes)
      .filter((t): t is BriefingTheme => typeof t === "object" && t !== null && typeof (t as { theme?: unknown }).theme === "string" && (t as { theme: string }).theme !== "")
      .map((t) => ({ theme: t.theme, cases: Math.max(1, num(t.cases)) })),
    solved: list(b.solved).filter((x): x is string => typeof x === "string" && x.trim() !== ""),
  };
}

/** Whether the briefing has anything written by AI. */
export function hasAIText(b: BriefingBody): boolean {
  return b.headline !== "" || b.themes.length > 0 || b.solved.length > 0;
}
