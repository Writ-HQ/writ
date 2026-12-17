import type { components } from "../api/schema.gen";
import { altTooLong, instagramProblem, picturesBody, samePictures, toFormPictures, type FormPicture, type PictureBody, type PictureProblem } from "./pictures";
import { fromWallClock, isFuture, toWallClock } from "./time";
import { LIST_PAGE } from "../paging";

// Scheduled posts as the web app shows and edits them (decisions 0025 and
// 0034).
// Pure, so the list, the post page and the form share it, and tests can
// check it.

type S = components["schemas"];
export type Post = S["SocialPost"];
export type PostStatus = S["SocialPostStatus"];
export type PostFailure = S["SocialPostFailure"];
export type SocialAccount = S["SocialAccount"];
export type Platform = S["SocialPlatform"];

/** The API's limits (CreateSocialPostRequest, RejectSocialPostRequest). */
export const MAX_TEXT = 5000;
export const MAX_LINK = 2000;
export const MAX_NOTE = 1000;

export const statuses: readonly PostStatus[] = ["draft", "pending", "scheduled", "publishing", "published", "failed"];

/**
 * What a post shows as. A draft an owner or admin sent back keeps its
 * note until it is next asked for approval: that is "sent back".
 */
export type PostState = PostStatus | "sent_back";

export function stateOf(p: Pick<Post, "status" | "review_note">): PostState {
  return p.status === "draft" && p.review_note ? "sent_back" : p.status;
}

// ---- What a role may do with a post now ----

/** A post can be changed until it is being published. */
export const canEdit = (p: Pick<Post, "status">) => p.status !== "publishing" && p.status !== "published";
export const canDelete = (p: Pick<Post, "status">) => p.status !== "publishing";
export const canSubmit = (p: Pick<Post, "status">) => p.status === "draft";
export const canApprove = (p: Pick<Post, "status">) => p.status === "draft" || p.status === "pending";
export const canReject = (p: Pick<Post, "status">) => p.status === "pending";

/**
 * Why approving would be refused before anyone tries: the Page has been
 * disconnected (409), or the chosen time has passed (422). Null when it can
 * be approved.
 */
export function approveBlocker(p: Pick<Post, "scheduled_for">, account: Pick<SocialAccount, "status"> | undefined, now: Date): "disconnected" | "past" | null {
  if (!account || account.status !== "connected") return "disconnected";
  if (p.scheduled_for && Date.parse(p.scheduled_for) <= now.getTime()) return "past";
  return null;
}

// ---- The list ----

/** The list's tabs: everything, or one status. */
export type PostFilter = "all" | PostStatus;

/** Tabs in the order the work goes; "publishing" is short-lived and stays under All. */
export const filters: readonly PostFilter[] = ["all", "pending", "draft", "scheduled", "published", "failed"];

export type PostFilters = { status: PostFilter; cursor: string | null };

const one = (v: string | string[] | undefined) => (typeof v === "string" ? v : undefined);

/** The list's filters from its URL, ignoring anything that is not a known value. */
export function filtersFrom(params: Record<string, string | string[] | undefined>): PostFilters {
  const status = one(params.status);
  const after = one(params.after);
  return {
    status: (statuses as readonly string[]).includes(status ?? "") ? (status as PostStatus) : "all",
    cursor: after && after.length <= 500 ? after : null,
  };
}

/**
 * Whether a tab lists the next to go out first: those with no time (they go
 * as soon as they are approved), then soonest first. Waiting for approval
 * and Scheduled do; the others are newest first.
 */
export const bySchedule = (f: PostFilter) => f === "pending" || f === "scheduled";

/** The API's query for the filters. */
export function listQuery(f: PostFilters) {
  return {
    limit: LIST_PAGE,
    ...(f.cursor ? { cursor: f.cursor } : {}),
    ...(f.status === "all" ? {} : { status: f.status }),
    ...(bySchedule(f.status) ? { order: "scheduled" as const } : {}),
  };
}

// ---- Accounts ----

/** The accounts a post can go to: connected Facebook Pages and Instagram accounts (an Instagram post needs a picture). */
export function postableAccounts(accounts: readonly SocialAccount[]): SocialAccount[] {
  return accounts.filter((a) => a.status === "connected");
}

// ---- The form ----

export type When = "approved" | "at";

/** What the post form holds: every value as typed; "" for empty. */
export type PostFormValues = {
  account_id: string;
  text: string;
  link: string;
  when: When;
  /** YYYY-MM-DD and HH:mm on the workspace's clock. */
  date: string;
  time: string;
  /** In the order they are shown. */
  pictures: FormPicture[];
};

export function emptyPost(accountId: string): PostFormValues {
  return { account_id: accountId, text: "", link: "", when: "approved", date: "", time: "", pictures: [] };
}

export function postToForm(p: Post, zone?: string): PostFormValues {
  const at = p.scheduled_for ? toWallClock(p.scheduled_for, zone) : null;
  return {
    account_id: p.account_id,
    text: p.text,
    link: p.link ?? "",
    when: at ? "at" : "approved",
    date: at?.date ?? "",
    time: at?.time ?? "",
    pictures: toFormPictures(p.pictures),
  };
}

/** Whether a link is one the API takes: http or https, with a host, no spaces. */
export function isLink(value: string): boolean {
  if (value.length > MAX_LINK || /\s/.test(value)) return false;
  try {
    const u = new URL(value);
    return (u.protocol === "http:" || u.protocol === "https:") && u.host !== "";
  } catch {
    return false;
  }
}

export type PostProblem = "required" | "tooLong" | "link" | "noTime" | "noSuchTime" | "past" | "invalid" | PictureProblem;

/**
 * What is wrong with the form, by field; empty when it can be sent.
 * `platform` is the chosen account's: Instagram has rules of its own.
 */
export function checkForm(v: PostFormValues, now: Date, zone?: string, platform?: Platform): Partial<Record<keyof PostFormValues, PostProblem>> {
  const out: Partial<Record<keyof PostFormValues, PostProblem>> = {};
  if (altTooLong(v.pictures)) out.pictures = "altTooLong";
  else if (platform === "instagram") {
    const problem = instagramProblem(v.pictures, v.text, v.link);
    if (problem === "caption" || problem === "hashtags" || problem === "mentions") out.text = problem;
    else if (problem) out.pictures = problem;
  }
  if (!v.account_id) out.account_id = "required";
  if (!v.text.trim()) out.text = "required";
  else if ([...v.text].length > MAX_TEXT) out.text = "tooLong";
  if (v.link.trim() && !isLink(v.link.trim())) out.link = "link";
  if (v.when === "at") {
    if (!v.date || !v.time) out[v.date ? "time" : "date"] = "noTime";
    else {
      const at = fromWallClock({ date: v.date, time: v.time }, zone);
      if (!at) out.time = "noSuchTime";
      else if (!isFuture(at, now)) out.time = "past";
    }
  }
  return out;
}

export type PostCreateBody = { account_id: string; text: string; link?: string; scheduled_for?: string; pictures?: PictureBody[] };
export type PostUpdateBody = Partial<PostCreateBody> & { clear?: ("link" | "scheduled_for")[] };

function scheduled(v: PostFormValues, zone?: string): string | null {
  return v.when === "at" ? fromWallClock({ date: v.date, time: v.time }, zone) : null;
}

/** A new post's body: what was typed, leaving out what is empty. */
export function createBody(v: PostFormValues, zone?: string): PostCreateBody {
  const body: PostCreateBody = { account_id: v.account_id, text: v.text };
  if (v.link.trim()) body.link = v.link.trim();
  const at = scheduled(v, zone);
  if (at) body.scheduled_for = at;
  if (v.pictures.length) body.pictures = picturesBody(v.pictures);
  return body;
}

/** An edit's body: only what changed, with emptied fields in `clear`. */
export function updateBody(v: PostFormValues, before: PostFormValues, zone?: string): PostUpdateBody {
  const body: PostUpdateBody = {};
  const clear: ("link" | "scheduled_for")[] = [];
  if (v.account_id !== before.account_id) body.account_id = v.account_id;
  if (v.text !== before.text) body.text = v.text;
  const link = v.link.trim();
  if (link !== before.link.trim()) {
    if (link) body.link = link;
    else clear.push("link");
  }
  const at = scheduled(v, zone);
  if (at !== scheduled(before, zone)) {
    if (at) body.scheduled_for = at;
    else clear.push("scheduled_for");
  }
  if (!samePictures(v.pictures, before.pictures)) body.pictures = picturesBody(v.pictures);
  if (clear.length) body.clear = clear;
  return body;
}
