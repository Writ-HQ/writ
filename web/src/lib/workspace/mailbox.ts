// One's own mailbox (decision 0086): what the form asks for, and the
// servers of providers people commonly use, so the form can fill them in.
// Writ tests every connection before saving it; these are suggestions.

export const MAILBOX_PORTS = [465, 587] as const;
export type MailboxPort = (typeof MAILBOX_PORTS)[number];

export type MailboxValues = {
  address: string;
  displayName: string;
  host: string;
  port: MailboxPort;
  username: string;
  password: string;
};

export type Provider = "gmail" | "microsoft" | "icloud" | "yahoo";

type Known = { provider: Provider; host: string; port: MailboxPort; appPassword: boolean };

// Free addresses only: a workspace's own domain may be hosted anywhere,
// and Google Workspace or Microsoft 365 domains are not known by name.
const known: Record<string, Known> = {
  "gmail.com": { provider: "gmail", host: "smtp.gmail.com", port: 587, appPassword: true },
  "googlemail.com": { provider: "gmail", host: "smtp.gmail.com", port: 587, appPassword: true },
  "outlook.com": { provider: "microsoft", host: "smtp-mail.outlook.com", port: 587, appPassword: false },
  "hotmail.com": { provider: "microsoft", host: "smtp-mail.outlook.com", port: 587, appPassword: false },
  "live.com": { provider: "microsoft", host: "smtp-mail.outlook.com", port: 587, appPassword: false },
  "live.ca": { provider: "microsoft", host: "smtp-mail.outlook.com", port: 587, appPassword: false },
  "icloud.com": { provider: "icloud", host: "smtp.mail.me.com", port: 587, appPassword: true },
  "me.com": { provider: "icloud", host: "smtp.mail.me.com", port: 587, appPassword: true },
  "mac.com": { provider: "icloud", host: "smtp.mail.me.com", port: 587, appPassword: true },
  "yahoo.com": { provider: "yahoo", host: "smtp.mail.yahoo.com", port: 465, appPassword: true },
  "yahoo.ca": { provider: "yahoo", host: "smtp.mail.yahoo.com", port: 465, appPassword: true },
};

/** The known provider of an address, by its domain, or null. */
export function knownProvider(address: string): Known | null {
  const at = address.trim().lastIndexOf("@");
  if (at < 1) return null;
  return known[address.trim().slice(at + 1).toLowerCase()] ?? null;
}

/** Whether a value looks like an email address, for the form's own check. */
export function looksLikeAddress(value: string): boolean {
  return /^[^\s@<>]+@[^\s@<>]+\.[^\s@<>]+$/.test(value.trim());
}

/** Whether a value looks like a server's name, as the API accepts. */
export function looksLikeHost(value: string): boolean {
  const h = value.trim().toLowerCase().replace(/\.$/, "");
  if (h.length === 0 || h.length > 253 || !h.includes(".")) return false;
  return h.split(".").every((label) => /^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$/.test(label));
}
