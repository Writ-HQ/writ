import type { components } from "../api/schema.gen";

type PasswordRules = components["schemas"]["PasswordRules"];

/** One thing the password must have, and whether it has it. */
export type Need = { key: "length" | "uppercase" | "lowercase" | "number" | "symbol"; met: boolean };

/** How strong a password looks: empty, weak, fair, good or strong. */
export type Strength = "empty" | "weak" | "fair" | "good" | "strong";

/** What the bar under a new password shows, and the one thing to do next. */
export type PasswordCheck = {
  needs: Need[];
  strength: Strength;
  /** 0 to 4 filled parts of the bar. */
  score: 0 | 1 | 2 | 3 | 4;
  /**
   * The advice to show: the first missing need, a warning that it is easy
   * to guess, a nudge to make it longer, or nothing once it is strong.
   */
  tip: Need["key"] | "common" | "repeats" | "longer" | null;
};

// Words and runs that people pick first and attackers try first.
const COMMON = ["password", "passw0rd", "motdepasse", "qwerty", "azerty", "letmein", "welcome", "bienvenue", "admin", "writ", "iloveyou", "monkey", "dragon", "123456", "abc123", "111111"];
const RUNS = ["0123456789", "abcdefghijklmnopqrstuvwxyz", "qwertyuiop", "asdfghjkl", "zxcvbnm", "azertyuiop"];

/** Whether the password is or holds a common password, or a run of 4 or more on the keyboard or the alphabet. */
function easyToGuess(pw: string): boolean {
  const low = pw.toLowerCase();
  if (COMMON.some((w) => low.includes(w))) return true;
  for (const run of RUNS) {
    for (let i = 0; i + 4 <= run.length; i++) {
      const part = run.slice(i, i + 4);
      if (low.includes(part) || low.includes([...part].reverse().join(""))) return true;
    }
  }
  return false;
}

/** Whether one character makes up half the password or more, or it is a pattern of up to 6 repeated. */
function repeats(pw: string): boolean {
  const counts = new Map<string, number>();
  for (const c of pw) counts.set(c, (counts.get(c) ?? 0) + 1);
  if (Math.max(...counts.values()) * 2 >= pw.length) return true;
  return /^(.{1,6})\1+$/.test(pw);
}

/**
 * Checks a new password as it is typed, against the account's rules (what
 * Zitadel will refuse) and for how easy it is to guess. Only advice: the
 * rules are applied by Zitadel, never here.
 */
export function checkPassword(pw: string, rules: PasswordRules | undefined): PasswordCheck {
  const min = rules?.min_length ?? 8;
  const needs: Need[] = [
    { key: "length", met: [...pw].length >= min },
    ...(rules?.uppercase ? [{ key: "uppercase" as const, met: /\p{Lu}/u.test(pw) }] : []),
    ...(rules?.lowercase ? [{ key: "lowercase" as const, met: /\p{Ll}/u.test(pw) }] : []),
    ...(rules?.number ? [{ key: "number" as const, met: /\p{N}/u.test(pw) }] : []),
    ...(rules?.symbol ? [{ key: "symbol" as const, met: /[^\p{L}\p{N}\s]/u.test(pw) }] : []),
  ];
  if (pw === "") return { needs, strength: "empty", score: 0, tip: null };

  const missing = needs.find((n) => !n.met);
  if (missing) {
    // Short of the rules: weak, or fair with only one thing left.
    const left = needs.filter((n) => !n.met).length;
    return { needs, strength: left === 1 && needs.length > 2 ? "fair" : "weak", score: left === 1 && needs.length > 2 ? 2 : 1, tip: missing.key };
  }
  if (easyToGuess(pw)) return { needs, strength: "weak", score: 1, tip: "common" };
  if (repeats(pw)) return { needs, strength: "weak", score: 1, tip: "repeats" };

  const length = [...pw].length;
  const kinds = [/\p{Lu}/u, /\p{Ll}/u, /\p{N}/u, /[^\p{L}\p{N}\s]/u].filter((r) => r.test(pw)).length;
  if (length >= Math.max(min + 4, 12) && kinds >= 3) return { needs, strength: "strong", score: 4, tip: null };
  return { needs, strength: "good", score: 3, tip: "longer" };
}
