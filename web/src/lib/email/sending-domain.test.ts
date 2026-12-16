import { describe, expect, it } from "vitest";

import { cleanDomain, cleanLocalPart, recordFound, sendsFromDomain, statusTone, type SendingDomain } from "./sending-domain";

describe("cleanDomain", () => {
  it("lower-cases and drops a trailing dot, as the API does", () => {
    expect(cleanDomain(" Riverside-Office.CA. ")).toBe("riverside-office.ca");
    expect(cleanDomain("news.example.ca")).toBe("news.example.ca");
    expect(cleanDomain("xn--qubec-csa.example")).toBe("xn--qubec-csa.example");
  });
  it("refuses what is not a domain name", () => {
    for (const d of ["", "localhost", "example..ca", "-office.ca", "office.c", "office.123", "québec.ca", "news@example.ca", "https://example.ca"]) {
      expect(cleanDomain(d)).toBeNull();
    }
  });
});

describe("cleanLocalPart", () => {
  it("accepts the usual parts before the @", () => {
    expect(cleanLocalPart("News")).toBe("news");
    expect(cleanLocalPart("no-reply")).toBe("no-reply");
    expect(cleanLocalPart("info.office")).toBe("info.office");
  });
  it("refuses the rest", () => {
    for (const l of ["", ".news", "news.", "a..b", "news letters", "news@x", "é"]) {
      expect(cleanLocalPart(l)).toBeNull();
    }
  });
});

const base: SendingDomain = {
  id: "00000000-0000-0000-0000-000000000001",
  domain: "example.ca",
  local_part: "news",
  address: "news@example.ca",
  status: "pending",
  failure: null,
  dkim_status: "pending",
  mail_from_status: "failed",
  records: [],
  dmarc: null,
  verified_at: null,
  expires_at: null,
  last_checked_at: null,
  created_at: "2026-12-17T00:00:00Z",
  updated_at: "2026-12-17T00:00:00Z",
};

describe("status", () => {
  it("sends from the domain only once verified", () => {
    expect(sendsFromDomain(base)).toBe(false);
    expect(sendsFromDomain({ ...base, status: "broken" })).toBe(false);
    expect(sendsFromDomain({ ...base, status: "verified" })).toBe(true);
    expect(sendsFromDomain(null)).toBe(false);
  });
  it("gives each status a tone", () => {
    expect(statusTone("verified")).toBe("good");
    expect(statusTone("pending")).toBe("waiting");
    expect(statusTone("preparing")).toBe("waiting");
    expect(statusTone("broken")).toBe("bad");
    expect(statusTone("failed")).toBe("bad");
  });
  it("says a record is found only when SES says so", () => {
    const dkim = { purpose: "dkim", type: "CNAME", name: "a", value: "b", required: true } as const;
    const mx = { purpose: "mail_from", type: "MX", name: "a", value: "b", required: false } as const;
    const dmarc = { purpose: "dmarc", type: "TXT", name: "a", value: "b", required: false } as const;
    expect(recordFound(base, dkim)).toBeNull();
    expect(recordFound({ ...base, dkim_status: "success" }, dkim)).toBe(true);
    expect(recordFound(base, mx)).toBe(false);
    expect(recordFound(base, dmarc)).toBeNull();
  });
});
