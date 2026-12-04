import type { components } from "../api/schema.gen";
import { isId } from "../workspace/workspace";

// The inbox as the web app shows it: Facebook Page and Instagram messages
// (decision 0024). Pure, so the list, the conversation and the accounts
// page share it, and tests can check it.

type S = components["schemas"];
export type SocialAccount = S["SocialAccount"];
export type SocialThread = S["SocialThread"];
export type SocialMessage = S["SocialMessage"];
export type SocialPlatform = S["SocialPlatform"];
export type ThreadStatus = S["SocialThreadStatus"];
export type MessageFailure = S["SocialMessageFailure"];
export type TakenAccount = S["TakenSocialAccount"];

export const threadStatuses: readonly ThreadStatus[] = ["open", "done"];

/** Instagram's limit, which the API applies to every reply. */
export const MAX_REPLY = 1000;

// ---- Accounts ----

/**
 * The connected accounts Meta no longer accepts Writ's access to (decision
 * 0029): replies and posts through them fail until an owner or admin
 * connects them again. Disconnected accounts never need it.
 */
export function needingReconnect<
  A extends Pick<SocialAccount, "status" | "needs_reconnect_since">,
>(accounts: readonly A[]): A[] {
  return accounts.filter(
    (a) => a.status === "connected" && a.needs_reconnect_since != null,
  );
}

/**
 * The account a conversation is on, if it needs connecting again: what the
 * notice beside the reply box names. Empty when it works, is disconnected
 * (the reply box says so), or could not be loaded.
 */
export function threadNeedsReconnect<
  A extends Pick<SocialAccount, "id" | "status" | "needs_reconnect_since">,
>(accounts: readonly A[] | null, accountId: string): A[] {
  return needingReconnect(accounts ?? []).filter((a) => a.id === accountId);
}

// ---- The list ----

export type InboxFilters = {
  status: ThreadStatus;
  /** Unread conversations only. */
  unread: boolean;
  accountId: string | null;
  cursor: string | null;
};

const one = (v: string | string[] | undefined) =>
  typeof v === "string" ? v : undefined;

/** The list's filters from its URL: open by default; anything not a known value or an id is ignored. */
export function filtersFrom(
  params: Record<string, string | string[] | undefined>,
): InboxFilters {
  const status = one(params.status);
  const account = one(params.account);
  const after = one(params.after);
  return {
    status: status === "done" ? "done" : "open",
    unread: one(params.unread) === "1",
    accountId: account && isId(account) ? account : null,
    cursor: after && after.length <= 500 ? after : null,
  };
}

/** The API's query for the filters. The API lists the newest activity first. */
export function listQuery(f: InboxFilters) {
  return {
    limit: 50,
    status: f.status,
    ...(f.unread ? { unread: true } : {}),
    ...(f.accountId ? { account_id: f.accountId } : {}),
    ...(f.cursor ? { cursor: f.cursor } : {}),
  };
}

/** A conversation as a row of the list. */
export type ThreadRow = {
  id: string;
  platform: SocialPlatform;
  /** The Page's or Instagram account's name. */
  accountName: string;
  /** The person's name on Facebook or Instagram; null until Writ has it. */
  participant: string | null;
  /** The tenant's person it is linked to, if any. */
  person: { id: string; name: string | null; deleted: boolean } | null;
  unread: boolean;
  status: ThreadStatus;
  preview: string | null;
  lastMessageAt: string;
};

export function toThreadRow(t: SocialThread): ThreadRow {
  const participant = t.participant_name?.trim() || null;
  return {
    id: t.id,
    platform: t.platform,
    accountName: t.account_name,
    participant,
    person: t.person
      ? {
          id: t.person.id,
          name: personName(t.person),
          deleted: t.person.deleted,
        }
      : null,
    unread: t.unread,
    status: t.status,
    preview: t.preview?.trim() || null,
    lastMessageAt: t.last_message_at,
  };
}

function personName(p: {
  first_name: string;
  last_name: string;
}): string | null {
  return (
    [p.first_name, p.last_name]
      .map((s) => s.trim())
      .filter(Boolean)
      .join(" ") || null
  );
}

/**
 * The number beside Inbox in the sidebar: open conversations that are
 * unread. None (no badge) when there are none, or the count could not be
 * read.
 */
export function unreadBadge(
  count: number | null | undefined,
): number | undefined {
  return count && count > 0 ? count : undefined;
}

// ---- Replying ----

/**
 * Whether Meta still allows a reply, from the conversation's `reply_until`
 * (24 hours after the person's last message):
 *   never    the person has never written, so there is nothing to answer
 *   open     replies are allowed until `until`
 *   closing  allowed, but for less than CLOSING_MS more
 *   closed   too late: Meta refuses replies now
 */
export type ReplyWindow =
  | { state: "never" }
  | { state: "open" | "closing"; until: Date; msLeft: number }
  | { state: "closed"; until: Date };

/** Under this long left, the page warns that the window is about to close. */
export const CLOSING_MS = 2 * 60 * 60 * 1000;

export function replyWindow(replyUntil: string | null, now: Date): ReplyWindow {
  if (!replyUntil) return { state: "never" };
  const until = new Date(replyUntil);
  if (Number.isNaN(until.getTime())) return { state: "never" };
  const msLeft = until.getTime() - now.getTime();
  if (msLeft <= 0) return { state: "closed", until };
  return { state: msLeft < CLOSING_MS ? "closing" : "open", until, msLeft };
}

/** Whether the reply box should take a reply. */
export function canReplyNow(w: ReplyWindow): boolean {
  return w.state === "open" || w.state === "closing";
}

/** Hours and minutes left, rounded down, for "You can reply for 3 h 20 min more". */
export function timeLeft(msLeft: number): { hours: number; minutes: number } {
  const minutes = Math.max(0, Math.floor(msLeft / 60_000));
  return { hours: Math.floor(minutes / 60), minutes: minutes % 60 };
}

// ---- Messages ----

/** The API gives the newest first; a conversation reads oldest first. */
export function inReadingOrder(
  newestFirst: readonly SocialMessage[],
): SocialMessage[] {
  return [...newestFirst].reverse();
}

/** Whether any reply is still on its way, so the page should look again soon. */
export function anyInFlight(
  messages: readonly Pick<SocialMessage, "status">[],
): boolean {
  return messages.some((m) => m.status === "queued" || m.status === "sending");
}

// ---- Connecting with Meta ----

/**
 * How this web app connects accounts:
 *   meta      Facebook Login, with the app id in META_APP_ID
 *   stand-in  no Meta: the API's stand-in accepts any code (SOCIAL_DIR on
 *             the API), so the web app makes one up. META_STAND_IN=true,
 *             and never in production.
 *   off       neither is set up: the page says so, with no button
 */
export type MetaConnect =
  { mode: "meta"; appId: string } | { mode: "stand-in" } | { mode: "off" };

type Env = Record<string, string | undefined>;

export function readMetaConnect(env: Env): MetaConnect {
  const appId = env.META_APP_ID?.trim() ?? "";
  if (/^\d{5,20}$/.test(appId)) return { mode: "meta", appId };
  if (
    env.META_STAND_IN === "true" &&
    env.ENVIRONMENT !== "production" &&
    env.VERCEL_ENV !== "production"
  )
    return { mode: "stand-in" };
  return { mode: "off" };
}

/**
 * What Writ asks Meta for: the Pages the person chooses, subscribing them
 * to Writ's webhook, sending and receiving their messages, the Instagram
 * accounts linked to them, and publishing approved posts, with pictures,
 * on the Pages and the Instagram accounts. These are exactly what the API's
 * Graph API client needs (decisions 0029 and 0034; social.Permissions in
 * api/internal/social/graph.go, whose test reads this list), and App
 * Review must grant each one.
 */
export const META_SCOPES = [
  "pages_show_list",
  "pages_manage_metadata",
  "pages_messaging",
  "pages_read_engagement",
  "pages_manage_posts",
  "instagram_basic",
  "instagram_content_publish",
  "instagram_manage_messages",
  "business_management",
] as const;

/** Where Meta sends the person back: this site's page for finishing, in their language. */
export function redirectUriFor(appUrl: URL, locale: string): string {
  return new URL(`/${locale}/app/inbox/connect`, appUrl).toString();
}

/** Facebook Login's dialog, which returns a code to `redirectUri`. */
export function metaLoginUrl(
  appId: string,
  redirectUri: string,
  state: string,
): string {
  const url = new URL("https://www.facebook.com/dialog/oauth");
  url.searchParams.set("client_id", appId);
  url.searchParams.set("redirect_uri", redirectUri);
  url.searchParams.set("state", state);
  url.searchParams.set("response_type", "code");
  url.searchParams.set("scope", META_SCOPES.join(","));
  return url.toString();
}

/**
 * The stand-in's way back: straight to the finishing page with a made-up
 * code, as Meta would send it.
 */
export function standInReturnUrl(
  redirectUri: string,
  state: string,
  code: string,
): string {
  const url = new URL(redirectUri);
  url.searchParams.set("code", code);
  url.searchParams.set("state", state);
  return url.toString();
}

/** The cookie that ties Meta's answer to the sign-in this browser started, for this workspace. */
export const META_STATE_COOKIE = "writ-meta-state";
/** Ten minutes to finish signing in with Meta. */
export const META_STATE_MAX_AGE = 10 * 60;

export function stateCookieValue(state: string, tenantId: string): string {
  return `${state}.${tenantId}`;
}

/**
 * Whether Meta's answer belongs to the sign-in this browser started, for
 * this workspace. A different state is someone else's sign-in (or a
 * forged link); a different workspace means the user switched while away.
 */
export function checkState(
  cookie: string | undefined,
  state: string,
  tenantId: string,
): "ok" | "mismatch" | "other_workspace" {
  if (!cookie || !state) return "mismatch";
  const dot = cookie.indexOf(".");
  if (dot < 1) return "mismatch";
  const [want, tenant] = [cookie.slice(0, dot), cookie.slice(dot + 1)];
  if (!constantTimeEqual(want, state)) return "mismatch";
  return tenant === tenantId ? "ok" : "other_workspace";
}

function constantTimeEqual(a: string, b: string): boolean {
  if (a.length !== b.length) return false;
  let diff = 0;
  for (let i = 0; i < a.length; i++) diff |= a.charCodeAt(i) ^ b.charCodeAt(i);
  return diff === 0;
}

/** What Meta put in the address when it sent the person back. */
export type MetaReturn =
  | { kind: "code"; code: string; state: string }
  | { kind: "cancelled" }
  | { kind: "invalid" };

export function readMetaReturn(
  params: Record<string, string | string[] | undefined>,
): MetaReturn {
  const code = one(params.code);
  const state = one(params.state);
  // Meta sends error=access_denied when the person says no.
  if (one(params.error)) return { kind: "cancelled" };
  if (!code || !state || code.length > 2000 || state.length > 200)
    return { kind: "invalid" };
  return { kind: "code", code, state };
}
