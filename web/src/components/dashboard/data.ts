import type { CaseFigures, InboxFigures, Task } from "@/lib/today/today";
import { COMPED } from "@/lib/workspace/billing";
import type { Workspace } from "@/lib/workspace/workspace";

// Fictional data for the public preview (/[locale]/preview), which the
// landing page's hero frames. It has exactly the shape the API gives the
// real overview, so the preview shows only what Writ does. Every name,
// number and post here is made up; texts are messages
// (Dashboard.preview.*), so the preview is in the reader's language.

/** Offices the fictional person belongs to. */
export const offices = [
  { id: "riverside", name: "Riverside Centre office" },
  { id: "hillcrest", name: "Hillcrest community office" },
] as const;

/** The fictional account shown in the preview. */
export const account = {
  name: "Jordan Lee",
  email: "jordan@example.ca",
  initials: "JL",
  face: { avatar: "profiles/chestnut-fringe", tint: "#c9e3dc" },
  chosen: null,
};

/** The workspace the preview is in: an office, seen as its owner, on Eastern time. */
export const workspace: Workspace = {
  id: offices[0].id,
  name: offices[0].name,
  kind: "office",
  packs: [],
  role: "owner",
  timeZone: "America/Toronto",
  emailLanguage: "en",
  checklistHidden: false,
  billing: COMPED,
  sections: null,
};

/** Today's tasks, as GET .../today gives them. */
export const tasks: Task[] = [
  { kind: "my_cases_overdue", count: 2 },
  { kind: "my_tasks_due_today", count: 3 },
  { kind: "my_cases_quiet", count: 3 },
  { kind: "unassigned_cases", count: 4 },
];

/** Cases opened and closed in the last seven days, against the seven before. */
export const cases: CaseFigures = {
  period_days: 7,
  opened: { this_period: 31, last_period: 27 },
  closed: { this_period: 29, last_period: 33 },
};

/** Unread in the inbox: the sidebar's badge is the same number. */
export const inbox: InboxFigures = { unread: 12, messages: 9, comments: 3 };

/** The preview's sidebar badge, as the app shows it: unread in the inbox. */
export const previewCounts = { inbox: inbox.unread } as const;

/** Saved lists, by message key (Dashboard.preview.lists.*). */
export const listKeys = [
  "seniors",
  "newsletter",
  "volunteers",
  "housing",
] as const;

/** Connected accounts the posts go to. Names are made up. */
const pages = {
  facebook: "Riverside Centre office",
  instagram: "@riverside.office",
} as const;

/**
 * The next scheduled posts, by message key (Dashboard.preview.posts.*):
 * hours from now, so they are always still to come.
 */
export const upcoming = [
  { key: "p1", inHours: 20, platform: "facebook" },
  { key: "p2", inHours: 44, platform: "instagram" },
  { key: "p3", inHours: 70, platform: "facebook" },
] as const satisfies readonly {
  key: string;
  inHours: number;
  platform: keyof typeof pages;
}[];

/** A post's account name. */
export const pageName = (platform: keyof typeof pages) => pages[platform];
