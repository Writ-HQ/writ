import { LEGAL_UPDATED } from "../../content/legal/facts";

// The pages someone agrees to before an account is made (decision 0074).
export const TERMS_DOCS = [
  { key: "terms", href: "/terms" },
  { key: "privacy", href: "/privacy" },
  { key: "acceptableUse", href: "/acceptable-use" },
] as const;

/**
 * The version of those pages: their date. The sign-up sends it with the
 * request, and the API keeps it with the account (decision 0074).
 */
export const TERMS_VERSION = LEGAL_UPDATED;
