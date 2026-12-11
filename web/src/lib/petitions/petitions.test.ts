import { describe, expect, it } from "vitest";

import {
  checkPetition,
  openProblems,
  petitionEmbedSnippet,
  petitionForm,
  petitionLink,
  progress,
  signProblems,
  statusFrom,
  type Petition,
  type PetitionForm,
} from "./petitions";

const zone = "America/Toronto";

const petition: Petition = {
  id: "p1",
  title_en: "Fix the crossing on Elm Street",
  title_fr: null,
  statement_en: "We ask the council to add a light.",
  statement_fr: "",
  addressed_to: "Town council",
  goal: 500,
  show_count: true,
  ask_postal_code: true,
  ask_comment: false,
  tag_ids: ["t1"],
  status: "draft",
  closes_at: "2027-01-31T22:00:00Z",
  opened_at: null,
  signatures: 0,
  public_key: "abcdefghjkmn",
  created_at: "2026-12-01T10:00:00Z",
  updated_at: "2026-12-01T10:00:00Z",
};

const form = (over: Partial<PetitionForm> = {}): PetitionForm => ({ ...petitionForm(null, zone), titleEn: "Fix the crossing", ...over });

describe("petitions", () => {
  it("reads the list's status filter, ignoring anything else", () => {
    expect(statusFrom({ status: "open" })).toBe("open");
    expect(statusFrom({ status: "nonsense" })).toBeNull();
    expect(statusFrom({})).toBeNull();
  });

  it("works out progress to a goal, at most 100", () => {
    expect(progress(125, 500)).toBe(25);
    expect(progress(900, 500)).toBe(100);
    expect(progress(10, null)).toBeNull();
  });

  it("fills the form from a petition, its closing time on the workspace's clock", () => {
    const f = petitionForm(petition, zone);
    expect(f).toMatchObject({ titleEn: petition.title_en, titleFr: "", goal: "500", askPostalCode: true, closesOn: "2027-01-31", closesAt: "17:00" });
    const checked = checkPetition(f, zone);
    expect(checked.ok && checked.body.closes_at).toBe("2027-01-31T22:00:00Z");
  });

  it("starts a new petition showing its count and asking for names only", () => {
    expect(petitionForm(null, zone)).toMatchObject({ showCount: true, askPostalCode: false, askComment: false, goal: "", closesOn: "" });
  });

  it("sends a draft without a statement, and empties to null", () => {
    const checked = checkPetition(form({ titleFr: "  " }), zone);
    expect(checked).toEqual({
      ok: true,
      body: expect.objectContaining({ title_en: "Fix the crossing", title_fr: null, statement_en: "", goal: null, closes_at: null }),
    });
  });

  it("needs a title in one language", () => {
    expect(checkPetition(form({ titleEn: " " }), zone)).toEqual({ ok: false, problems: { title: true } });
    expect(checkPetition(form({ titleEn: "x".repeat(201) }), zone)).toEqual({ ok: false, problems: { title: true } });
  });

  it("takes a goal written with separators, and refuses one out of range", () => {
    const ok = checkPetition(form({ goal: "10,000" }), zone);
    expect(ok.ok && ok.body.goal).toBe(10000);
    expect(checkPetition(form({ goal: "0" }), zone)).toEqual({ ok: false, problems: { goal: true } });
    expect(checkPetition(form({ goal: "1.5" }), zone)).toEqual({ ok: false, problems: { goal: true } });
    expect(checkPetition(form({ goal: "10000001" }), zone)).toEqual({ ok: false, problems: { goal: true } });
  });

  it("closes at the end of a day given without a time, and refuses a time without a day", () => {
    const ok = checkPetition(form({ closesOn: "2027-03-01" }), zone);
    expect(ok.ok && ok.body.closes_at).toBe("2027-03-02T04:59:00Z");
    expect(checkPetition(form({ closesAt: "12:00" }), zone)).toEqual({ ok: false, problems: { closes: true } });
  });

  it("keeps whom it is addressed to on one line", () => {
    expect(checkPetition(form({ addressedTo: "Council\nand mayor" }), zone)).toEqual({ ok: false, problems: { addressedTo: true } });
  });

  it("refuses more than ten tags", () => {
    const tagIds = Array.from({ length: 11 }, (_, i) => `t${i}`);
    expect(checkPetition(form({ tagIds }), zone)).toEqual({ ok: false, problems: { tags: true } });
  });

  it("says what stops a petition from opening, as the API decides", () => {
    const now = new Date("2026-12-11T12:00:00Z");
    expect(openProblems(petition, now)).toEqual([]);
    expect(openProblems({ ...petition, statement_en: " " }, now)).toEqual(["statement"]);
    expect(openProblems({ ...petition, title_fr: "Réparer le passage" }, now)).toEqual(["statement"]);
    expect(openProblems({ ...petition, closes_at: "2026-12-01T00:00:00Z" }, now)).toEqual(["closed"]);
  });

  it("links to its page and frames its embed page", () => {
    expect(petitionLink("https://app.example.ca/", "fr", "abc")).toBe("https://app.example.ca/fr/petitions/abc");
    expect(petitionEmbedSnippet("https://app.example.ca", "en", "abc", 'Say "yes" <now>')).toBe(
      '<iframe src="https://app.example.ca/en/petitions/abc/embed" title="Say &quot;yes&quot; &lt;now&gt;" width="100%" height="900" style="border:0;max-width:560px" loading="lazy"></iframe>',
    );
  });

  it("puts a 422's problems beside the page's fields only", () => {
    expect(
      signProblems({
        details: [
          { field: "postal_code", code: "invalid" },
          { field: "last_name", code: "required" },
          { field: "language", code: "invalid" },
        ],
      }),
    ).toEqual({ postal_code: "invalid", last_name: "required" });
  });
});
