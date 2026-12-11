import { facts } from "../content/legal/facts";

/**
 * A link that opens the visitor's email app on a new message to Writ.
 * Until the company's contact address is set (src/content/legal/facts.ts),
 * the message opens with no recipient.
 */
export function mailTo(subject?: string, address = typeof facts.contactEmail === "string" ? facts.contactEmail : "") {
  return `mailto:${address}${subject ? `?subject=${encodeURIComponent(subject)}` : ""}`;
}
