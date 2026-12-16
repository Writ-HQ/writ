import { describe, expect, it } from "vitest";

import { knownProvider, looksLikeAddress, looksLikeHost } from "./mailbox";

describe("knownProvider", () => {
  it("knows free addresses by their domain, in any case", () => {
    expect(knownProvider("pat@gmail.com")).toMatchObject({ provider: "gmail", host: "smtp.gmail.com", port: 587, appPassword: true });
    expect(knownProvider(" Pat@Outlook.com ")).toMatchObject({ provider: "microsoft", appPassword: false });
    expect(knownProvider("sam@yahoo.ca")).toMatchObject({ host: "smtp.mail.yahoo.com", port: 465 });
  });

  it("leaves other domains to the person", () => {
    expect(knownProvider("office@riverside-office.example")).toBeNull();
    expect(knownProvider("not an address")).toBeNull();
    expect(knownProvider("@gmail.com")).toBeNull();
  });
});

describe("looksLikeHost", () => {
  it("accepts server names", () => {
    expect(looksLikeHost("smtp.example.test")).toBe(true);
    expect(looksLikeHost("SMTP.Example.Test.")).toBe(true);
  });

  it("refuses what the API would", () => {
    for (const bad of ["", "smtp", "smtp.example.test:587", "smtp_1.example.test", "-smtp.example.test", "https://smtp.example.test"]) {
      expect(looksLikeHost(bad)).toBe(false);
    }
  });
});

describe("looksLikeAddress", () => {
  it("accepts a plain address only", () => {
    expect(looksLikeAddress("pat@example.test")).toBe(true);
    expect(looksLikeAddress("Pat <pat@example.test>")).toBe(false);
    expect(looksLikeAddress("pat")).toBe(false);
  });
});
