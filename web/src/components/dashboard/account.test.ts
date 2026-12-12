import { ALL_AVATARS } from "@winkfold/avatars/server";
import { PROFILES_AVATARS } from "@winkfold/avatars/profiles";
import { describe, expect, it } from "vitest";

import { accountFrom, faceFor, faceOf, firstName } from "./account";
import { CHARACTERS, isAvatarChoice, MEN, packOf, WOMEN } from "./avatars";

const ID = "00000000-0000-4000-8000-000000000001";

// Fictional people only.
describe("accountFrom", () => {
  it("uses the name and email the API returned", () => {
    expect(accountFrom({ id: ID, display_name: "Sam Example", email: "sam.example@example.test" })).toEqual({
      name: "Sam Example",
      email: "sam.example@example.test",
      initials: "SE",
      face: faceFor(ID),
      chosen: null,
    });
  });

  it("takes the first and last initials of a longer name", () => {
    expect(accountFrom({ id: ID, display_name: "Marie-Claire de la Fontaine", email: null }).initials).toBe("MF");
  });

  it("falls back to the email address when there is no name", () => {
    const account = accountFrom({ id: ID, display_name: "  ", email: "alex.tremblay@example.test" });
    expect(account).toMatchObject({ name: "", email: "alex.tremblay@example.test", initials: "AT" });
    expect(firstName(account)).toBe("");
  });

  it("copes with neither", () => {
    expect(accountFrom({ id: ID, display_name: "", email: null })).toMatchObject({ name: "", email: "", initials: "?" });
  });

  it("handles accented initials", () => {
    expect(accountFrom({ id: ID, display_name: "Élise Ouellet", email: null }).initials).toBe("ÉO");
  });
});

describe("firstName", () => {
  it("is the first word of the name", () => {
    expect(firstName({ name: "Sam Example", email: "", initials: "SE", face: faceFor(ID), chosen: null })).toBe("Sam");
  });
});

describe("faceFor", () => {
  it("gives the same face for the same id, whatever the name", () => {
    const a = accountFrom({ id: ID, display_name: "Sam Example", email: null });
    const b = accountFrom({ id: ID, display_name: "Samira Example", email: "s@example.test" });
    expect(a.face).toEqual(b.face);
  });

  it("picks people from the profiles pack, on a pale background", () => {
    const ids = Array.from({ length: 200 }, (_, i) => `00000000-0000-4000-8000-${String(i).padStart(12, "0")}`);
    const faces = ids.map(faceFor);
    for (const f of faces) {
      expect(f.avatar).toMatch(/^profiles\/[a-z-]+$/);
      expect(f.avatar).not.toMatch(/cat|dog/);
      expect(f.tint).toMatch(/^#[0-9a-f]{6}$/);
    }
    // Every one is in the package, so none is drawn blank.
    const known = new Set(PROFILES_AVATARS.map((x) => x.id));
    for (const f of faces) expect(known).toContain(f.avatar);
    // Spread across the pack, not one face for everyone.
    expect(new Set(faces.map((f) => f.avatar)).size).toBeGreaterThan(20);
  });
});

describe("faceFor stays as it was", () => {
  // The default face must not change when the choices are reordered.
  it("gives the faces it gave before choosing existed", () => {
    expect(faceFor(ID)).toEqual(faceFor(ID));
    expect(faceFor("00000000-0000-4000-8000-000000000000").avatar).toBe(faceFor("00000000-0000-4000-8000-000000000000").avatar);
    const before = [
      "bald-moustache", "blue-boater", "blue-visor", "brush-pompadour", "charcoal-fade", "chestnut-fringe",
      "combed-side-part", "copper-side-part", "crown-tuft", "felt-fedora", "first-curl", "flat-top",
      "flower-bob", "golden-quiff", "green-helmet", "grey-ball-cap", "hero-side-part", "hero-yellow-band",
      "notched-fringe", "rolled-quiff", "round-frames", "scalloped-bob", "silver-bun", "square-frames",
      "swept-bun", "temple-comb", "victory-roll", "warm-receding", "yellow-bow", "yellow-hard-hat",
    ];
    for (let i = 0; i < 50; i++) {
      const id = `00000000-0000-4000-8000-${String(i).padStart(12, "0")}`;
      let h = 0x811c9dc5;
      for (let j = 0; j < id.length; j++) h = Math.imul(h ^ id.charCodeAt(j), 0x01000193) >>> 0;
      expect(faceFor(id).avatar).toBe(`profiles/${before[h % before.length]}`);
    }
  });
});

describe("choosing a face", () => {
  it("offers every drawing in the package, once", () => {
    const offered = [...WOMEN, ...MEN, ...CHARACTERS];
    expect(new Set(offered).size).toBe(offered.length);
    expect(new Set(offered)).toEqual(new Set(ALL_AVATARS.map((a) => a.id)));
  });

  it("keeps people in the women and men tabs, and the rest as characters", () => {
    for (const id of [...WOMEN, ...MEN]) expect(packOf(id)).toBe("profiles");
    expect(CHARACTERS).toContain("profiles/tabby-cat");
    expect(WOMEN.length + MEN.length).toBe(30);
  });

  it("shows the chosen face, keeping the person's tint for people", () => {
    expect(faceOf(ID, "profiles/flower-bob")).toEqual({ avatar: "profiles/flower-bob", tint: faceFor(ID).tint });
    expect(faceOf(ID, "pixels/crown")).toEqual({ avatar: "pixels/crown" });
    const account = accountFrom({ id: ID, display_name: "Sam Example", email: null, avatar: "doodles/winking" });
    expect(account.chosen).toBe("doodles/winking");
    expect(account.face.avatar).toBe("doodles/winking");
  });

  it("falls back to the default for a face it does not know", () => {
    for (const unknown of ["profiles/no-such-face", "", null, undefined]) {
      expect(faceOf(ID, unknown)).toEqual(faceFor(ID));
      expect(isAvatarChoice(unknown)).toBe(false);
    }
    expect(accountFrom({ id: ID, display_name: "", email: null, avatar: "profiles/no-such-face" }).chosen).toBeNull();
  });
});
