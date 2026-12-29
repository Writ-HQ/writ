import { tokenFromHash } from "./team";

// The invitation a visitor opened waits in this tab's storage while they
// sign in or create an account. In the browser only.

const STORAGE_KEY = "writ-invitation";

type Store = Pick<Storage, "getItem" | "setItem" | "removeItem">;

/** Keeps the token; not where storage is refused (private mode). */
export function keepInvitation(token: string, store: () => Store = () => sessionStorage): void {
  try {
    store().setItem(STORAGE_KEY, token);
  } catch {
    // Not kept.
  }
}

/** The token of the invitation opened in this tab, or null. */
export function keptInvitation(store: () => Store = () => sessionStorage): string | null {
  try {
    return tokenFromHash(store().getItem(STORAGE_KEY) ?? "");
  } catch {
    return null;
  }
}

export function forgetInvitation(store: () => Store = () => sessionStorage): void {
  try {
    store().removeItem(STORAGE_KEY);
  } catch {
    // Nothing kept.
  }
}

/** The token this page load took from a fragment, in case storage is refused. */
let taken: string | null = null;

/**
 * Reads the token from the link's fragment (then removes it from the
 * address bar) or from this tab's storage. Reading again gives the same.
 */
export function takeInvitation(): string | null {
  const fromHash = tokenFromHash(window.location.hash);
  if (fromHash) {
    taken = fromHash;
    // Where storage is refused, the token still works for this page.
    keepInvitation(fromHash);
    history.replaceState(null, "", window.location.pathname + window.location.search);
    return fromHash;
  }
  return taken ?? keptInvitation();
}

export function forgetTaken(): void {
  taken = null;
  forgetInvitation();
}
