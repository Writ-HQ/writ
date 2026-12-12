import { describe, expect, it } from "vitest";

import { checkEvent, checkInList, embedCode, eventForm, eventLink, eventTitle, isOnlineUrl, nextStatuses, placesLeft, sortRsvps, whenFrom, type Event, type Rsvp } from "./events";

const zone = "America/Toronto";

const event = (over: Partial<Event> = {}): Event => ({
  id: "e1",
  title_en: "Town hall",
  title_fr: null,
  description_en: "",
  description_fr: "",
  place: "Community Centre",
  online_url: "",
  starts_at: "2026-12-15T23:00:00Z",
  ends_at: "2026-12-16T01:00:00Z",
  capacity: 2,
  public: false,
  public_key: "abc123def456",
  going: 1,
  waitlisted: 0,
  cancelled_at: null,
  created_at: "2026-12-01T00:00:00Z",
  updated_at: "2026-12-01T00:00:00Z",
  ...over,
});

const rsvp = (id: string, status: Rsvp["status"], first: string): Rsvp => ({
  id,
  event_id: "e1",
  person: { id: `p${id}`, first_name: first, last_name: "", deleted: false },
  status,
  source: "team",
  added_by: null,
  status_changed_by: null,
  status_changed_at: null,
  promoted_at: null,
  created_at: "2026-12-01T00:00:00Z",
});

const before = new Date("2026-12-14T12:00:00Z");
const during = new Date("2026-12-16T00:00:00Z");
const after = new Date("2026-12-17T00:00:00Z");

describe("events", () => {
  it("reads the view from the address", () => {
    expect(whenFrom({ when: "past" })).toBe("past");
    expect(whenFrom({ when: "soon" })).toBe("upcoming");
    expect(whenFrom({})).toBe("upcoming");
  });

  it("names an event in the reader's language, or the other", () => {
    expect(eventTitle({ title_en: "Town hall", title_fr: "Assemblée" }, "fr")).toBe("Assemblée");
    expect(eventTitle({ title_en: "Town hall", title_fr: null }, "fr")).toBe("Town hall");
  });

  it("counts places left, or none for no limit", () => {
    expect(placesLeft({ capacity: 2, going: 1 })).toBe(1);
    expect(placesLeft({ capacity: 2, going: 3 })).toBe(0);
    expect(placesLeft({ capacity: null, going: 9 })).toBeNull();
  });

  it("offers checking in only once the event has started", () => {
    expect(nextStatuses(rsvp("1", "going", "Ana"), event(), before)).toEqual(["waitlisted", "cancelled"]);
    expect(nextStatuses(rsvp("1", "going", "Ana"), event(), during)).toEqual(["attended", "no_show", "cancelled"]);
    expect(nextStatuses(rsvp("1", "attended", "Ana"), event(), during)).toEqual(["no_show", "going", "cancelled"]);
  });

  it("gives a place from the waitlist only when one is free", () => {
    expect(nextStatuses(rsvp("1", "waitlisted", "Ana"), event({ going: 2 }), before)).toEqual(["cancelled"]);
    expect(nextStatuses(rsvp("1", "waitlisted", "Ana"), event(), before)).toEqual(["going", "cancelled"]);
    expect(nextStatuses(rsvp("1", "cancelled", "Ana"), event({ capacity: null }), before)).toEqual(["going", "waitlisted"]);
  });

  it("offers no new places once an event is over or cancelled", () => {
    expect(nextStatuses(rsvp("1", "cancelled", "Ana"), event(), after)).toEqual(["attended", "no_show"]);
    expect(nextStatuses(rsvp("1", "going", "Ana"), event({ cancelled_at: "2026-12-10T00:00:00Z" }), before)).toEqual(["cancelled"]);
  });

  it("lists places, then the waitlist, then those cancelled", () => {
    const list = [rsvp("1", "cancelled", "A"), rsvp("2", "waitlisted", "B"), rsvp("3", "going", "C"), rsvp("4", "attended", "D")];
    expect(sortRsvps(list).map((r) => r.id)).toEqual(["3", "4", "2", "1"]);
  });

  it("checks in those with a place, by name", () => {
    const list = [rsvp("1", "going", "Zoé"), rsvp("2", "waitlisted", "Ben"), rsvp("3", "attended", "Amir")];
    expect(checkInList(list, (r) => r.person.first_name ?? "", "en").map((r) => r.id)).toEqual(["3", "1"]);
  });

  it("takes only https links", () => {
    expect(isOnlineUrl("https://meet.example.ca/room")).toBe(true);
    expect(isOnlineUrl("http://meet.example.ca/room")).toBe(false);
    expect(isOnlineUrl("javascript:alert(1)")).toBe(false);
    expect(isOnlineUrl("https://user:pass@example.ca")).toBe(false);
    expect(isOnlineUrl("https://example.ca/a b")).toBe(false);
  });

  it("turns the form into the API's body, times on the workspace's clock", () => {
    const f = {
      ...eventForm(null, zone, "2026-12-15"),
      titleEn: " Town hall ",
      capacity: "40",
      onlineUrl: "https://meet.example.ca/x",
    };
    const got = checkEvent(f, zone);
    expect(got.ok).toBe(true);
    if (!got.ok) return;
    expect(got.body).toMatchObject({
      title_en: "Town hall",
      title_fr: null,
      capacity: 40,
      starts_at: "2026-12-16T00:00:00Z",
      ends_at: "2026-12-16T02:00:00Z",
    });
  });

  it("refuses what the API would", () => {
    const f = eventForm(null, zone, "2026-12-15");
    const got = checkEvent({ ...f, endTime: "18:00", capacity: "0", onlineUrl: "http://x.ca" }, zone);
    expect(got.ok).toBe(false);
    if (got.ok) return;
    expect(got.problems).toEqual({
      title: true,
      length: true,
      capacity: true,
      onlineUrl: true,
    });
  });

  it("fills the form from an event, on the workspace's clock", () => {
    const f = eventForm(event(), zone, "2026-12-01");
    expect(f).toMatchObject({
      titleEn: "Town hall",
      startDate: "2026-12-15",
      startTime: "18:00",
      endDate: "2026-12-15",
      endTime: "20:00",
      capacity: "2",
    });
  });

  it("links the page and its frame", () => {
    expect(eventLink("https://writ.example/", "fr", "abc")).toBe("https://writ.example/fr/events/abc");
    expect(embedCode("https://writ.example", "en", "abc", 'A "big" <night>')).toContain('src="https://writ.example/en/events/abc/embed" title="A &quot;big&quot; &lt;night&gt;"');
  });
});
