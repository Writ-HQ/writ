import { beforeEach, describe, expect, it, vi } from "vitest";

import {
  ensureFresh,
  MIN_USABLE_SECONDS,
  REFRESH_BEFORE_SECONDS,
  RefreshRejectedError,
  resetSharedRefreshes,
  SHARE_RESULT_SECONDS,
  type Refresher,
  type TokenSet,
} from "./refresh";
import type { Session } from "./session";

const NOW = 1_800_000_000;

// Fictional values only.
const sessionExpiringIn = (seconds: number, refreshToken: string | null = "rt-1"): Session => ({
  sub: "user-123",
  accessToken: "at-1",
  accessTokenExpiresAt: NOW + seconds,
  signedInAt: NOW - 600,
  ...(refreshToken ? { refreshToken } : {}),
});

const newTokens: TokenSet = { accessToken: "at-2", accessTokenExpiresAt: NOW + 3600, refreshToken: "rt-2" };

beforeEach(() => resetSharedRefreshes());

describe("ensureFresh", () => {
  it("does nothing while the token has more than REFRESH_BEFORE_SECONDS left", async () => {
    const refresh = vi.fn<Refresher>();
    const session = sessionExpiringIn(REFRESH_BEFORE_SECONDS + 1);
    expect(await ensureFresh(session, NOW, refresh)).toEqual({ status: "current", session });
    expect(refresh).not.toHaveBeenCalled();
  });

  it("refreshes when the token is about to expire, keeping the sign-in time", async () => {
    const refresh = vi.fn<Refresher>().mockResolvedValue(newTokens);
    const session = sessionExpiringIn(REFRESH_BEFORE_SECONDS);
    const result = await ensureFresh(session, NOW, refresh);
    expect(result).toEqual({
      status: "refreshed",
      session: { ...session, accessToken: "at-2", accessTokenExpiresAt: NOW + 3600, refreshToken: "rt-2" },
    });
    expect(refresh).toHaveBeenCalledWith(session);
  });

  it("keeps the old refresh token when the provider issues no new one", async () => {
    const refresh = vi.fn<Refresher>().mockResolvedValue({ accessToken: "at-2", accessTokenExpiresAt: NOW + 3600 });
    const result = await ensureFresh(sessionExpiringIn(-10), NOW, refresh);
    expect(result.status).toBe("refreshed");
    if (result.status === "refreshed") expect(result.session.refreshToken).toBe("rt-1");
  });

  it("refreshes an expired token", async () => {
    const refresh = vi.fn<Refresher>().mockResolvedValue(newTokens);
    expect((await ensureFresh(sessionExpiringIn(-120), NOW, refresh)).status).toBe("refreshed");
  });

  describe("when the provider refuses the refresh token", () => {
    const refresh = () => vi.fn<Refresher>().mockRejectedValue(new RefreshRejectedError());

    it("keeps a session whose token still works (another request may have refreshed it)", async () => {
      const session = sessionExpiringIn(MIN_USABLE_SECONDS + 60);
      expect(await ensureFresh(session, NOW, refresh())).toEqual({ status: "kept", session });
    });

    it("ends the session once the token no longer works", async () => {
      expect(await ensureFresh(sessionExpiringIn(MIN_USABLE_SECONDS), NOW, refresh())).toEqual({ status: "ended" });
      expect(await ensureFresh(sessionExpiringIn(-60), NOW, refresh())).toEqual({ status: "ended" });
    });
  });

  describe("when the provider cannot be reached", () => {
    const refresh = () => vi.fn<Refresher>().mockRejectedValue(new TypeError("fetch failed"));

    it("keeps a session whose token still works", async () => {
      const session = sessionExpiringIn(120);
      expect(await ensureFresh(session, NOW, refresh())).toEqual({ status: "kept", session });
    });

    it("never signs the user out: it says the provider is unavailable", async () => {
      expect(await ensureFresh(sessionExpiringIn(-60), NOW, refresh())).toEqual({ status: "unavailable" });
    });
  });

  describe("without a refresh token", () => {
    it("keeps the session until the token stops working, then ends it", async () => {
      const refresh = vi.fn<Refresher>();
      const usable = sessionExpiringIn(120, null);
      expect(await ensureFresh(usable, NOW, refresh)).toEqual({ status: "kept", session: usable });
      expect(await ensureFresh(sessionExpiringIn(10, null), NOW, refresh)).toEqual({ status: "ended" });
      expect(refresh).not.toHaveBeenCalled();
    });
  });

  describe("concurrent requests", () => {
    it("share one refresh of the same token", async () => {
      let resolve!: (tokens: TokenSet) => void;
      const refresh = vi.fn<Refresher>(() => new Promise((r) => (resolve = r)));
      const session = sessionExpiringIn(60);

      const first = ensureFresh(session, NOW, refresh);
      const second = ensureFresh(session, NOW, refresh);
      resolve(newTokens);

      expect((await first).status).toBe("refreshed");
      expect(await second).toEqual(await first);
      expect(refresh).toHaveBeenCalledTimes(1);
    });

    it("reuse a result for a request that still carries the old token, for SHARE_RESULT_SECONDS", async () => {
      const refresh = vi.fn<Refresher>().mockResolvedValue(newTokens);
      const session = sessionExpiringIn(60);

      await ensureFresh(session, NOW, refresh);
      await ensureFresh(session, NOW + SHARE_RESULT_SECONDS - 1, refresh);
      expect(refresh).toHaveBeenCalledTimes(1);

      await ensureFresh(session, NOW + SHARE_RESULT_SECONDS, refresh);
      expect(refresh).toHaveBeenCalledTimes(2);
    });

    it("do not reuse a failure: the next request tries again", async () => {
      const refresh = vi.fn<Refresher>().mockRejectedValueOnce(new TypeError("fetch failed")).mockResolvedValueOnce(newTokens);
      const session = sessionExpiringIn(-60);

      expect((await ensureFresh(session, NOW, refresh)).status).toBe("unavailable");
      expect((await ensureFresh(session, NOW, refresh)).status).toBe("refreshed");
    });
  });
});
