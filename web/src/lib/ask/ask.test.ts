import { describe, expect, it } from "vitest";

import { answering, blocksOf, caseNumber, recordHref, type AskConversation, type AskRecord } from "./ask";

const alex: AskRecord = { ref: "person:1", kind: "person", id: "p1", label: "Alex Example" };
const passport: AskRecord = { ref: "case:12", kind: "case", id: "c12", label: "Passport" };

describe("blocksOf", () => {
  it("puts records in their places, in paragraphs and lists", () => {
    expect(blocksOf("Two wait.\n\n- [case:12], for [person:1]\n2. [person:1]\nThat is all.", [alex, passport])).toEqual([
      { kind: "text", pieces: [{ text: "Two wait." }] },
      { kind: "list", items: [[{ record: passport }, { text: ", for " }, { record: alex }], [{ record: alex }]] },
      { kind: "text", pieces: [{ text: "That is all." }] },
    ]);
  });

  it("keeps a ref it does not know, and markup, as text", () => {
    expect(blocksOf("[case:9] <b>hi</b>", [passport])).toEqual([{ kind: "text", pieces: [{ text: "[case:9]" }, { text: " <b>hi</b>" }] }]);
  });

  it("does not take a hyphen or a number inside a line for a list", () => {
    expect(blocksOf("3 cases - all open", [])).toEqual([{ kind: "text", pieces: [{ text: "3 cases - all open" }] }]);
  });
});

describe("records", () => {
  it("open on their own pages", () => {
    expect(recordHref(alex)).toBe("/app/contacts/p1");
    expect(recordHref(passport)).toBe("/app/casework/c12");
    expect(recordHref({ ...alex, kind: "task" })).toBe("/app/tasks");
    expect(caseNumber(passport)).toBe("12");
  });
});

describe("answering", () => {
  it("looks at the last question", () => {
    const at = (...statuses: string[]) => ({ messages: statuses.map((status) => ({ status })) }) as unknown as AskConversation;
    expect(answering(at("answered", "pending"))).toBe(true);
    expect(answering(at("answered"))).toBe(false);
    expect(answering(at())).toBe(false);
  });
});
