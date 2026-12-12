import { describe, expect, it } from "vitest";

import en from "../../../messages/en.json";
import fr from "../../../messages/fr.json";
import type { Breach } from "./breaches";
import { noticeText, type NoticeWords } from "./notice";

function words(messages: typeof en): NoticeWords {
  const n = messages.App.breaches.noticeText as unknown as Record<string, unknown>;
  const lookup = (key: string): string => key.split(".").reduce<unknown>((o, k) => (o as Record<string, unknown>)[k], n) as string;
  return {
    t: (key, values = {}) => lookup(key).replace(/\{(\w+)\}/g, (_, k: string) => values[k] ?? `{${k}}`),
    information: (i) => messages.App.breaches.informations[i],
    day: (iso) => iso,
    period: (from, to) => (from && to ? `${from}–${to}` : (from ?? to)),
  };
}

const breach = {
  circumstances: "A laptop holding the newsletter list was lost on a bus.",
  occurred_from: "2026-12-10",
  occurred_to: null,
  information: ["names", "contact_details", "financial"],
  information_notes: "",
  steps_taken: "",
  commissioner: "federal",
  contact_name: "Privacy Officer",
  contact_email: "privacy@example.ca",
} as unknown as Breach;

describe("noticeText", () => {
  it("says what the regulations ask, in English", () => {
    const n = noticeText(breach, "Example Food Bank", words(en));
    expect(n.subject).toBe("About your personal information at Example Food Bank");
    for (const part of [
      "What happened: A laptop holding the newsletter list was lost on a bus.",
      "When: 2026-12-10",
      "What information: Names, Emails and phone numbers, Bank or card details",
      "What we have done: [to fill in]",
      "Watch your bank and card statements",
      "please contact Privacy Officer at privacy@example.ca",
      "complain to the Office of the Privacy Commissioner of Canada.",
    ]) {
      expect(n.body).toContain(part);
    }
    expect(n.body).not.toMatch(/\{\w+\}/);
  });

  it("is in French too, with blanks for what is missing", () => {
    const n = noticeText({ ...breach, information: ["names"], commissioner: null, contact_name: "", occurred_from: null } as Breach, "Example Food Bank", words(fr as typeof en));
    expect(n.subject).toBe("Au sujet de vos renseignements personnels chez Example Food Bank");
    expect(n.body).toContain("Quand : [à remplir]");
    expect(n.body).toContain("communiquez avec [à remplir] à privacy@example.ca");
    expect(n.body).toContain("auprès du commissaire à la protection de la vie privée");
    expect(n.body).not.toContain("relevés bancaires");
    expect(n.body).not.toMatch(/\{\w+\}/);
  });
});
