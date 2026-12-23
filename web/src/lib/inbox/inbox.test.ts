import { describe, expect, it } from "vitest";

import {
  threadName,
  anyCommentInFlight,
  anyInFlight,
  canReplyNow,
  commentActions,
  commentsInReadingOrder,
  checkState,
  CLOSING_MS,
  filtersFrom,
  historyNote,
  inReadingOrder,
  listQuery,
  META_SCOPES,
  connectWhatOf,
  instagramOffered,
  scopesFor,
  metaLoginUrl,
  needingReconnect,
  readMetaConnect,
  readMetaReturn,
  redirectUriFor,
  replyWindow,
  safePostUrl,
  standInReturnUrl,
  stateCookieValue,
  threadNeedsReconnect,
  timeLeft,
  toThreadRow,
  unreadBadge,
  type SocialComment,
  type SocialMessage,
  type SocialThread,
} from "./inbox";

const A1 = "11111111-1111-4111-8111-111111111111";
const A2 = "33333333-3333-4333-8333-333333333333";
const T1 = "22222222-2222-4222-8222-222222222222";
const NOW = new Date("2026-12-03T15:00:00Z");
const hours = (h: number) =>
  new Date(NOW.getTime() + h * 3_600_000).toISOString();

describe("the list's filters", () => {
  it("shows open conversations by default", () => {
    const f = filtersFrom({});
    expect(f).toEqual({
      kind: "all",
      status: "open",
      unread: false,
      accountId: null,
      cursor: null,
    });
    expect(listQuery(f)).toEqual({ limit: 15, status: "open" });
  });

  it("reads done, an account and the cursor, and ignores anything else", () => {
    expect(
      listQuery(filtersFrom({ status: "done", account: A1, after: "c2" })),
    ).toEqual({ limit: 15, status: "done", account_id: A1, cursor: "c2" });
    expect(listQuery(filtersFrom({ unread: "1" }))).toEqual({
      limit: 15,
      status: "open",
      unread: true,
    });
    expect(
      filtersFrom({
        status: "nonsense",
        unread: "yes",
        account: "not-an-id",
        after: ["a", "b"],
      }),
    ).toEqual({ kind: "all", status: "open", unread: false, accountId: null, cursor: null });
    expect(filtersFrom({ after: "x".repeat(501) }).cursor).toBeNull();
  });

  it("shows messages or comments only, when asked", () => {
    expect(listQuery(filtersFrom({ kind: "comments" }))).toEqual({ limit: 15, status: "open", kind: "comments" });
    expect(listQuery(filtersFrom({ kind: "messages", unread: "1" }))).toEqual({
      limit: 15,
      status: "open",
      kind: "messages",
      unread: true,
    });
    expect(filtersFrom({ kind: "posts" }).kind).toBe("all");
    expect(filtersFrom({ kind: ["comments", "messages"] }).kind).toBe("all");
  });
});

const thread: SocialThread = {
  id: T1,
  account_id: A1,
  account_name: "Riverside Office",
  platform: "facebook",
  kind: "messages",
  post_id: null,
  post_url: null,
  participant_name: "  Sam Example ",
  person: null,
  status: "open",
  unread: true,
  preview: "Hello, a question about my passport",
  last_message_at: hours(-1),
  reply_until: hours(23),
  created_at: hours(-2),
  updated_at: hours(-1),
};

describe("a conversation as a row", () => {
  it("names the account and the person, and says it is not linked", () => {
    const row = toThreadRow(thread);
    expect(row).toMatchObject({
      accountName: "Riverside Office",
      participant: "Sam Example",
      person: null,
      unread: true,
      platform: "facebook",
    });
  });

  it("leaves out what the page does not know", () => {
    const row = toThreadRow({
      ...thread,
      participant_name: null,
      preview: "  ",
    });
    expect(row.participant).toBeNull();
    expect(row.preview).toBeNull();
  });

  it("shows the linked person, and one whose record was deleted", () => {
    expect(
      toThreadRow({
        ...thread,
        person: {
          id: A2,
          first_name: "Avery",
          last_name: "Example",
          deleted: false,
        },
      }).person,
    ).toEqual({ id: A2, name: "Avery Example", deleted: false });
    expect(
      toThreadRow({
        ...thread,
        person: { id: A2, first_name: "", last_name: "", deleted: true },
      }).person,
    ).toEqual({ id: A2, name: null, deleted: true });
  });
});

describe("Meta's 24-hour reply window", () => {
  it("is open with time to spare", () => {
    const w = replyWindow(hours(23), NOW);
    expect(w.state).toBe("open");
    expect(canReplyNow(w)).toBe(true);
  });

  it("warns when it is about to close", () => {
    const w = replyWindow(
      new Date(NOW.getTime() + CLOSING_MS - 60_000).toISOString(),
      NOW,
    );
    expect(w.state).toBe("closing");
    expect(canReplyNow(w)).toBe(true);
  });

  it("is closed once the time has passed, and exactly at it", () => {
    expect(replyWindow(hours(-0.5), NOW).state).toBe("closed");
    expect(replyWindow(NOW.toISOString(), NOW).state).toBe("closed");
    expect(canReplyNow(replyWindow(hours(-30), NOW))).toBe(false);
  });

  it("has nothing to answer when the person never wrote", () => {
    expect(replyWindow(null, NOW)).toEqual({ state: "never" });
    expect(replyWindow("not a date", NOW)).toEqual({ state: "never" });
    expect(canReplyNow(replyWindow(null, NOW))).toBe(false);
  });

  it("says the time left in hours and minutes, rounded down", () => {
    expect(timeLeft(3 * 3_600_000 + 20 * 60_000 + 59_000)).toEqual({
      hours: 3,
      minutes: 20,
    });
    expect(timeLeft(-5)).toEqual({ hours: 0, minutes: 0 });
  });
});

describe("messages", () => {
  const m = (id: string, status: SocialMessage["status"]): SocialMessage => ({
    id,
    thread_id: T1,
    direction: status === "received" ? "in" : "out",
    text: null,
    attachments: [],
    status,
    failure: null,
    sent_by: null,
    auto_reply: null,
    occurred_at: hours(0),
    created_at: hours(0),
  });

  it("reads oldest first, without changing what the API gave", () => {
    const newestFirst = [
      m("3", "sent"),
      m("2", "received"),
      m("1", "received"),
    ];
    expect(inReadingOrder(newestFirst).map((x) => x.id)).toEqual([
      "1",
      "2",
      "3",
    ]);
    expect(newestFirst[0]!.id).toBe("3");
  });

  it("looks again while a reply is on its way", () => {
    expect(anyInFlight([m("1", "received"), m("2", "queued")])).toBe(true);
    expect(anyInFlight([m("1", "sending")])).toBe(true);
    expect(anyInFlight([m("1", "sent"), m("2", "failed")])).toBe(false);
  });
});

describe("connecting with Meta", () => {
  it("uses Facebook Login when an app id is set", () => {
    expect(readMetaConnect({ META_APP_ID: " 1234567890 " })).toEqual({
      mode: "meta",
      appId: "1234567890",
    });
  });

  it("uses the stand-in only when asked, and never in production", () => {
    expect(readMetaConnect({ META_STAND_IN: "true" })).toEqual({
      mode: "stand-in",
    });
    expect(
      readMetaConnect({ META_STAND_IN: "true", ENVIRONMENT: "production" }),
    ).toEqual({ mode: "off" });
    expect(
      readMetaConnect({ META_STAND_IN: "true", VERCEL_ENV: "production" }),
    ).toEqual({ mode: "off" });
  });

  it("is off with nothing set, or an app id that is not one", () => {
    expect(readMetaConnect({})).toEqual({ mode: "off" });
    expect(readMetaConnect({ META_APP_ID: "your-app-id" })).toEqual({
      mode: "off",
    });
  });

  it("sends Meta back to the finishing page in the reader's language", () => {
    expect(redirectUriFor(new URL("https://app.example.ca"), "fr")).toBe(
      "https://app.example.ca/fr/app/inbox/connect",
    );
  });

  it("builds Facebook Login's address with the code flow, the state and the scopes", () => {
    const url = new URL(
      metaLoginUrl(
        "1234567890",
        "https://app.example.ca/en/app/inbox/connect",
        "s1",
        "facebook_instagram",
      ),
    );
    expect(url.origin + url.pathname).toBe(
      "https://www.facebook.com/dialog/oauth",
    );
    expect(url.searchParams.get("client_id")).toBe("1234567890");
    expect(url.searchParams.get("redirect_uri")).toBe(
      "https://app.example.ca/en/app/inbox/connect",
    );
    expect(url.searchParams.get("state")).toBe("s1");
    expect(url.searchParams.get("response_type")).toBe("code");
    expect(url.searchParams.get("scope")).toContain("pages_messaging");
    expect(url.searchParams.get("scope")).toContain(
      "instagram_manage_messages",
    );
  });

  it("asks for exactly the permissions the API's Graph API client needs (decisions 0029, 0034 and 0035)", () => {
    expect([...META_SCOPES].sort()).toEqual([
      "business_management",
      "instagram_basic",
      "instagram_content_publish",
      "instagram_manage_comments",
      "instagram_manage_messages",
      "pages_manage_engagement",
      "pages_manage_metadata",
      "pages_manage_posts",
      "pages_messaging",
      "pages_read_engagement",
      "pages_read_user_content",
      "pages_show_list",
    ]);
  });

  it("asks for no Instagram permission when only a Facebook Page is connected (decision 0099)", () => {
    const url = new URL(metaLoginUrl("1234567890", "https://app.example.ca/en/app/inbox/connect", "s1", "facebook"));
    const asked = url.searchParams.get("scope")!.split(",");
    expect(asked.filter((s) => s.startsWith("instagram_"))).toEqual([]);
    expect(asked).toEqual(META_SCOPES.filter((s) => !s.startsWith("instagram_")));
    expect(scopesFor("facebook_instagram")).toEqual([...META_SCOPES]);
  });

  it("remembers what the sign-in was started for", () => {
    expect(connectWhatOf(stateCookieValue("s1", A1, "facebook"))).toBe("facebook");
    expect(connectWhatOf(stateCookieValue("s1", A1, "facebook_instagram"))).toBe("facebook_instagram");
    expect(connectWhatOf(undefined)).toBe("facebook");
    expect(connectWhatOf(`s1.${A1}`)).toBe("facebook");
  });

  it("offers Instagram unless META_INSTAGRAM is false", () => {
    expect(instagramOffered({})).toBe(true);
    expect(instagramOffered({ META_INSTAGRAM: "true" })).toBe(true);
    expect(instagramOffered({ META_INSTAGRAM: "false" })).toBe(false);
  });

  it("comes straight back with a made-up code for the stand-in", () => {
    const url = new URL(
      standInReturnUrl(
        "http://localhost:3000/en/app/inbox/connect",
        "s1",
        "standin-abc",
      ),
    );
    expect(url.pathname).toBe("/en/app/inbox/connect");
    expect(url.searchParams.get("code")).toBe("standin-abc");
    expect(url.searchParams.get("state")).toBe("s1");
  });

  it("accepts Meta's answer only for the sign-in this browser started, in this workspace", () => {
    const cookie = stateCookieValue("s1", A1, "facebook");
    expect(checkState(cookie, "s1", A1)).toBe("ok");
    expect(checkState(cookie, "s2", A1)).toBe("mismatch");
    expect(checkState(cookie, "s1", A2)).toBe("other_workspace");
    expect(checkState(undefined, "s1", A1)).toBe("mismatch");
    expect(checkState(".x", "", A1)).toBe("mismatch");
  });

  it("reads what Meta put in the address", () => {
    expect(readMetaReturn({ code: "c1", state: "s1" })).toEqual({
      kind: "code",
      code: "c1",
      state: "s1",
    });
    expect(readMetaReturn({ error: "access_denied", state: "s1" })).toEqual({
      kind: "cancelled",
    });
    expect(readMetaReturn({ code: "c1" })).toEqual({ kind: "invalid" });
    expect(readMetaReturn({ code: ["c1", "c2"], state: "s1" })).toEqual({
      kind: "invalid",
    });
  });
});

describe("the unread badge", () => {
  it("shows a count only when there is one", () => {
    expect(unreadBadge(3)).toBe(3);
    expect(unreadBadge(0)).toBeUndefined();
    expect(unreadBadge(null)).toBeUndefined();
    expect(unreadBadge(undefined)).toBeUndefined();
  });
});

describe("historyNote", () => {
  const base = {
    status: "connected" as const,
    history_import: null,
    history_conversations: 0,
    history_messages: 0,
  };
  it("says nothing when no import was asked for", () => {
    expect(historyNote(base, true)).toBeNull();
  });
  it("says the import is running while the Page is connected", () => {
    expect(historyNote({ ...base, history_import: "pending" }, false)).toEqual({ key: "pending" });
    expect(
      historyNote({ ...base, status: "disconnected", history_import: "pending" }, true),
    ).toBeNull();
  });
  it("gives the counts when done, connected or not", () => {
    const done = {
      ...base,
      history_import: "done" as const,
      history_conversations: 3,
      history_messages: 7,
    };
    expect(historyNote(done, true)).toEqual({ key: "done", conversations: 3, messages: 7 });
    expect(historyNote({ ...done, status: "disconnected" }, false)).toEqual({
      key: "done",
      conversations: 3,
      messages: 7,
    });
  });
  it("tells owners and admins they can try again, and staff to ask", () => {
    const failed = { ...base, history_import: "failed" as const };
    expect(historyNote(failed, true)).toEqual({ key: "failed" });
    expect(historyNote(failed, false)).toEqual({ key: "failedStaff" });
    expect(historyNote({ ...failed, status: "disconnected" }, true)).toBeNull();
  });
  it("says why a Page another workspace had was skipped", () => {
    expect(historyNote({ ...base, history_import: "skipped" }, false)).toEqual({
      key: "skipped",
    });
  });
});

describe("needingReconnect", () => {
  const account = (
    status: "connected" | "disconnected",
    since: string | null,
  ) => ({ status, needs_reconnect_since: since });
  it("keeps connected accounts Meta refused, and nothing else", () => {
    const refused = account("connected", hours(-2));
    expect(
      needingReconnect([
        account("connected", null),
        refused,
        account("disconnected", null),
      ]),
    ).toEqual([refused]);
  });
  it("ignores a disconnected account even if marked", () => {
    expect(needingReconnect([account("disconnected", hours(-1))])).toEqual([]);
  });
});

describe("threadNeedsReconnect", () => {
  const account = (
    id: string,
    status: "connected" | "disconnected",
    since: string | null,
  ) => ({ id, status, needs_reconnect_since: since });
  it("names the conversation's account when Meta refused it", () => {
    const refused = account(A1, "connected", hours(-2));
    expect(
      threadNeedsReconnect([refused, account(A2, "connected", null)], A1),
    ).toEqual([refused]);
  });
  it("says nothing when another account needs it, or this one works", () => {
    const accounts = [
      account(A1, "connected", null),
      account(A2, "connected", hours(-1)),
    ];
    expect(threadNeedsReconnect(accounts, A1)).toEqual([]);
  });
  it("says nothing for a disconnected account, or when accounts could not be loaded", () => {
    expect(
      threadNeedsReconnect([account(A1, "disconnected", hours(-1))], A1),
    ).toEqual([]);
    expect(threadNeedsReconnect(null, A1)).toEqual([]);
  });
});

describe("comment threads", () => {
  const comments: SocialThread = {
    ...thread,
    kind: "comments",
    post_id: "101000000000001_555000000000001",
    post_url: "https://www.facebook.com/101000000000001/posts/555000000000001",
    reply_until: null,
  };

  it("are rows that say so, with the post to open", () => {
    const row = toThreadRow(comments);
    expect(row.kind).toBe("comments");
    expect(row.postUrl).toBe("https://www.facebook.com/101000000000001/posts/555000000000001");
    expect(toThreadRow(thread)).toMatchObject({ kind: "messages", postUrl: null });
  });

  it("link only to Facebook or Instagram over https", () => {
    expect(safePostUrl("https://facebook.com/x")).toBe("https://facebook.com/x");
    expect(safePostUrl("https://www.instagram.com/p/abc/")).toBe("https://www.instagram.com/p/abc/");
    for (const bad of [
      null,
      "",
      "javascript:alert(1)",
      "http://www.facebook.com/x",
      "https://facebook.com.example.org/x",
      "https://evilfacebook.com/x",
      "not a url",
    ]) {
      expect(safePostUrl(bad)).toBeNull();
    }
  });
});

const comment: SocialComment = {
  id: T1,
  thread_id: A1,
  direction: "in",
  text: "Is the office open on Boxing Day?",
  reply_to: null,
  status: "received",
  failure: null,
  sent_by: null,
  hidden: false,
  edited_at: null,
  removed_at: null,
  moderation: null,
  moderation_failure: null,
  occurred_at: hours(-2),
  created_at: hours(-2),
};

describe("what can be done with a comment", () => {
  const staff = { canReply: true, canDelete: false, disconnected: false };
  const admin = { canReply: true, canDelete: true, disconnected: false };

  it("lets staff reply in public and hide; owners and admins also delete", () => {
    expect(commentActions(comment, "facebook", staff)).toEqual({ reply: true, hide: true, unhide: false, delete: false });
    expect(commentActions(comment, "facebook", admin)).toEqual({ reply: true, hide: true, unhide: false, delete: true });
  });

  it("shows a hidden comment again; Instagram refuses replies to it", () => {
    const hidden = { ...comment, hidden: true };
    expect(commentActions(hidden, "facebook", staff)).toMatchObject({ reply: true, hide: false, unhide: true });
    expect(commentActions(hidden, "instagram", staff)).toMatchObject({ reply: false, unhide: true });
  });

  it("does nothing to the Page's own replies, removed comments, or through a disconnected account", () => {
    const none = { reply: false, hide: false, unhide: false, delete: false };
    expect(commentActions({ ...comment, direction: "out" }, "facebook", admin)).toEqual(none);
    const removed: SocialComment = { ...comment, removed_at: hours(-1), text: null };
    expect(commentActions(removed, "facebook", admin)).toEqual(none);
    expect(commentActions(comment, "facebook", { ...admin, disconnected: true })).toEqual(none);
    expect(commentActions(comment, "facebook", { canReply: false, canDelete: false, disconnected: false })).toEqual(none);
  });

  it("waits while a change is on its way, but still allows a reply", () => {
    expect(commentActions({ ...comment, moderation: "hide" }, "facebook", admin)).toEqual({
      reply: true,
      hide: false,
      unhide: false,
      delete: false,
    });
  });

  it("reads oldest first, and looks again while a reply or change is on its way", () => {
    const later = { ...comment, id: A2, occurred_at: hours(-1) };
    expect(commentsInReadingOrder([later, comment]).map((c) => c.id)).toEqual([T1, A2]);
    expect(anyCommentInFlight([comment])).toBe(false);
    const queued: SocialComment = { ...later, direction: "out", status: "queued" };
    expect(anyCommentInFlight([comment, queued])).toBe(true);
    expect(anyCommentInFlight([{ ...comment, moderation: "delete" }])).toBe(true);
  });
});

describe("threadName", () => {
  const person = { id: "0192f0c4-a1b2-7c3d-8e4f-5a6b7c8d9e0f", name: "Alex Moreau", deleted: false };
  it("prefers the name Facebook or Instagram gives", () => {
    expect(threadName({ participant: "Alex M.", person })).toBe("Alex M.");
  });
  it("falls back to the linked person's name", () => {
    expect(threadName({ participant: null, person })).toBe("Alex Moreau");
  });
  it("does not use a deleted or nameless person", () => {
    expect(threadName({ participant: null, person: { ...person, deleted: true } })).toBeNull();
    expect(threadName({ participant: null, person: { ...person, name: null } })).toBeNull();
    expect(threadName({ participant: null, person: null })).toBeNull();
  });
});
