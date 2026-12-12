import { isAvatarChoice, packOf, PEOPLE } from "./avatars";

// The account shown in the dashboard's sidebar and greeting: the signed-in
// user's own, from GET /v1/me, or a fictional one in the public preview.

export type Account = {
  /** May be empty: the provider may not have supplied a name. */
  name: string;
  email: string;
  initials: string;
  /** An illustrated face (@winkfold/avatars) and its background. */
  face: Face;
  /** The face the person chose, or null for the one picked from their id. */
  chosen: string | null;
};

/** tint is a pale background for the profiles pack; other packs bring their own. */
export type Face = { avatar: string; tint?: string };

// Pale backgrounds that suit the app's black and white. The default face is
// one of the people in the profiles pack (its cat and dog left out).
const AVATARS = [...PEOPLE].sort(); // Sorted, as before: nobody's default face changes.
const TINTS = ["#bcd7ec", "#e7e0a9", "#c9e3dc", "#e6d3c3", "#d8d3ea", "#d3e4c4"];

/**
 * The face for a user, picked from their id so it stays the same on every
 * page and device, and when they change their name.
 */
export function faceFor(seed: string): Face {
  // FNV-1a, 32 bits.
  let h = 0x811c9dc5;
  for (let i = 0; i < seed.length; i++) h = Math.imul(h ^ seed.charCodeAt(i), 0x01000193) >>> 0;
  return { avatar: AVATARS[h % AVATARS.length]!, tint: TINTS[Math.floor(h / AVATARS.length) % TINTS.length]! };
}

/**
 * The face to show: the one the person chose (decision 0073), if the web
 * app knows it, else the one picked from their id. A chosen person keeps
 * the tint picked from their id.
 */
export function faceOf(id: string, chosen: string | null | undefined): Face {
  const picked = faceFor(id);
  if (!isAvatarChoice(chosen)) return picked;
  return packOf(chosen) === "profiles" ? { avatar: chosen, tint: picked.tint } : { avatar: chosen };
}

/** From the API's CurrentUser. Name and email may be missing. */
export function accountFrom(user: { id: string; display_name: string; email: string | null; avatar?: string | null }): Account {
  const name = user.display_name.trim();
  const email = user.email ?? "";
  const chosen = isAvatarChoice(user.avatar) ? user.avatar : null;
  return { name, email, initials: initialsOf(name || email), face: faceOf(user.id, chosen), chosen };
}

/** The first name, for the greeting; empty when there is no name. */
export function firstName(account: Account): string {
  return account.name.split(/\s+/)[0] ?? "";
}

function initialsOf(text: string): string {
  const words = text
    .replace(/@.*/, "")
    .split(/[\s._-]+/)
    .filter(Boolean);
  const letters = words.length > 1 ? [words[0]!, words[words.length - 1]!] : words.slice(0, 1);
  return letters.map((w) => [...w][0]!.toLocaleUpperCase()).join("") || "?";
}
