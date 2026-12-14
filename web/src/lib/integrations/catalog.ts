import type { LogoKey } from "../../components/landing/brand-logos";
import type { Permission } from "../workspace/roles";

// The integrations page's list (/app/integrations): what Writ connects to
// today and what is planned (the integrations plan, phase 1 approved
// 2026-12-14). Those available link to where they are set up, for a role
// that may; planned ones say so. WhatsApp is never listed (decision 0046).

export type IntegrationCategory = "social" | "payments" | "signin" | "email" | "data" | "developer";

export const CATEGORIES: readonly IntegrationCategory[] = ["social", "email", "payments", "data", "signin", "developer"];

/** A brand's logo, or a plain mark for what has none in Simple Icons. */
export type Mark = LogoKey | "card" | "microsoft" | "code" | "webhook" | "pin";

export type IntegrationKey =
  | "facebook"
  | "instagram"
  | "x"
  | "gmail"
  | "googleCalendar"
  | "mailchimp"
  | "zoom"
  | "calendly"
  | "helcim"
  | "quickbooks"
  | "sheets"
  | "canadaPost"
  | "googleDrive"
  | "dropbox"
  | "google"
  | "microsoft"
  | "api"
  | "webhooks"
  | "zapier";

export type Integration = {
  key: IntegrationKey;
  /** The brand's name as its owner writes it; null for Writ's own, named in the messages. */
  name: string | null;
  mark: Mark;
  category: IntegrationCategory;
  status: "available" | "soon";
  /** Where it is set up, for those available. */
  href?: string;
  /** The permission setting it up needs; none for what anyone may do. */
  needs?: Permission;
};

export const INTEGRATIONS: readonly Integration[] = [
  { key: "facebook", name: "Facebook", mark: "facebook", category: "social", status: "available", href: "/app/inbox/accounts", needs: "social.manage" },
  { key: "instagram", name: "Instagram", mark: "instagram", category: "social", status: "available", href: "/app/inbox/accounts", needs: "social.manage" },
  { key: "x", name: "X", mark: "x", category: "social", status: "soon" },
  { key: "gmail", name: "Gmail", mark: "gmail", category: "email", status: "soon" },
  { key: "googleCalendar", name: "Google Calendar", mark: "googleCalendar", category: "email", status: "soon" },
  { key: "mailchimp", name: "Mailchimp", mark: "mailchimp", category: "email", status: "soon" },
  { key: "zoom", name: "Zoom", mark: "zoom", category: "email", status: "soon" },
  { key: "calendly", name: "Calendly", mark: "calendly", category: "email", status: "soon" },
  { key: "helcim", name: "Helcim", mark: "card", category: "payments", status: "soon" },
  { key: "quickbooks", name: "QuickBooks", mark: "quickbooks", category: "payments", status: "soon" },
  { key: "sheets", name: "Google Sheets", mark: "googleSheets", category: "data", status: "available", href: "/app/contacts/import", needs: "import.manage" },
  { key: "canadaPost", name: "Canada Post", mark: "pin", category: "data", status: "soon" },
  { key: "googleDrive", name: "Google Drive", mark: "googleDrive", category: "data", status: "soon" },
  { key: "dropbox", name: "Dropbox", mark: "dropbox", category: "data", status: "soon" },
  { key: "google", name: "Google", mark: "google", category: "signin", status: "available", href: "/app/settings/sign-in" },
  { key: "microsoft", name: "Microsoft", mark: "microsoft", category: "signin", status: "available", href: "/app/settings/sign-in" },
  { key: "api", name: null, mark: "code", category: "developer", status: "available", href: "/app/settings/api-keys", needs: "api_key.manage" },
  { key: "webhooks", name: null, mark: "webhook", category: "developer", status: "available", href: "/app/settings/webhooks", needs: "webhook.manage" },
  { key: "zapier", name: "Zapier", mark: "zapier", category: "developer", status: "soon" },
];
