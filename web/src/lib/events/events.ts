import type { components } from "../api/schema.gen";
import { fromWallClock, toWallClock } from "../posts/time";
import { plainSpaces } from "../plain-spaces";

// Events (decision 0071): town halls, fundraisers, open houses. Who is
// going, a waitlist when full, and checking people in at the door. Times
// are typed and shown on the workspace's clock. Pure, so tests can check
// it.

type S = components["schemas"];
export type Event = S["Event"];
export type EventBody = S["EventInput"];
export type Rsvp = S["EventRsvp"];
export type RsvpStatus = S["EventRsvpStatus"];
export type PersonEvent = S["PersonEvent"];
export type PublicEvent = S["PublicEvent"];

/** The limits the API keeps (package gatherings). */
export const TITLE_MAX = 200;
export const DESCRIPTION_MAX = 8000;
export const PLACE_MAX = 300;
export const URL_MAX = 500;
export const CAPACITY_MAX = 100_000;
/** The longest an event may last: 7 days. */
export const LENGTH_MAX_MS = 7 * 24 * 60 * 60 * 1000;

/** The event list's two views. */
export const whens = ["upcoming", "past"] as const;
export type When = (typeof whens)[number];

export function whenFrom(query: Record<string, string | string[] | undefined>): When {
  return query.when === "past" ? "past" : "upcoming";
}

/** A title in the reader's language, or the other one. */
export function eventTitle(e: { title_en: string | null; title_fr: string | null }, locale: string): string {
  const [own, other] = locale === "fr" ? [e.title_fr, e.title_en] : [e.title_en, e.title_fr];
  return own || other || "";
}

/** A description in the reader's language, or the other one. */
export function eventDescription(e: { description_en: string; description_fr: string }, locale: string): string {
  const [own, other] = locale === "fr" ? [e.description_fr, e.description_en] : [e.description_en, e.description_fr];
  return own || other;
}

/** Places still free; null for no limit. */
export function placesLeft(e: Pick<Event, "capacity" | "going">): number | null {
  return e.capacity === null ? null : Math.max(0, e.capacity - e.going);
}

export function hasStarted(e: Pick<Event, "starts_at">, now: Date): boolean {
  return Date.parse(e.starts_at) <= now.getTime();
}

export function isOver(e: Pick<Event, "ends_at">, now: Date): boolean {
  return Date.parse(e.ends_at) <= now.getTime();
}

/** Whether people can still be added or answer: not cancelled, not over. */
export function isOpen(e: Pick<Event, "ends_at" | "cancelled_at">, now: Date): boolean {
  return e.cancelled_at === null && !isOver(e, now);
}

/** Answers that hold a place. */
export function takesPlace(s: RsvpStatus): boolean {
  return s === "going" || s === "attended" || s === "no_show";
}

/**
 * What can be done with an answer: the statuses it may change to, as the
 * API allows. Checking in and marking a no-show wait for the event to
 * start; going and the waitlist need it on, and going needs a free place
 * unless they hold one already.
 */
export function nextStatuses(r: Pick<Rsvp, "status">, e: Pick<Event, "starts_at" | "ends_at" | "cancelled_at" | "capacity" | "going">, now: Date): RsvpStatus[] {
  const started = hasStarted(e, now);
  const on = e.cancelled_at === null && !isOver(e, now);
  const free = placesLeft(e);
  const out: RsvpStatus[] = [];
  if (started && r.status !== "attended") out.push("attended");
  if (started && r.status !== "no_show") out.push("no_show");
  if (on && r.status !== "going" && (takesPlace(r.status) || free === null || free > 0)) out.push("going");
  if (on && !started && r.status !== "waitlisted" && r.status !== "attended" && r.status !== "no_show") out.push("waitlisted");
  if (r.status !== "cancelled") out.push("cancelled");
  return out;
}

/** The order the list shows answers in: places first, then the waitlist, then cancelled. */
export function sortRsvps(rsvps: readonly Rsvp[]): Rsvp[] {
  const rank = (s: RsvpStatus) => (takesPlace(s) ? 0 : s === "waitlisted" ? 1 : 2);
  return [...rsvps].sort((a, b) => rank(a.status) - rank(b.status));
}

/** Those to check in: everyone holding a place, by name. */
export function checkInList(rsvps: readonly Rsvp[], name: (r: Rsvp) => string, locale: string): Rsvp[] {
  return rsvps.filter((r) => takesPlace(r.status) && !r.person.deleted).sort((a, b) => name(a).localeCompare(name(b), locale));
}

/** An event's form as typed: start and end days and times on the workspace's clock. */
export type EventForm = {
  titleEn: string;
  titleFr: string;
  descriptionEn: string;
  descriptionFr: string;
  place: string;
  onlineUrl: string;
  startDate: string;
  startTime: string;
  endDate: string;
  endTime: string;
  capacity: string;
  public: boolean;
};

export type EventProblem = "title" | "time" | "length" | "capacity" | "place" | "onlineUrl" | "description";

/** The form for a new event, or for changing one. */
export function eventForm(event: Event | null, zone: string, today: string): EventForm {
  if (!event) {
    return {
      titleEn: "",
      titleFr: "",
      descriptionEn: "",
      descriptionFr: "",
      place: "",
      onlineUrl: "",
      startDate: today,
      startTime: "19:00",
      endDate: today,
      endTime: "21:00",
      capacity: "",
      public: false,
    };
  }
  const start = toWallClock(event.starts_at, zone);
  const end = toWallClock(event.ends_at, zone);
  return {
    titleEn: event.title_en ?? "",
    titleFr: event.title_fr ?? "",
    descriptionEn: event.description_en,
    descriptionFr: event.description_fr,
    place: event.place,
    onlineUrl: event.online_url,
    startDate: start?.date ?? today,
    startTime: start?.time ?? "19:00",
    endDate: end?.date ?? today,
    endTime: end?.time ?? "21:00",
    capacity: event.capacity === null ? "" : String(event.capacity),
    public: event.public,
  };
}

/** Whether a link is one the API takes: https, with a host, one line. */
export function isOnlineUrl(s: string): boolean {
  if (s.length > URL_MAX || /\s/.test(s) || !s.startsWith("https://")) return false;
  try {
    const u = new URL(s);
    return u.protocol === "https:" && u.hostname !== "" && u.username === "" && u.password === "";
  } catch {
    return false;
  }
}

/** Checks an event's form before it goes to the API, which checks again. */
export function checkEvent(f: EventForm, zone: string): { ok: true; body: EventBody } | { ok: false; problems: Partial<Record<EventProblem, true>> } {
  const problems: Partial<Record<EventProblem, true>> = {};
  const titleEn = f.titleEn.trim();
  const titleFr = f.titleFr.trim();
  if ((!titleEn && !titleFr) || [...titleEn].length > TITLE_MAX || [...titleFr].length > TITLE_MAX) problems.title = true;
  const place = f.place.trim();
  if ([...place].length > PLACE_MAX || /[\n\r]/.test(place)) problems.place = true;
  const onlineUrl = f.onlineUrl.trim();
  if (onlineUrl && !isOnlineUrl(onlineUrl)) problems.onlineUrl = true;
  if ([...f.descriptionEn].length > DESCRIPTION_MAX || [...f.descriptionFr].length > DESCRIPTION_MAX) problems.description = true;
  const typed = f.capacity.trim();
  const capacity = typed === "" ? null : /^\d+$/.test(typed) ? Number(typed) : NaN;
  if (capacity !== null && !(capacity >= 1 && capacity <= CAPACITY_MAX)) problems.capacity = true;
  const startsAt = fromWallClock({ date: f.startDate, time: f.startTime }, zone);
  const endsAt = fromWallClock({ date: f.endDate, time: f.endTime }, zone);
  if (!startsAt || !endsAt) problems.time = true;
  else {
    const ms = Date.parse(endsAt) - Date.parse(startsAt);
    if (ms <= 0 || ms > LENGTH_MAX_MS) problems.length = true;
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
      online_url: onlineUrl,
      starts_at: startsAt,
      ends_at: endsAt,
      capacity,
      public: f.public,
    },
  };
}

/** An event's page: /{locale}/events/{key}; with embed, the page made to be framed. */
export function eventLink(origin: string, locale: string, key: string, embed = false): string {
  return `${origin.replace(/\/+$/, "")}/${locale}/events/${encodeURIComponent(key)}${embed ? "/embed" : ""}`;
}

/** An event's frame for another website, to copy. */
export function embedCode(origin: string, locale: string, key: string, title: string): string {
  const escaped = title.replace(/&/g, "&amp;").replace(/"/g, "&quot;").replace(/</g, "&lt;").replace(/>/g, "&gt;");
  return `<iframe src="${eventLink(origin, locale, key, true)}" title="${escaped}" width="100%" height="820" style="border:0;max-width:560px" loading="lazy"></iframe>`;
}

/** How an event's times are shown: the days and both times, on `zone`'s clock, with the zone's short name. */
function rangeOptions(zone: string) {
  return {
    weekday: "short",
    month: "short",
    day: "numeric",
    year: "numeric",
    hour: "numeric",
    minute: "2-digit",
    timeZoneName: "short",
    timeZone: zone,
  } as const;
}

export function eventTimes(
  format: {
    dateTimeRange: (a: Date, b: Date, o: ReturnType<typeof rangeOptions>) => string;
  },
  e: { starts_at: string; ends_at: string },
  zone: string,
): string {
  // Plain spaces, so the server and the browser give the same text.
  return plainSpaces(format.dateTimeRange(new Date(e.starts_at), new Date(e.ends_at), rangeOptions(zone)));
}
