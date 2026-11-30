// The account shown in the dashboard's sidebar and greeting: the signed-in
// user's own, from GET /v1/me, or a fictional one in the public preview.

export type Account = {
  /** May be empty: the provider may not have supplied a name. */
  name: string;
  email: string;
  initials: string;
};

/** From the API's CurrentUser. Either field may be missing. */
export function accountFrom(user: { display_name: string; email: string | null }): Account {
  const name = user.display_name.trim();
  const email = user.email ?? "";
  return { name, email, initials: initialsOf(name || email) };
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
