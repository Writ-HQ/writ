import { describe, expect, it } from "vitest";

import { answering, approvalOf, blocksOf, caseNumber, draftOf, draftReady, groupByFacts, madeHref, recordHref, sourceHref, type AskConversation, type AskPlanItem, type AskRecord } from "./ask";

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

describe("plans", () => {
  const item: AskPlanItem = {
    id: "i1",
    kind: "task",
    status: "proposed",
    text: "Call Alex",
    subject: null,
    to: null,
    person_id: "p1",
    case_id: null,
    case_number: null,
    about: "Alex Example",
    assignee_id: "u2",
    due_on: "2026-12-28",
    filter: null,
    matches: null,
    problem: null,
    made_id: null,
  };
  const note: AskPlanItem = { ...item, kind: "case_note", person_id: null, case_id: "c12", case_number: 12, assignee_id: null, due_on: null };

  it("sends a task's assignee and day, and only text for the rest", () => {
    expect(approvalOf(item, draftOf(item, "me"))).toEqual({ id: "i1", text: "Call Alex", assignee_id: "u2", due_on: "2026-12-28" });
    expect(approvalOf(item, { text: "Call", subject: "", assignee_id: "me", due_on: "" })).toEqual({ id: "i1", text: "Call", assignee_id: "me", due_on: null });
    expect(approvalOf(note, draftOf(note, "me"))).toEqual({ id: "i1", text: "Call Alex" });
  });

  const email: AskPlanItem = { ...note, kind: "email", person_id: "p1", subject: "Your case 12", to: "alex@example.test", text: "Hello Alex" };

  it("sends an email's subject and text, once it has both", () => {
    const d = draftOf(email, "me");
    expect(approvalOf(email, d)).toEqual({ id: "i1", text: "Hello Alex", subject: "Your case 12" });
    expect(draftReady(email, d)).toBe(true);
    expect(draftReady(email, { ...d, subject: " " })).toBe(false);
    expect(draftReady(email, { ...d, text: " " })).toBe(false);
    expect(draftReady(item, draftOf(item, "me"))).toBe(true);
    expect(sourceHref(email)).toBe("/app/contacts/p1");
    expect(madeHref({ ...email, made_id: "e1" })).toBe("/app/contacts/p1");
  });

  it("puts emails that give the same dates together to check", () => {
    const to = (id: string, text: string) => ({ ...email, id, text });
    const groups = groupByFacts([to("a", "Hello Alex,\nClosed January 1."), to("b", "Hello Sam,\nClosed January 1."), to("c", "Hello Kim,\nClosed January 2.")], (it) => it.text);
    expect(groups.map((g) => g.items.map((it) => it.id))).toEqual([["a", "b"], ["c"]]);
    expect(groups[0]?.facts).toEqual(["Closed January 1."]);
  });

  it("opens what an item is about, and what it made once done", () => {
    expect(sourceHref(item)).toBe("/app/contacts/p1");
    expect(sourceHref(note)).toBe("/app/casework/c12");
    expect(sourceHref({ ...item, person_id: null })).toBeNull();
    expect(madeHref(item)).toBeNull();
    expect(madeHref({ ...item, made_id: "t1" })).toBe("/app/tasks?view=all");
    expect(madeHref({ ...note, made_id: "n1" })).toBe("/app/casework/c12");
    expect(madeHref({ ...item, kind: "list", made_id: "l1" })).toBe("/app/contacts/lists/l1");
  });
});
