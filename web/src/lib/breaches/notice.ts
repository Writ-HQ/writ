import type { Breach, Information } from "./breaches";

// The notice to the people affected by a breach (decision 0070), drafted
// from the record in one language. It holds what PIPEDA's regulations ask
// a notice to say: what happened and when, what information, what was
// done, what the person can do, whom to ask, and that they may complain
// to the commissioner. Anything not yet recorded is a blank to fill in.

/** The words of one language, as the messages hold them. */
export type NoticeWords = {
  /** Fills in a message with values, as next-intl's t() does. */
  t: (key: string, values?: Record<string, string>) => string;
  /** The name of a kind of information, in this language. */
  information: (i: Information) => string;
  /** A day, written in this language. */
  day: (iso: string) => string;
  /** The day or period it happened, in this language, or null if unknown. */
  period: (from: string | null, to: string | null) => string | null;
};

const money: readonly Information[] = ["financial", "government_id", "donations"];

export function noticeText(b: Breach, org: string, w: NoticeWords): { subject: string; body: string } {
  const fill = w.t("fill");
  const text = (s: string) => s.trim() || fill;
  const kinds = b.information.map(w.information).join(", ");
  const information = [kinds, b.information_notes.trim()].filter(Boolean).join(". ") || fill;
  const when = w.period(b.occurred_from, b.occurred_to) ?? fill;
  const commissioner = b.commissioner && !["other", "none"].includes(b.commissioner) ? w.t(`commissioners.${b.commissioner}`) : null;
  const paragraphs = [
    w.t("hello"),
    w.t("intro", { org }),
    w.t("what", { text: text(b.circumstances) }),
    w.t("when", { text: when }),
    w.t("information", { text: information }),
    w.t("done", { text: text(b.steps_taken) }),
    w.t("youCan", { org }) + (b.information.some((i) => money.includes(i)) ? " " + w.t("youCanMoney") : ""),
    w.t("questions", { name: b.contact_name.trim() || fill, email: b.contact_email.trim() || fill }),
    commissioner ? w.t("complain", { commissioner }) : w.t("complainAny"),
    w.t("sorry"),
    org,
  ];
  return { subject: w.t("subject", { org }), body: paragraphs.join("\n\n") };
}
