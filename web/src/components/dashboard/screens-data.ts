import type { Case, Topic } from "@/lib/cases/cases";
import type { components } from "@/lib/api/schema.gen";
import type { PersonRow, SavedList, Tag } from "@/lib/people/people";
import type { Task } from "@/lib/tasks/tasks";

// Fictional data for the preview's feature screens (/[locale]/preview/<screen>),
// which the features page frames. Like data.ts, it has exactly the shape the
// API gives the app's own screens, so they show only what Writ does. Every
// name, address, number and message here is made up: addresses end in
// example.ca or example.com, and phone numbers are 555-01xx, which are never
// assigned. Dates are counted from the day the page is made, on the preview
// office's clock, so nothing is ever stale.

type S = components["schemas"];
type Locale = "en" | "fr";

/** The screens the preview shows, in the features page's order. */
export const SCREENS = ["contacts", "casework", "email", "inbox", "events", "tasks"] as const;
export type Screen = (typeof SCREENS)[number];

/** Fixed ids in the API's format; the screens link with them, but nothing can be clicked. */
const id = (n: number) => `00000000-0000-4000-8000-${String(n).padStart(12, "0")}`;
const STAMP = "2026-11-02T14:00:00.000Z";

/** The day `days` from `today` (YYYY-MM-DD), as YYYY-MM-DD. */
export function addDays(today: string, days: number): string {
  const d = new Date(`${today}T12:00:00Z`);
  d.setUTCDate(d.getUTCDate() + days);
  return d.toISOString().slice(0, 10);
}

/** An instant `hours` from `now`, as the API writes times. */
const at = (now: number, hours: number) => new Date(now + hours * 3_600_000).toISOString();

// ---- The team ----

export const ME = id(1);
const team = [
  { id: ME, display_name: "Jordan Lee" },
  { id: id(2), display_name: "Priya Shah" },
  { id: id(3), display_name: "Sam Tremblay" },
  { id: id(4), display_name: "Alex Morin" },
];
export const teammates = team.map((m) => ({ id: m.id, name: m.display_name }));

const person = (n: number, first_name: string, last_name: string) => ({ id: id(100 + n), first_name, last_name, deleted: false });
const people = [
  person(1, "Marie", "Gagnon"),
  person(2, "Owen", "Clarke"),
  person(3, "Amara", "Okafor"),
  person(4, "Luc", "Bergeron"),
  person(5, "Hana", "Sato"),
  person(6, "Daniel", "Roy"),
  person(7, "Fatima", "Haddad"),
  person(8, "Ethan", "Wong"),
  person(9, "Chloé", "Pelletier"),
  person(10, "Noah", "Singh"),
] as const;
const [marie, owen, amara, luc, hana, daniel, fatima, ethan, chloe, noah] = people;

// ---- Contacts ----

const words = {
  en: {
    tags: ["Volunteer", "Newsletter", "Seniors", "Housing", "Town hall"],
    lists: ["Newsletter readers", "Volunteers this fall", "Seniors' lunch"],
    topics: ["Housing", "Immigration", "Pensions", "Benefits", "Passports", "Roads"],
    cases: [
      "Landlord won't fix the heating",
      "Visitor visa for a parent",
      "Pension payment two months late",
      "Disability benefit renewal",
      "Passport needed before a funeral",
      "Pothole on Elm Street",
      "Work permit extension",
      "Child benefit stopped",
    ],
    mailings: [
      { name: "December newsletter", subject: "What's on in Riverside this December" },
      { name: "Town hall reminder", subject: "Town hall on Thursday at 7 p.m." },
      { name: "Winter heating help", subject: "Help with heating costs this winter" },
      { name: "Office hours over the holidays", subject: "Our office hours over the holidays" },
    ],
    previews: [
      "Hi, is the office open on Saturday?",
      "Thank you for helping my mother with her pension!",
      "Where can I find the town hall agenda?",
      "Can someone call me about my passport?",
      "Great event last night 👏",
      "Is there parking at the library?",
      "How do I get on the newsletter?",
      "My street still hasn't been plowed.",
    ],
    events: [
      { title: "Town hall: winter services", place: "Riverside public library, Room B" },
      { title: "Seniors' lunch and information session", place: "Elm Street community centre" },
      { title: "Passport and benefits clinic", place: "Riverside Centre office" },
      { title: "Online Q&A: housing help", place: "" },
    ],
    tasks: [
      "Call Marie back about her pension",
      "Send the agency the signed consent form",
      "Book the room for the town hall",
      "Check on the heating repair",
      "Thank the volunteers from Saturday",
      "Draft the January newsletter",
      "Follow up with the passport office",
      "Update the seniors' lunch list",
    ],
  },
  fr: {
    tags: ["Bénévole", "Infolettre", "Aînés", "Logement", "Assemblée"],
    lists: ["Lecteurs de l’infolettre", "Bénévoles de l’automne", "Dîner des aînés"],
    topics: ["Logement", "Immigration", "Pensions", "Prestations", "Passeports", "Voirie"],
    cases: [
      "Le propriétaire ne répare pas le chauffage",
      "Visa de visiteur pour un parent",
      "Paiement de pension en retard de deux mois",
      "Renouvellement de la prestation d’invalidité",
      "Passeport requis avant des funérailles",
      "Nid-de-poule sur la rue Elm",
      "Prolongation du permis de travail",
      "Allocation pour enfants interrompue",
    ],
    mailings: [
      { name: "Infolettre de décembre", subject: "Ce qui se passe à Riverside en décembre" },
      { name: "Rappel de l’assemblée publique", subject: "Assemblée publique jeudi à 19 h" },
      { name: "Aide au chauffage", subject: "De l’aide pour vos frais de chauffage cet hiver" },
      { name: "Heures d’ouverture pendant les fêtes", subject: "Nos heures d’ouverture pendant les fêtes" },
    ],
    previews: [
      "Bonjour, le bureau est-il ouvert samedi?",
      "Merci d’avoir aidé ma mère avec sa pension!",
      "Où trouver l’ordre du jour de l’assemblée?",
      "Quelqu’un peut-il m’appeler au sujet de mon passeport?",
      "Superbe soirée hier 👏",
      "Y a-t-il du stationnement à la bibliothèque?",
      "Comment m’inscrire à l’infolettre?",
      "Ma rue n’est toujours pas déneigée.",
    ],
    events: [
      { title: "Assemblée publique : services d’hiver", place: "Bibliothèque publique de Riverside, salle B" },
      { title: "Dîner des aînés et séance d’information", place: "Centre communautaire de la rue Elm" },
      { title: "Clinique passeports et prestations", place: "Bureau de Riverside Centre" },
      { title: "Questions en ligne : aide au logement", place: "" },
    ],
    tasks: [
      "Rappeler Marie au sujet de sa pension",
      "Envoyer le formulaire de consentement signé à l’organisme",
      "Réserver la salle pour l’assemblée publique",
      "Vérifier la réparation du chauffage",
      "Remercier les bénévoles de samedi",
      "Rédiger l’infolettre de janvier",
      "Relancer le bureau des passeports",
      "Mettre à jour la liste du dîner des aînés",
    ],
  },
} satisfies Record<Locale, unknown>;

export function contactsData(locale: Locale): { rows: PersonRow[]; tags: Tag[]; lists: SavedList[] } {
  const w = words[locale];
  const tags: Tag[] = w.tags.map((name, i) => ({ id: id(200 + i), name }));
  const [volunteer, newsletter, seniors, housing, townHall] = tags as [Tag, Tag, Tag, Tag, Tag];
  const row = (p: (typeof people)[number], email: string, phone: string | null, city: string, t: Tag[]): PersonRow => ({
    id: p.id,
    first_name: p.first_name,
    last_name: p.last_name,
    email,
    phone,
    city,
    tags: t,
  });
  return {
    tags,
    lists: w.lists.map((name, i) => ({ id: id(300 + i), name })),
    rows: [
      row(marie, "marie.gagnon@example.ca", "+16135550101", "Ottawa", [seniors, newsletter]),
      row(owen, "owen.clarke@example.com", "+16135550102", "Ottawa", [volunteer]),
      row(amara, "amara.okafor@example.ca", null, "Gatineau", [newsletter, townHall]),
      row(luc, "luc.bergeron@example.ca", "+18195550103", "Gatineau", [housing]),
      row(hana, "hana.sato@example.com", "+16135550104", "Ottawa", [volunteer, newsletter]),
      row(daniel, "daniel.roy@example.ca", "+16135550105", "Kanata", [seniors]),
      row(fatima, "fatima.haddad@example.com", "+16135550106", "Ottawa", [housing, newsletter]),
      row(ethan, "ethan.wong@example.ca", null, "Nepean", [townHall]),
      row(chloe, "chloe.pelletier@example.ca", "+18195550107", "Gatineau", [volunteer, seniors]),
      row(noah, "noah.singh@example.com", "+16135550108", "Ottawa", [newsletter]),
    ],
  };
}

// ---- Casework ----

export function caseworkData(locale: Locale, today: string, now: number): { cases: Case[]; topics: Topic[] } {
  const w = words[locale];
  const topics: Topic[] = w.topics.map((name, i) => ({ id: id(400 + i), name }));
  const [housingT, immigration, pensions, benefits, passports, roads] = topics as [Topic, Topic, Topic, Topic, Topic, Topic];
  const [priya, sam, alex] = [team[1]!, team[2]!, team[3]!];
  const me = team[0]!;
  const kase = (
    n: number,
    who: (typeof people)[number],
    topic: Topic,
    summary: string,
    status: S["CaseStatus"],
    assignee: (typeof team)[number] | null,
    due: number | null,
    quietDays: number,
    attention: boolean,
  ): Case => ({
    id: id(500 + n),
    number: n,
    person: who,
    topic,
    summary,
    status,
    assignee,
    due_on: due === null ? null : addDays(today, due),
    agency: null,
    agency_contact: null,
    agency_reference: null,
    consent_to_act: "written",
    consent_to_act_on: addDays(today, -20),
    closed_at: status === "closed" ? at(now, -30) : null,
    last_activity_at: at(now, -quietDays * 24),
    needs_attention: attention,
    created_by: me,
    created_at: at(now, -24 * 30),
    updated_at: at(now, -quietDays * 24),
  });
  const s = w.cases;
  return {
    topics,
    cases: [
      kase(151, luc, housingT, s[0]!, "open", priya, 2, 1, false),
      kase(149, fatima, immigration, s[1]!, "open", me, -1, 3, true),
      kase(148, marie, pensions, s[2]!, "waiting", me, 5, 15, true),
      kase(146, daniel, benefits, s[3]!, "open", sam, 0, 2, false),
      kase(145, hana, passports, s[4]!, "open", null, 1, 0, true),
      kase(142, ethan, roads, s[5]!, "waiting", alex, 9, 6, false),
      kase(139, amara, immigration, s[6]!, "open", priya, 12, 4, false),
      kase(137, noah, benefits, s[7]!, "waiting", sam, 7, 9, false),
    ],
  };
}

// ---- Email ----

export function emailData(locale: Locale, now: number): { mailings: S["Mailing"][]; lists: SavedList[] } {
  const w = words[locale];
  const lists = w.lists.map((name, i) => ({ id: id(300 + i), name }));
  const content = (i: number) => ({ subject: w.mailings[i]!.subject, body: "" });
  const stats = (delivered: number, clicked: number, unsubscribed: number, bounced: number): S["MailingStats"] => ({
    waiting: 0,
    sent: delivered + bounced,
    failed: 0,
    cancelled: 0,
    delivered,
    bounced,
    complained: 0,
    opened: 0,
    clicked,
    unsubscribed,
  });
  const mailing = (i: number, status: S["MailingStatus"], list: number | null, over: Partial<S["Mailing"]>): S["Mailing"] => ({
    id: id(600 + i),
    name: w.mailings[i]!.name,
    status,
    en: content(i),
    fr: content(i),
    list_id: list === null ? null : lists[list]!.id,
    picture: null,
    require_opt_in: true,
    ab_test: null,
    recipient_count: null,
    stats: null,
    stats_by_variant: null,
    test_ends_at: null,
    winner: null,
    created_by: ME,
    sent_by: null,
    started_at: null,
    finished_at: null,
    scheduled_at: null,
    scheduled_by: null,
    schedule_failure: null,
    review_requested_at: null,
    review_refusal: null,
    held_until: null,
    created_at: at(now, -24 * 10),
    updated_at: at(now, -24 * 2),
    ...over,
  });
  return {
    lists,
    mailings: [
      mailing(3, "draft", null, {}),
      mailing(2, "scheduled", 0, { scheduled_at: at(now, 40), scheduled_by: ME }),
      mailing(1, "sent", null, {
        recipient_count: 1210,
        stats: stats(1169, 214, 6, 41),
        sent_by: ME,
        started_at: at(now, -24 * 3),
        finished_at: at(now, -24 * 3 + 1),
      }),
      mailing(0, "sent", 0, {
        recipient_count: 2384,
        stats: stats(2331, 402, 11, 53),
        sent_by: ME,
        started_at: at(now, -24 * 12),
        finished_at: at(now, -24 * 12 + 1),
      }),
    ],
  };
}

// ---- Social inbox ----

export const inboxAccounts = [
  { id: id(700), name: "Riverside Centre office", platform: "facebook" as const },
  { id: id(701), name: "@riverside.office", platform: "instagram" as const },
] as const;

export function inboxData(locale: Locale, now: number): S["SocialThread"][] {
  const w = words[locale];
  const thread = (n: number, account: 0 | 1, kind: S["SocialThreadKind"], participant: string, linked: (typeof people)[number] | null, unread: boolean, minutesAgo: number): S["SocialThread"] => ({
    id: id(800 + n),
    account_id: inboxAccounts[account].id,
    account_name: inboxAccounts[account].name,
    platform: inboxAccounts[account].platform,
    kind,
    post_id: kind === "comments" ? `post-${n}` : null,
    post_url: null,
    participant_name: participant,
    person: linked,
    status: "open",
    unread,
    preview: w.previews[n]!,
    last_message_at: new Date(now - minutesAgo * 60_000).toISOString(),
    reply_until: kind === "messages" ? new Date(now + (24 * 60 - minutesAgo) * 60_000).toISOString() : null,
    created_at: STAMP,
    updated_at: STAMP,
  });
  return [
    thread(0, 0, "messages", "Owen Clarke", owen, true, 4),
    thread(1, 0, "messages", "Marie Gagnon", marie, true, 22),
    thread(2, 1, "comments", "amara.okafor", amara, true, 47),
    thread(3, 0, "messages", "Hana Sato", hana, true, 95),
    thread(4, 1, "comments", "ethan.w", null, false, 180),
    thread(5, 0, "comments", "Daniel Roy", daniel, false, 300),
    thread(6, 1, "messages", "noah.singh", noah, false, 520),
    thread(7, 0, "messages", "Luc Bergeron", luc, false, 900),
  ];
}

// ---- Events ----

export function eventsData(locale: Locale, now: number): S["Event"][] {
  const en = words.en.events;
  const fr = words.fr.events;
  const here = words[locale].events;
  /** At `hour` o'clock Eastern, `days` from now. */
  const on = (days: number, hour: number) => {
    const d = new Date(now + days * 86_400_000);
    d.setUTCHours(hour + 5, 0, 0, 0);
    return d.toISOString();
  };
  const event = (i: number, days: number, hour: number, hours: number, capacity: number | null, going: number, waitlisted: number, online: boolean): S["Event"] => ({
    id: id(900 + i),
    title_en: en[i]!.title,
    title_fr: fr[i]!.title,
    description_en: "",
    description_fr: "",
    place: online ? "" : here[i]!.place,
    online_url: online ? "https://meet.example.com/riverside" : "",
    starts_at: on(days, hour),
    ends_at: on(days, hour + hours),
    capacity,
    public: true,
    public_key: `event-${i}`,
    going,
    waitlisted,
    cancelled_at: null,
    created_at: STAMP,
    updated_at: STAMP,
  });
  return [event(0, 3, 19, 2, 120, 87, 0, false), event(1, 8, 12, 2, 40, 40, 6, false), event(2, 12, 10, 4, null, 23, 0, false), event(3, 17, 18, 1, null, 54, 0, true)];
}

// ---- Tasks ----

export function tasksData(locale: Locale, today: string, now: number): Task[] {
  const w = words[locale].tasks;
  const me = team[0]!;
  const task = (n: number, who: (typeof people)[number] | null, assignee: (typeof team)[number] | null, due: number | null): Task => ({
    id: id(1000 + n),
    title: w[n]!,
    notes: "",
    person: who,
    assignee,
    due_on: due === null ? null : addDays(today, due),
    overdue: due !== null && due < 0,
    done: false,
    done_at: null,
    done_by: null,
    created_by: me,
    created_at: at(now, -24 * 5),
    updated_at: at(now, -24),
  });
  return [
    task(0, marie, me, -1),
    task(1, fatima, me, 0),
    task(2, null, me, 0),
    task(3, luc, me, 0),
    task(4, null, me, 2),
    task(5, null, me, 6),
    task(6, hana, me, 1),
    task(7, null, me, null),
  ];
}
