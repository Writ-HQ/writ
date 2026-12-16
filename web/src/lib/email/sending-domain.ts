import type { components } from "@/lib/api/schema.gen";

// A workspace's own sending domain (decision 0091). The API checks every
// rule again; these only spare a round trip for the plain mistakes.

export type SendingDomain = components["schemas"]["SendingDomain"];
export type SendingDomainState = components["schemas"]["SendingDomainState"];
export type DnsRecord = components["schemas"]["DnsRecord"];

export const DOMAIN_MAX = 253;
export const LOCAL_PART_MAX = 64;

const label = /^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$/;
const topLabel = /^([a-z]{2,63}|xn--[a-z0-9-]{1,59})$/;
const local = /^[a-z0-9]([a-z0-9._+-]{0,62}[a-z0-9])?$/;

/** The domain as the API stores it, or null if it is not a domain name. */
export function cleanDomain(input: string): string | null {
  const d = input.trim().toLowerCase().replace(/\.$/, "");
  const labels = d.split(".");
  if (d === "" || d.length > DOMAIN_MAX || labels.length < 2) return null;
  if (!labels.every((l) => label.test(l))) return null;
  if (!topLabel.test(labels[labels.length - 1] ?? "")) return null;
  return d;
}

/** The part before the @ as the API stores it, or null. */
export function cleanLocalPart(input: string): string | null {
  const l = input.trim().toLowerCase();
  if (!local.test(l) || l.includes("..")) return null;
  return l;
}

/** Whether email goes from the domain now. */
export function sendsFromDomain(d: SendingDomain | null | undefined): boolean {
  return d?.status === "verified";
}

/** The tone of a status, for its badge. */
export function statusTone(status: SendingDomain["status"]): "good" | "waiting" | "bad" {
  switch (status) {
    case "verified":
      return "good";
    case "broken":
    case "failed":
      return "bad";
    default:
      return "waiting";
  }
}

/** Whether the record is found, as far as SES has said: null when it cannot tell. */
export function recordFound(d: SendingDomain, r: DnsRecord): boolean | null {
  if (r.purpose === "dkim") return d.dkim_status === "success" ? true : d.dkim_status === "failed" ? false : null;
  if (r.purpose === "mail_from") return d.mail_from_status === "success" ? true : d.mail_from_status === "failed" ? false : null;
  return null;
}
