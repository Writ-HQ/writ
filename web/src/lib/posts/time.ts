// When a post is published, as people read and type it: a day and a time on
// the wall clock of one time zone. The API takes and gives an instant (an
// RFC 3339 timestamp, sent in UTC with a Z). Pure, with the zone passed in,
// so tests can check the change to and from daylight saving time.
//
// The workspace has no time zone of its own yet, so posts use the app's
// (POST_TIME_ZONE, the same one src/i18n/request.ts formats every date in)
// and the screens name it beside every time.

/** The zone posts are written and shown in. Keep in step with src/i18n/request.ts. */
export const POST_TIME_ZONE = "America/Toronto";

export type WallClock = { date: string; time: string };

const DATE = /^(\d{4})-(\d{2})-(\d{2})$/;
const TIME = /^([01]\d|2[0-3]):([0-5]\d)$/;

/** The wall clock in `zone` at an instant (ms since the epoch), to the minute. */
function wallParts(ms: number, zone: string) {
  const parts = new Intl.DateTimeFormat("en-CA", {
    timeZone: zone,
    hourCycle: "h23",
    year: "numeric",
    month: "2-digit",
    day: "2-digit",
    hour: "2-digit",
    minute: "2-digit",
  }).formatToParts(new Date(ms));
  const get = (type: Intl.DateTimeFormatPartTypes) => Number(parts.find((p) => p.type === type)?.value);
  return { y: get("year"), mo: get("month"), d: get("day"), h: get("hour"), mi: get("minute") };
}

/** How far `zone`'s wall clock is ahead of UTC at an instant, in ms (negative in Canada). */
function offsetAt(ms: number, zone: string): number {
  const p = wallParts(ms, zone);
  const asUtc = Date.UTC(p.y, p.mo - 1, p.d, p.h, p.mi);
  return asUtc - Math.floor(ms / 60_000) * 60_000;
}

const pad = (n: number) => String(n).padStart(2, "0");

/** An instant as the day and time on `zone`'s wall clock. */
export function toWallClock(iso: string, zone: string = POST_TIME_ZONE): WallClock | null {
  const ms = Date.parse(iso);
  if (Number.isNaN(ms)) return null;
  const p = wallParts(ms, zone);
  return { date: `${p.y}-${pad(p.mo)}-${pad(p.d)}`, time: `${pad(p.h)}:${pad(p.mi)}` };
}

/**
 * A day and time on `zone`'s wall clock as the instant to send the API, in
 * UTC. Null when either is malformed, or for a time the clocks skip when
 * daylight saving time begins (2:30 a.m. on that Sunday never happens).
 * A time that happens twice, when it ends, is the first of the two.
 */
export function fromWallClock({ date, time }: WallClock, zone: string = POST_TIME_ZONE): string | null {
  const d = DATE.exec(date);
  const t = TIME.exec(time);
  if (!d || !t) return null;
  const [y, mo, day, h, mi] = [Number(d[1]), Number(d[2]), Number(d[3]), Number(t[1]), Number(t[2])];
  const naive = Date.UTC(y, mo - 1, day, h, mi);
  // A real calendar day: Date.UTC would quietly turn 31 November into 1 December.
  const check = new Date(naive);
  if (check.getUTCFullYear() !== y || check.getUTCMonth() !== mo - 1 || check.getUTCDate() !== day) return null;
  // The offset either side of the moment: the earlier instant first, so a
  // repeated hour gives its first occurrence.
  const before = naive - offsetAt(naive - 86_400_000, zone);
  const after = naive - offsetAt(naive + 86_400_000, zone);
  for (const candidate of before <= after ? [before, after] : [after, before]) {
    const back = toWallClock(new Date(candidate).toISOString(), zone);
    if (back && back.date === date && back.time === time) return new Date(candidate).toISOString().replace(".000Z", "Z");
  }
  return null;
}

/**
 * How a post's times are shown: the day, the time and the zone's short
 * name (EST or EDT; HNE or HAE in French), so no one has to guess.
 */
export const POST_TIME_FORMAT = {
  weekday: "short",
  year: "numeric",
  month: "short",
  day: "numeric",
  hour: "numeric",
  minute: "2-digit",
  timeZoneName: "short",
  timeZone: POST_TIME_ZONE,
} as const satisfies Intl.DateTimeFormatOptions;

/** Whether an instant is still ahead of `now`, with a minute's margin for the time it takes to send. */
export function isFuture(iso: string, now: Date, marginMs = 60_000): boolean {
  const ms = Date.parse(iso);
  return !Number.isNaN(ms) && ms > now.getTime() + marginMs;
}
