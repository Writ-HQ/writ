import type { components } from "../api/schema.gen";
import { fromWallClock, toWallClock } from "../posts/time";
import { plainSpaces } from "../plain-spaces";

// Volunteer shifts (decision 0063): skills, shifts with places, the hours
// volunteers give, and each person's skills and availability. Times are
// typed and shown on the workspace's clock. Pure, so tests can check it.

type S = components["schemas"];
export type Skill = S["VolunteerSkill"];
export type Shift = S["Shift"];
export type ShiftBody = S["ShiftInput"];
export type Signup = S["ShiftSignup"];
export type SignupStatus = S["ShiftSignupStatus"];
export type Volunteering = S["Volunteering"];
export type Hours = S["VolunteerHours"];
export type Slot = S["AvailabilitySlot"];
export type PublicShift = S["PublicShift"];

/** The limits the API keeps (package shifts). */
export const NAME_MAX = 100;
export const TITLE_MAX = 200;
export const DESCRIPTION_MAX = 4000;
export const PLACE_MAX = 300;
export const NOTE_MAX = 500;
export const SPOTS_MAX = 1000;
export const SKILLS_MAX = 50;
export const SHIFT_SKILLS_MAX = 20;
/** The longest a shift, or hours given in a day, may be. */
export const MINUTES_MAX = 1440;

export const days = ["mon", "tue", "wed", "thu", "fri", "sat", "sun"] as const;
export const parts = ["morning", "afternoon", "evening"] as const;
export type Day = (typeof days)[number];
export type Part = (typeof parts)[number];

/** Every availability slot, a week's days by their parts. */
export const slots: readonly Slot[] = days.flatMap((d) => parts.map((p) => `${d}_${p}` as Slot));

export function isSlot(s: string): s is Slot {
  return (slots as readonly string[]).includes(s);
}

/** The shift list's two views. */
export const whens = ["upcoming", "past"] as const;
export type When = (typeof whens)[number];

export function whenFrom(query: Record<string, string | string[] | undefined>): When {
  return query.when === "past" ? "past" : "upcoming";
}

/** A title or name in the reader's language, or the other one. */
export function inLanguage(t: { en: string | null; fr: string | null }, locale: string): string {
  const [own, other] = locale === "fr" ? [t.fr, t.en] : [t.en, t.fr];
  return own || other || "";
}

export const shiftTitle = (s: { title_en: string | null; title_fr: string | null }, locale: string) => inLanguage({ en: s.title_en, fr: s.title_fr }, locale);

export const skillName = (s: { name_en: string | null; name_fr: string | null }, locale: string) => inLanguage({ en: s.name_en, fr: s.name_fr }, locale);

/** Places still free on a shift. */
export function placesLeft(s: Pick<Shift, "spots" | "taken">): number {
  return Math.max(0, s.spots - s.taken);
}

/** Whether a shift has started, which is when places can be marked attended or a no-show. */
export function hasStarted(s: Pick<Shift, "starts_at">, now: Date): boolean {
  return Date.parse(s.starts_at) <= now.getTime();
}

/** Whether a shift is over, when no one can be signed up any more. */
export function isOver(s: Pick<Shift, "ends_at">, now: Date): boolean {
  return Date.parse(s.ends_at) <= now.getTime();
}

/**
 * What can be done with a place: the statuses it may be changed to. A
 * place can be marked attended or a no-show only once the shift has
 * started, and taken up again (confirmed) only while it is not over.
 */
export function nextStatuses(status: SignupStatus, shift: Pick<Shift, "starts_at" | "ends_at">, now: Date): SignupStatus[] {
  const started = hasStarted(shift, now);
  const out: SignupStatus[] = [];
  if (status !== "confirmed" && (status !== "cancelled" || !isOver(shift, now))) out.push("confirmed");
  if (started && status !== "attended") out.push("attended");
  if (started && status !== "no_show") out.push("no_show");
  if (status !== "cancelled") out.push("cancelled");
  return out;
}

/** A length in minutes as whole hours and the minutes left over. */
export function hoursAndMinutes(minutes: number): { h: number; m: number } {
  return { h: Math.floor(minutes / 60), m: minutes % 60 };
}

/**
 * A length as typed: whole or decimal hours ("2", "1.5", "1,5") or hours
 * and minutes ("1:30"). Null when it is not one, or not from a minute to
 * a day.
 */
export function parseLength(typed: string): number | null {
  const s = typed.trim().replace(",", ".");
  let minutes: number;
  const hm = /^(\d{1,2}):([0-5]\d)$/.exec(s);
  if (hm) minutes = Number(hm[1]) * 60 + Number(hm[2]);
  else if (/^\d{1,2}(\.\d{1,2})?$/.test(s) || /^\.\d{1,2}$/.test(s)) minutes = Math.round(Number(s) * 60);
  else return null;
  return minutes >= 1 && minutes <= MINUTES_MAX ? minutes : null;
}

/** A length as the hours field shows it again: "1:30". */
export function lengthText(minutes: number): string {
  const { h, m } = hoursAndMinutes(minutes);
  return `${h}:${String(m).padStart(2, "0")}`;
}

/** A shift's form as typed: a day, a start and an end on the workspace's clock. */
export type ShiftForm = {
  titleEn: string;
  titleFr: string;
  descriptionEn: string;
  descriptionFr: string;
  place: string;
  date: string;
  start: string;
  end: string;
  spots: string;
  skillIds: string[];
  public: boolean;
};

export type ShiftProblem = "title" | "time" | "length" | "spots" | "place" | "description" | "skills";

/** The form for a new shift, or for changing one. */
export function shiftForm(shift: Shift | null, zone: string, today: string): ShiftForm {
  if (!shift) {
    return { titleEn: "", titleFr: "", descriptionEn: "", descriptionFr: "", place: "", date: today, start: "09:00", end: "12:00", spots: "5", skillIds: [], public: false };
  }
  const start = toWallClock(shift.starts_at, zone);
  const end = toWallClock(shift.ends_at, zone);
  return {
    titleEn: shift.title_en ?? "",
    titleFr: shift.title_fr ?? "",
    descriptionEn: shift.description_en,
    descriptionFr: shift.description_fr,
    place: shift.place,
    date: start?.date ?? today,
    start: start?.time ?? "09:00",
    end: end?.time ?? "12:00",
    spots: String(shift.spots),
    skillIds: shift.skill_ids,
    public: shift.public,
  };
}

/** The day after a calendar day (YYYY-MM-DD). */
function nextDay(date: string): string {
  const d = new Date(`${date}T12:00:00Z`);
  d.setUTCDate(d.getUTCDate() + 1);
  return d.toISOString().slice(0, 10);
}

/**
 * Checks a shift's form before it goes to the API, which checks again. An
 * end before the start is on the next day, so a night shift is one day and
 * two times. An end equal to the start is refused: it is more likely a
 * slip than a shift of a whole day.
 */
export function checkShift(f: ShiftForm, zone: string): { ok: true; body: ShiftBody } | { ok: false; problems: Partial<Record<ShiftProblem, true>> } {
  const problems: Partial<Record<ShiftProblem, true>> = {};
  const titleEn = f.titleEn.trim();
  const titleFr = f.titleFr.trim();
  if ((!titleEn && !titleFr) || [...titleEn].length > TITLE_MAX || [...titleFr].length > TITLE_MAX) problems.title = true;
  const place = f.place.trim();
  if ([...place].length > PLACE_MAX || /[\n\r]/.test(place)) problems.place = true;
  if ([...f.descriptionEn].length > DESCRIPTION_MAX || [...f.descriptionFr].length > DESCRIPTION_MAX) problems.description = true;
  if (f.skillIds.length > SHIFT_SKILLS_MAX) problems.skills = true;
  const spots = /^\d+$/.test(f.spots.trim()) ? Number(f.spots.trim()) : NaN;
  if (!(spots >= 1 && spots <= SPOTS_MAX)) problems.spots = true;
  const startsAt = fromWallClock({ date: f.date, time: f.start }, zone);
  const endsAt = f.end > f.start ? fromWallClock({ date: f.date, time: f.end }, zone) : fromWallClock({ date: nextDay(f.date), time: f.end }, zone);
  if (!startsAt || !endsAt) problems.time = true;
  else if (f.end === f.start) problems.length = true;
  else {
    const minutes = (Date.parse(endsAt) - Date.parse(startsAt)) / 60_000;
    if (minutes < 1 || minutes > MINUTES_MAX) problems.length = true;
  }
  if (Object.keys(problems).length || !startsAt || !endsAt) return { ok: false, problems };
  return {
    ok: true,
    body: {
      title_en: titleEn || null,
      title_fr: titleFr || null,
      description_en: f.descriptionEn.trim(),
      description_fr: f.descriptionFr.trim(),
      place,
      starts_at: startsAt,
      ends_at: endsAt,
      spots,
      skill_ids: f.skillIds,
      public: f.public,
    },
  };
}

export type HoursProblem = "date" | "length" | "note";

/** Checks hours logged by hand: a day not after today, a length and a note. */
export function checkHours(
  input: { date: string; length: string; note: string },
  today: string,
): { ok: true; body: { worked_on: string; minutes: number; note: string } } | { ok: false; problems: Partial<Record<HoursProblem, true>> } {
  const problems: Partial<Record<HoursProblem, true>> = {};
  if (!/^\d{4}-\d{2}-\d{2}$/.test(input.date) || input.date > today) problems.date = true;
  const minutes = parseLength(input.length);
  if (minutes === null) problems.length = true;
  const note = input.note.trim();
  if ([...note].length > NOTE_MAX) problems.note = true;
  if (Object.keys(problems).length || minutes === null) return { ok: false, problems };
  return { ok: true, body: { worked_on: input.date, minutes, note } };
}

/** A shift's page: /{locale}/volunteer/{key}. */
export function shiftLink(origin: string, locale: string, key: string): string {
  return `${origin.replace(/\/+$/, "")}/${locale}/volunteer/${encodeURIComponent(key)}`;
}

/** How a shift's times are shown: the day and both times, on `zone`'s clock, with the zone's short name. */
function rangeOptions(zone: string) {
  return { weekday: "short", month: "short", day: "numeric", year: "numeric", hour: "numeric", minute: "2-digit", timeZoneName: "short", timeZone: zone } as const;
}

export function shiftTimes(
  format: { dateTimeRange: (a: Date, b: Date, o: ReturnType<typeof rangeOptions>) => string },
  s: { starts_at: string; ends_at: string },
  zone: string,
): string {
  // Plain spaces, so the server and the browser give the same text.
  return plainSpaces(format.dateTimeRange(new Date(s.starts_at), new Date(s.ends_at), rangeOptions(zone)));
}
