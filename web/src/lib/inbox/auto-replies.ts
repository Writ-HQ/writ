import type { components } from "@/lib/api/schema.gen";

// Auto-replies on a Page or Instagram account (decision 0041): the form's
// state, checked here as the API checks it, and turned into the request.

type S = components["schemas"];
export type AutoReplies = S["AutoReplies"];
export type SetAutoRepliesRequest = S["SetAutoRepliesRequest"];

/** The longest auto-reply in one language, as the API allows. */
export const MAX_AUTO_REPLY = 900;

/** ISO weekdays, Monday first. */
export const WEEKDAYS = [1, 2, 3, 4, 5, 6, 7] as const;

export type AutoReplyForm = {
  instantOn: boolean;
  instantEn: string;
  instantFr: string;
  awayOn: boolean;
  awayEn: string;
  awayFr: string;
  days: number[];
  opens: string;
  closes: string;
};

export type AutoReplyProblem =
  | "instantText"
  | "awayText"
  | "tooLong"
  | "time"
  | "hoursOrder";

export function toForm(a: AutoReplies): AutoReplyForm {
  return {
    instantOn: a.instant_on,
    instantEn: a.instant.en,
    instantFr: a.instant.fr,
    awayOn: a.away_on,
    awayEn: a.away.en,
    awayFr: a.away.fr,
    days: [...a.hours.days].sort((x, y) => x - y),
    opens: a.hours.opens,
    closes: a.hours.closes,
  };
}

const clock = /^([01][0-9]|2[0-3]):[0-5][0-9]$/;

/** The request for the form, or the first problem with it. */
export function fromForm(f: AutoReplyForm): { ok: true; body: SetAutoRepliesRequest } | { ok: false; problem: AutoReplyProblem } {
  const t = (s: string) => s.trim();
  const texts = [f.instantEn, f.instantFr, f.awayEn, f.awayFr].map(t);
  if (texts.some((s) => [...s].length > MAX_AUTO_REPLY)) return { ok: false, problem: "tooLong" };
  if (f.instantOn && !t(f.instantEn) && !t(f.instantFr)) return { ok: false, problem: "instantText" };
  if (f.awayOn && !t(f.awayEn) && !t(f.awayFr)) return { ok: false, problem: "awayText" };
  if (!clock.test(f.opens) || !clock.test(f.closes)) return { ok: false, problem: "time" };
  if (f.opens >= f.closes) return { ok: false, problem: "hoursOrder" };
  const days = [...new Set(f.days)].filter((d) => WEEKDAYS.includes(d as (typeof WEEKDAYS)[number])).sort((x, y) => x - y);
  return {
    ok: true,
    body: {
      instant_on: f.instantOn,
      instant: { en: t(f.instantEn), fr: t(f.instantFr) },
      away_on: f.awayOn,
      away: { en: t(f.awayEn), fr: t(f.awayFr) },
      hours: { days, opens: f.opens, closes: f.closes },
    },
  };
}

/** What is sent: both languages, English first, when both are written. */
export function preview(en: string, fr: string): string {
  return [en.trim(), fr.trim()].filter(Boolean).join("\n\n");
}
