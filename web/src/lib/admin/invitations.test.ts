import { describe, expect, it } from "vitest";

import en from "../../../messages/en.json";
import fr from "../../../messages/fr.json";
import { invitationState, isUuid, parseWritInvitation } from "./invitations";

describe("invitations to Writ", () => {
  it("takes one address and a language", () => {
    expect(parseWritInvitation({ email: " sam@example.test ", language: "fr" })).toEqual({ email: "sam@example.test", language: "fr" });
    for (const bad of [null, {}, { email: "sam", language: "en" }, { email: "sam@example.test", language: "de" }, { email: "a@example.test, b@example.test", language: "en" }]) {
      expect(parseWritInvitation(bad)).toBeNull();
    }
  });

  it("knows an id", () => {
    expect(isUuid("01a26996-86f9-7e50-a72d-4fbbad2d4456")).toBe(true);
    expect(isUuid("../accounts")).toBe(false);
  });

  it("says how an open one's email went, and how the others ended, in both languages", () => {
    expect(invitationState({ status: "open", email_status: "sending" })).toBe("sending");
    expect(invitationState({ status: "open", email_status: "rejected" })).toBe("rejected");
    expect(invitationState({ status: "used", email_status: "sent" })).toBe("used");
    for (const messages of [en, fr]) {
      const states = messages.App.admin.invitations.states as Record<string, string>;
      for (const s of ["sending", "sent", "rejected", "used", "revoked", "expired"]) expect(states[s], s).toBeTruthy();
    }
  });
});
