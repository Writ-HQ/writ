import type { ActionError, FieldProblem } from "../actions/result";
import type { components } from "../api/schema.gen";
import { LIST_PAGE } from "../paging";

// Mailings as the web app shows and edits them (decision 0022). Pure, so
// the list, the mailing page and the forms share it, and tests can check it.

type S = components["schemas"];
export type Mailing = S["Mailing"];
export type MailingStatus = S["MailingStatus"];
export type MailingStats = S["MailingStats"];
export type MailingContent = S["MailingContent"];
export type MailSettings = S["MailSettings"];
export type MailingAudience = S["MailingAudience"];
export type ScheduleFailure = S["MailingScheduleFailure"];
export type SubjectTest = S["MailingSubjectTest"];
export type Variant = S["MailingVariant"];
export type MailingWinner = S["MailingWinner"];
export type Lang = "en" | "fr";

export const langs: readonly Lang[] = ["en", "fr"];
export const SUBJECT_MAX = 200;
export const BODY_MAX = 50_000;
export const NAME_MAX = 200;

// ---- The list ----

/** The list's cursor from its URL (`after`), ids only; anything odd is the first page. */
export function cursorFrom(params: Record<string, string | string[] | undefined>): string | null {
  const after = params.after;
  return typeof after === "string" && after.length > 0 && after.length <= 500 ? after : null;
}

/** The API's query for one page of mailings. */
export function listQuery(cursor: string | null) {
  return { limit: LIST_PAGE, ...(cursor ? { cursor } : {}) };
}

/** The languages a mailing is written in, English first. */
export function languagesOf(m: Pick<Mailing, "en" | "fr">): Lang[] {
  return langs.filter((l) => m[l] !== null);
}

/** Whether a mailing can still change: a draft, or scheduled (changing it returns it to draft). */
export function isUnsent(status: MailingStatus): boolean {
  return status === "draft" || status === "scheduled";
}

/** The safeguards on a workspace's free trial, as the API has them (decision 0067, messaging/review.go). */
export const reviewThreshold = 500;
export const dailyTrialLimit = 200;

/** Whether a mailing is going out: being sent, or its subject test's groups are (decision 0061). */
export function isGoing(status: MailingStatus): boolean {
  return status === "sending" || status === "testing";
}

/**
 * How often the mailing page reloads, or null for not at all: every few
 * seconds while messages are going out, and every minute while a subject
 * test waits, so its results and the winner show up without a reload.
 */
export function refreshEvery(m: Pick<Mailing, "status" | "stats_by_variant">): number | null {
  if (m.status === "sending") return 4000;
  if (m.status === "testing") return groupsBusy(m) ? 4000 : 60_000;
  return null;
}

/** Who a mailing goes to: everyone, a list the page knows, or a list since deleted. */
export type Audience = { kind: "everyone" } | { kind: "list"; name: string } | { kind: "deletedList" };

export function audienceOf(listId: string | null, lists: readonly { id: string; name: string }[]): Audience {
  if (!listId) return { kind: "everyone" };
  const list = lists.find((l) => l.id === listId);
  return list ? { kind: "list", name: list.name } : { kind: "deletedList" };
}

// ---- Progress and results ----

export type Progress = {
  /** People it is going to. */
  total: number;
  /** Handed to the mail provider, failed, or stopped: no longer waiting. */
  done: number;
  /** 0 to 100, rounded down, so 100 means every one is done. */
  percent: number;
};

/** How far a mailing has got, from its counts. */
export function progressOf(m: Pick<Mailing, "recipient_count" | "stats">): Progress | null {
  const s = m.stats;
  if (!s) return null;
  const done = s.sent + s.failed + s.cancelled;
  const total = Math.max(m.recipient_count ?? 0, done + s.waiting);
  const percent = total === 0 ? 100 : Math.floor((done / total) * 100);
  return { total, done, percent };
}

/** The counts the provider reports, in the order the page shows them. */
// Opens are not among them: Writ never counts opens (decision 0044).
/** The longest description of a mailing's picture, in characters (decision 0052). */
export const PICTURE_ALT_MAX = 300;

/** Where the browser loads a mailing's picture from: through the app, which holds the token. */
export function mailingPictureSrc(locale: string, mailingId: string, pictureId: string): string {
  return `/${locale}/app/email/${mailingId}/picture?v=${encodeURIComponent(pictureId)}`;
}

/**
 * What the mail provider has reported, in sentences: how many of those
 * sent were delivered, then only what happened (bounces, spam reports,
 * unsubscribes, clicks). Nothing reported yet is said once.
 */
export type ResultLine =
  | { key: "delivered"; count: number; of: number }
  | { key: "bounced" | "complained" | "unsubscribed" | "clicked"; count: number }
  | { key: "nothingYet" };

export function resultLines(s: Pick<MailingStats, "sent" | "delivered" | "bounced" | "complained" | "unsubscribed" | "clicked">): ResultLine[] {
  if (s.sent === 0) return [];
  const lines: ResultLine[] = [];
  if (s.delivered > 0) lines.push({ key: "delivered", count: s.delivered, of: s.sent });
  for (const key of ["bounced", "complained", "unsubscribed", "clicked"] as const) {
    if (s[key] > 0) lines.push({ key, count: s[key] });
  }
  return lines.length > 0 ? lines : [{ key: "nothingYet" }];
}

export const reportedCounts = ["delivered", "clicked", "unsubscribed", "bounced", "complained"] as const satisfies readonly (keyof MailingStats)[];

// ---- Subject tests (decision 0061) ----

/** The percentages of the audience each test group can be, and the hours a test can wait. */
export const TEST_SHARES = [10, 15, 20, 25] as const;
export const TEST_WAITS = Array.from({ length: 24 }, (_, i) => i + 1);
/** The smallest audience a subject test is sent to. */
export const TEST_MIN_AUDIENCE = 1000;
/** How long after a test ends subject A goes when clicks aren't counted and no one chose. */
export const FALLBACK_HOURS = 24;

/** Whether a test's groups still have people waiting or being sent: no winner can be chosen yet. */
export function groupsBusy(m: Pick<Mailing, "stats_by_variant">): boolean {
  const g = m.stats_by_variant;
  return g !== null && g.a.waiting + g.b.waiting > 0;
}

/** Everyone in one test group: whatever happened to them. */
function groupSize(s: MailingStats): number {
  return s.waiting + s.sent + s.failed + s.cancelled;
}

/** A test's groups together, and the rest of the audience, who wait for the winner. */
export function testSplit(m: Pick<Mailing, "stats_by_variant" | "recipient_count">): { groups: number; done: number; rest: number } | null {
  const g = m.stats_by_variant;
  if (!g) return null;
  const groups = groupSize(g.a) + groupSize(g.b);
  const done = groups - g.a.waiting - g.b.waiting;
  return { groups, done, rest: Math.max(0, (m.recipient_count ?? 0) - groups) };
}

/** The share of a group sent the mailing who clicked a link, 0 to 100 with one decimal, or null before any were sent. */
export function clickRate(s: Pick<MailingStats, "sent" | "clicked">): number | null {
  return s.sent === 0 ? null : Math.round((s.clicked / s.sent) * 1000) / 10;
}

/** When subject A goes, if clicks aren't counted and no one chooses. */
export function fallbackAt(testEndsAt: string): string {
  return new Date(Date.parse(testEndsAt) + FALLBACK_HOURS * 3_600_000).toISOString();
}

/** Whether a winner can be chosen now: testing, no winner yet, and the groups all sent. */
export function canChoose(m: Pick<Mailing, "status" | "winner" | "stats_by_variant">): boolean {
  return m.status === "testing" && m.winner === null && !groupsBusy(m);
}

// ---- The draft form ----

/** What the draft form holds: every value as typed; "" for empty, and "" for everyone. */
export type MailingFormValues = {
  name: string;
  en_subject: string;
  en_body: string;
  fr_subject: string;
  fr_body: string;
  list_id: string;
  require_opt_in: boolean;
  /** Its subject test: on or off, subject B in each language, and the share and wait as typed. */
  test_on: boolean;
  en_subject_b: string;
  fr_subject_b: string;
  test_share: string;
  test_wait: string;
};

export const emptyMailing: MailingFormValues = {
  name: "",
  en_subject: "",
  en_body: "",
  fr_subject: "",
  fr_body: "",
  list_id: "",
  require_opt_in: true,
  test_on: false,
  en_subject_b: "",
  fr_subject_b: "",
  test_share: "20",
  test_wait: "4",
};

export function mailingToForm(m: Mailing): MailingFormValues {
  return {
    name: m.name,
    en_subject: m.en?.subject ?? "",
    en_body: m.en?.body ?? "",
    fr_subject: m.fr?.subject ?? "",
    fr_body: m.fr?.body ?? "",
    list_id: m.list_id ?? "",
    require_opt_in: m.require_opt_in,
    test_on: m.ab_test !== null,
    en_subject_b: m.ab_test?.subject_en ?? "",
    fr_subject_b: m.ab_test?.subject_fr ?? "",
    test_share: String(m.ab_test?.share ?? emptyMailing.test_share),
    test_wait: String(m.ab_test?.wait_hours ?? emptyMailing.test_wait),
  };
}

/** The form fields that hold the two versions, shared by mailings and templates. */
export type VersionFields = Pick<MailingFormValues, "en_subject" | "en_body" | "fr_subject" | "fr_body">;

/** One language's version from the form: null when both parts are empty. */
export function versionOf(v: VersionFields, l: Lang): MailingContent | null {
  const subject = v[`${l}_subject`].trim();
  const body = v[`${l}_body`].trim();
  return subject || body ? { subject, body } : null;
}

/**
 * The form fields that need filling: a version is both a subject and a
 * body, or left out altogether. Keyed by form field, as "required".
 */
export function versionProblems(v: VersionFields): Partial<Record<keyof VersionFields, "required">> {
  const out: Partial<Record<keyof VersionFields, "required">> = {};
  for (const l of langs) {
    const c = versionOf(v, l);
    if (!c) continue;
    if (!c.subject) out[`${l}_subject`] = "required";
    if (!c.body) out[`${l}_body`] = "required";
  }
  return out;
}

/**
 * The form's subject test as the API takes it, or null when it is off.
 * Subject B is sent only for the languages the mailing is written in.
 */
export function testOf(v: MailingFormValues): SubjectTest | null {
  if (!v.test_on) return null;
  const b = (l: Lang) => (versionOf(v, l) ? v[`${l}_subject_b`].trim() : null);
  return {
    subject_en: b("en"),
    subject_fr: b("fr"),
    share: Number(v.test_share) as SubjectTest["share"],
    wait_hours: Number(v.test_wait),
  };
}

/**
 * What is wrong with the form's subject test, keyed by form field: B is
 * needed in each language written and differs from A, and the mailing
 * must be written first.
 */
export type TestProblem = "requiredB" | "sameAsA" | "writeFirst";
export function testProblems(v: MailingFormValues): Partial<Record<"test_on" | "en_subject_b" | "fr_subject_b", TestProblem>> {
  if (!v.test_on) return {};
  const out: Partial<Record<"test_on" | "en_subject_b" | "fr_subject_b", TestProblem>> = {};
  let written = 0;
  for (const l of langs) {
    const c = versionOf(v, l);
    if (!c) continue;
    written++;
    const b = v[`${l}_subject_b`].trim();
    if (!b) out[`${l}_subject_b`] = "requiredB";
    else if (b === c.subject) out[`${l}_subject_b`] = "sameAsA";
  }
  if (written === 0) out.test_on = "writeFirst";
  return out;
}

/** The form field an API field problem belongs on (`ab_test.subject_en` is `en_subject_b`). */
export function formFieldOf(apiField: string): string {
  const test: Record<string, string> = {
    ab_test: "test_on",
    "ab_test.subject_en": "en_subject_b",
    "ab_test.subject_fr": "fr_subject_b",
    "ab_test.share": "test_share",
    "ab_test.wait_hours": "test_wait",
  };
  return test[apiField] ?? apiField.replace(".", "_");
}

export type MailingCreateBody = {
  name: string;
  en?: MailingContent;
  fr?: MailingContent;
  list_id?: string;
  require_opt_in: boolean;
  ab_test?: SubjectTest;
};
export type MailingUpdateBody = Partial<Omit<MailingCreateBody, "require_opt_in">> & {
  require_opt_in?: boolean;
  clear?: ("en" | "fr" | "list_id" | "ab_test")[];
};

/** A new draft's body: what was typed, leaving out what is empty. */
export function createBody(v: MailingFormValues): MailingCreateBody {
  const body: MailingCreateBody = { name: v.name.trim(), require_opt_in: v.require_opt_in };
  for (const l of langs) {
    const c = versionOf(v, l);
    if (c) body[l] = c;
  }
  if (v.list_id) body.list_id = v.list_id;
  const test = testOf(v);
  if (test) body.ab_test = test;
  return body;
}

/** An edit's body: only what changed, with emptied versions and "everyone" in `clear`. */
export function updateBody(v: MailingFormValues, before: MailingFormValues): MailingUpdateBody {
  const body: MailingUpdateBody = {};
  const clear: NonNullable<MailingUpdateBody["clear"]> = [];
  if (v.name.trim() !== before.name.trim()) body.name = v.name.trim();
  for (const l of langs) {
    const now = versionOf(v, l);
    const was = versionOf(before, l);
    if (now?.subject === was?.subject && now?.body === was?.body) continue;
    if (now) body[l] = now;
    else clear.push(l);
  }
  if (v.list_id !== before.list_id) {
    if (v.list_id) body.list_id = v.list_id;
    else clear.push("list_id");
  }
  if (v.require_opt_in !== before.require_opt_in) body.require_opt_in = v.require_opt_in;
  // The test is sent whole whenever it changes, including when a language
  // is added or removed: the API needs subject B in each language written.
  const test = testOf(v);
  if (JSON.stringify(test) !== JSON.stringify(testOf(before))) {
    if (test) body.ab_test = test;
    else if (before.test_on) clear.push("ab_test");
  }
  if (clear.length) body.clear = clear;
  return body;
}

// ---- Mail settings ----

export type MailSettingsFormValues = { from_name: string; reply_to: string; postal_address: string };

export function settingsToForm(s: MailSettings | null): MailSettingsFormValues {
  return { from_name: s?.from_name ?? "", reply_to: s?.reply_to ?? "", postal_address: s?.postal_address ?? "" };
}

/** The settings as the API takes them: trimmed, the address one line per line with blank lines dropped. */
export function settingsBody(v: MailSettingsFormValues): MailSettingsFormValues {
  const postal = v.postal_address
    .split(/\r?\n/)
    .map((l) => l.trim())
    .filter(Boolean)
    .join("\n");
  return { from_name: v.from_name.trim(), reply_to: v.reply_to.trim(), postal_address: postal };
}

// ---- Errors ----

/** What the screen was doing when an action failed: the same code means different things. */
export type MailStep = "save" | "test" | "send" | "cancel" | "delete" | "settings" | "schedule" | "unschedule" | "template" | "winner";

/** Messages the Email screen words itself, under App.email.errors. */
export type MailProblem =
  | "notConfigured"
  | "settingsRequired"
  | "noRecipients"
  | "noVersion"
  | "listGone"
  | "noVerifiedAddress"
  | "notDraft"
  | "notSending"
  | "badTime"
  | "notScheduled"
  | "tooManyTemplates"
  | "templateGone"
  | "tooSmall"
  | "cannotChoose";

/**
 * The Email screen's own wording for an action's failure, or null to use
 * the app's general words (App.errors). `provider_not_configured` from
 * send or test means this server cannot send email (MAIL_FROM is not set).
 */
export function mailProblem(step: MailStep, error: ActionError, fields?: Record<string, FieldProblem>): MailProblem | null {
  if (error === "provider_not_configured") return "notConfigured";
  if (error === "mail_settings_required") return "settingsRequired";
  if (error === "no_recipients") return "noRecipients";
  if (error === "audience_too_small") return "tooSmall";
  if (step === "winner") return error === "conflict" ? "cannotChoose" : null;
  if (error === "validation_failed" && step === "schedule" && fields && "send_at" in fields) return "badTime";
  if (error === "validation_failed" && fields && "template_id" in fields) return "templateGone";
  if (step === "template") {
    if (error === "conflict") return "tooManyTemplates";
    if (error === "validation_failed" && fields && ("en" in fields || "mailing_id" in fields)) return "noVersion";
    return null;
  }
  if (error === "validation_failed" && (step === "send" || step === "test" || step === "schedule")) {
    if (fields && "list_id" in fields) return "listGone";
    if (fields && ("en" in fields || "fr" in fields)) return "noVersion";
  }
  if (error === "conflict") {
    if (step === "test") return "noVerifiedAddress";
    if (step === "cancel") return "notSending";
    if (step === "unschedule") return "notScheduled";
    if (step === "send" || step === "save" || step === "delete" || step === "schedule") return "notDraft";
  }
  return null;
}

/**
 * Who a draft would reach, by version, leaving out the versions no one
 * would get: for "12 in English, 3 in French".
 */
export function audienceParts(a: MailingAudience): { version: "en" | "fr" | "both"; count: number }[] {
  return (["en", "fr", "both"] as const).filter((v) => a[v] > 0).map((version) => ({ version, count: a[version] }));
}

// ---- Who a saved draft would reach (decision 0031) ----

/** The languages a saved draft is written in. */
export function writtenIn(saved: MailingFormValues): Lang[] {
  return langs.filter((l) => saved[`${l}_subject`].trim() !== "" && saved[`${l}_body`].trim() !== "");
}

/**
 * What decides who a saved draft goes to, and in which language: its
 * list, whether it needs opt-in, and which versions are written. The send
 * panel counts again only when this changes, not on every save.
 */
export function audienceKey(saved: MailingFormValues): string {
  // The test's share decides the size of its groups, which come with the count.
  return JSON.stringify([saved.list_id, saved.require_opt_in, writtenIn(saved), saved.test_on ? saved.test_share : null]);
}

/** The count as the send panel has it: being counted, counted, or not to be had. */
export type Reach = { state: "counting" } | { state: "known"; audience: MailingAudience } | { state: "failed" };

/** Why a test can't be sent yet. */
export type TestBlocker = "settings" | "unsaved" | "noVersion";
/**
 * Why the draft can't be sent yet. "counting" and "countFailed" are shown
 * where the count goes, not as a notice.
 */
export type SendBlocker = TestBlocker | "listGone" | "counting" | "countFailed" | "nobodyOptedIn" | "nobodyNotOptedOut" | "tooSmall";

type Draft = { configured: boolean; dirty: boolean; written: number };

export function testBlocker(d: Draft): TestBlocker | null {
  return !d.configured ? "settings" : d.dirty ? "unsaved" : d.written === 0 ? "noVersion" : null;
}

/**
 * Why Send is disabled, or null. It stays disabled until the count is
 * known and above zero. At zero, the reason worded depends on whether
 * the draft needs opt-in, since that changes who could be missing.
 */
export function sendBlocker(
  d: Draft & {
    listMissing: boolean;
    requireOptIn: boolean;
    reach: Reach;
    testOn?: boolean;
  },
): SendBlocker | null {
  const first = testBlocker(d);
  if (first) return first;
  if (d.listMissing) return "listGone";
  if (d.reach.state === "counting") return "counting";
  if (d.reach.state === "failed") return "countFailed";
  if (d.reach.audience.count === 0) return d.requireOptIn ? "nobodyOptedIn" : "nobodyNotOptedOut";
  if (d.testOn && d.reach.audience.count < TEST_MIN_AUDIENCE) return "tooSmall";
  return null;
}

// ---- Scheduling (decision 0058) ----

/**
 * Why the draft can't be scheduled yet: as for a test, or its list was
 * deleted, or it has a subject test and its audience is known to be under
 * 1,000 now. Who it reaches is checked again when it goes out.
 */
export function scheduleBlocker(d: Draft & { listMissing: boolean; testOn?: boolean; reach?: Reach }): TestBlocker | "listGone" | "tooSmall" | null {
  const first = testBlocker(d) ?? (d.listMissing ? "listGone" : null);
  if (first) return first;
  if (d.testOn && d.reach?.state === "known" && d.reach.audience.count < TEST_MIN_AUDIENCE) return "tooSmall";
  return null;
}

/** A mailing is scheduled at least a minute and at most 365 days ahead, as the API requires. */
export const SCHEDULE_MAX_DAYS = 365;

export type ScheduleProblem = "required" | "invalid" | "past" | "tooFar";

/** What is wrong with the time chosen (an instant from fromWallClock, or null when it doesn't exist), or null. */
export function scheduleProblem(iso: string | null, filled: boolean, now: Date): ScheduleProblem | null {
  if (!filled) return "required";
  if (!iso) return "invalid";
  const ms = Date.parse(iso);
  if (ms <= now.getTime() + 60_000) return "past";
  if (ms > now.getTime() + SCHEDULE_MAX_DAYS * 86_400_000) return "tooFar";
  return null;
}
