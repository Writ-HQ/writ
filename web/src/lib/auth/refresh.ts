import type { Session } from "./session";

// Keeping the access token fresh. Access tokens live an hour (decision
// 0004); this refreshes them a few minutes before they expire, in proxy.ts,
// which is the only place that can both use the new token for the current
// request and write it back to the cookie.
//
// Zitadel returns a new refresh token on every refresh, and its docs do not
// say whether the old one stops working. Two requests refreshing at once
// could therefore race, and the loser would hold a dead refresh token. So
// refreshes of the same token are shared, and a failed refresh never ends
// a session whose access token still works: the winner's cookie replaces
// it on the next request.

/** Refresh when the access token has less than this left. */
export const REFRESH_BEFORE_SECONDS = 5 * 60;

/**
 * A token closer to expiry than this is not sent: it could expire on the
 * way, and the API allows only 30 seconds of clock difference.
 */
export const MIN_USABLE_SECONDS = 30;

/** How long a refresh's result is reused for requests that still carry the old refresh token. */
export const SHARE_RESULT_SECONDS = 60;

export type TokenSet = {
  accessToken: string;
  accessTokenExpiresAt: number;
  /** A new refresh token, if the provider issued one. */
  refreshToken?: string;
};

/** The provider refused the refresh token (OAuth `invalid_grant`): it is expired, revoked or already used. */
export class RefreshRejectedError extends Error {
  constructor(message = "refresh token rejected") {
    super(message);
    this.name = "RefreshRejectedError";
  }
}

/**
 * Exchanges a session's refresh token for new tokens. Throws
 * RefreshRejectedError when the provider refuses the token; any other
 * error means the provider could not be reached or failed.
 */
export type Refresher = (session: Session) => Promise<TokenSet>;

export type Freshness =
  /** Nothing to do. */
  | { status: "current"; session: Session }
  /** New tokens: write the session back to the cookie. */
  | { status: "refreshed"; session: Session }
  /** Refresh was due but failed; the current token still works for now. */
  | { status: "kept"; session: Session }
  /** The session is over: sign in again. */
  | { status: "ended" }
  /** The token has expired and the provider cannot be reached. Not signed out: try again later. */
  | { status: "unavailable" };

export function isUsable(session: Session, now: number): boolean {
  return session.accessTokenExpiresAt - now > MIN_USABLE_SECONDS;
}

export function needsRefresh(session: Session, now: number): boolean {
  return session.accessTokenExpiresAt - now <= REFRESH_BEFORE_SECONDS;
}

export async function ensureFresh(session: Session, now: number, refresh: Refresher): Promise<Freshness> {
  if (!needsRefresh(session, now)) return { status: "current", session };

  const usable = isUsable(session, now);
  if (!session.refreshToken) return usable ? { status: "kept", session } : { status: "ended" };

  try {
    const tokens = await shared(session.refreshToken, now, () => refresh(session));
    return {
      status: "refreshed",
      session: {
        ...session,
        accessToken: tokens.accessToken,
        accessTokenExpiresAt: tokens.accessTokenExpiresAt,
        refreshToken: tokens.refreshToken ?? session.refreshToken,
      },
    };
  } catch (error) {
    if (usable) return { status: "kept", session };
    return error instanceof RefreshRejectedError ? { status: "ended" } : { status: "unavailable" };
  }
}

// Refreshes in progress, and recent results, by the refresh token they
// used. Per server instance: across instances the rule above (a usable
// token is kept) is what prevents a sign-out.
const refreshes = new Map<string, { result: Promise<TokenSet>; until: number }>();

function shared(refreshToken: string, now: number, run: () => Promise<TokenSet>): Promise<TokenSet> {
  for (const [key, entry] of refreshes) if (entry.until <= now) refreshes.delete(key);

  const existing = refreshes.get(refreshToken);
  if (existing) return existing.result;

  const result = run();
  refreshes.set(refreshToken, { result, until: now + SHARE_RESULT_SECONDS });
  // A failure is not shared with later requests: they may try again.
  result.catch(() => refreshes.delete(refreshToken));
  return result;
}

/** For tests: forget shared refreshes. */
export function resetSharedRefreshes(): void {
  refreshes.clear();
}
