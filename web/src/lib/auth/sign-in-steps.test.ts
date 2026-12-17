import { describe, expect, it } from "vitest";

import {
  assertionJSON,
  attestationJSON,
  creationOptions,
  errorFor,
  fromBase64Url,
  requestOptions,
  toBase64Url,
  validAuthRequest,
  visitorAddress,
  offersAdd,
} from "./sign-in-steps";

describe("errorFor", () => {
  it("words each of the API's sign-in refusals", () => {
    expect(errorFor({ problem: "failed", status: 400, code: "sign_in_failed" })).toBe("failed");
    expect(errorFor({ problem: "failed", status: 400, code: "wrong_code" })).toBe("wrong_code");
    expect(errorFor({ problem: "failed", status: 403, code: "sign_in_locked" })).toBe("locked");
    expect(errorFor({ problem: "failed", status: 400, code: "sign_in_expired" })).toBe("expired");
    expect(errorFor({ problem: "failed", status: 429, code: "rate_limited" })).toBe("limited");
    expect(errorFor({ problem: "failed", status: 422, code: "validation_failed" })).toBe("invalid");
  });

  it("says the site is not set up for a missing or wrong key", () => {
    expect(errorFor({ problem: "unavailable", status: 503, code: "provider_not_configured" })).toBe("not_set_up");
    expect(errorFor({ problem: "failed", status: 404, code: "not_found" })).toBe("not_set_up");
    expect(errorFor({ problem: "not_configured" })).toBe("not_set_up");
  });

  it("calls anything else unavailable", () => {
    expect(errorFor({ problem: "unavailable" })).toBe("unavailable");
    expect(errorFor({ problem: "failed", status: 500, code: "internal_error" })).toBe("unavailable");
  });
});

describe("visitorAddress", () => {
  const h = (value?: string) => new Headers(value === undefined ? {} : { "x-forwarded-for": value });

  it("takes the entry the nearest proxy wrote", () => {
    expect(visitorAddress(h("203.0.113.7"))).toBe("203.0.113.7");
    expect(visitorAddress(h("198.51.100.1, 203.0.113.7"))).toBe("203.0.113.7");
    expect(visitorAddress(h("2001:db8::1"))).toBe("2001:db8::1");
  });

  it("gives nothing it cannot trust", () => {
    expect(visitorAddress(h())).toBeUndefined();
    expect(visitorAddress(h("203.0.113.7, not-an-address"))).toBeUndefined();
    expect(visitorAddress(h(" , "))).toBeUndefined();
  });
});

describe("validAuthRequest", () => {
  it("accepts Zitadel's ids and nothing else", () => {
    expect(validAuthRequest("V2_349911912312312312")).toBe(true);
    expect(validAuthRequest("")).toBe(false);
    expect(validAuthRequest(undefined)).toBe(false);
    expect(validAuthRequest("V2_1/../x")).toBe(false);
    expect(validAuthRequest("a".repeat(201))).toBe(false);
  });
});

describe("WebAuthn", () => {
  it("round-trips base64url", () => {
    const bytes = new Uint8Array([0, 1, 250, 251, 252, 253, 254, 255]);
    const text = toBase64Url(bytes);
    expect(text).not.toMatch(/[+/=]/);
    expect([...fromBase64Url(text)]).toEqual([...bytes]);
    expect([...fromBase64Url(toBase64Url(new Uint8Array([7])))]).toEqual([7]);
  });

  it("turns Zitadel's options into the browser's", () => {
    const options = requestOptions({
      publicKey: {
        challenge: toBase64Url(new Uint8Array([1, 2, 3])),
        rpId: "localhost",
        timeout: 60000,
        userVerification: "required",
        allowCredentials: [{ type: "public-key", id: toBase64Url(new Uint8Array([9, 9])), transports: ["internal"] }],
      },
    });
    const pk = options.publicKey!;
    expect([...new Uint8Array(pk.challenge as ArrayBuffer)]).toEqual([1, 2, 3]);
    expect(pk.rpId).toBe("localhost");
    expect(pk.userVerification).toBe("required");
    expect([...new Uint8Array(pk.allowCredentials![0]!.id as ArrayBuffer)]).toEqual([9, 9]);
    expect(pk.allowCredentials![0]!.transports).toEqual(["internal"]);
  });

  it("puts the browser's answer in WebAuthn's JSON form", () => {
    const b = (...x: number[]) => new Uint8Array(x).buffer;
    const json = assertionJSON({
      id: "cred-1",
      rawId: b(1),
      type: "public-key",
      response: { authenticatorData: b(2), clientDataJSON: b(3), signature: b(4), userHandle: null },
    });
    expect(json).toEqual({
      id: "cred-1",
      rawId: "AQ",
      type: "public-key",
      response: { authenticatorData: "Ag", clientDataJSON: "Aw", signature: "BA", userHandle: null },
    });
  });

  it("turns Zitadel's creation options into the browser's", () => {
    const options = creationOptions({
      publicKey: {
        challenge: toBase64Url(new Uint8Array([4, 5])),
        rp: { id: "localhost", name: "Writ" },
        user: { id: toBase64Url(new Uint8Array([6])), name: "sam@example.org", displayName: "Sam Example" },
        pubKeyCredParams: [{ type: "public-key", alg: -7 }],
        excludeCredentials: [{ type: "public-key", id: toBase64Url(new Uint8Array([8])) }],
        authenticatorSelection: { userVerification: "required" },
      },
    });
    const pk = options.publicKey!;
    expect([...new Uint8Array(pk.challenge as ArrayBuffer)]).toEqual([4, 5]);
    expect([...new Uint8Array(pk.user.id as ArrayBuffer)]).toEqual([6]);
    expect(pk.user.name).toBe("sam@example.org");
    expect(pk.rp.id).toBe("localhost");
    expect([...new Uint8Array(pk.excludeCredentials![0]!.id as ArrayBuffer)]).toEqual([8]);
    expect(pk.pubKeyCredParams).toEqual([{ type: "public-key", alg: -7 }]);
  });

  it("puts a new credential in WebAuthn's JSON form", () => {
    const b = (...x: number[]) => new Uint8Array(x).buffer;
    expect(
      attestationJSON({ id: "cred-2", rawId: b(1), type: "public-key", response: { attestationObject: b(2), clientDataJSON: b(3) } }),
    ).toEqual({ id: "cred-2", rawId: "AQ", type: "public-key", response: { attestationObject: "Ag", clientDataJSON: "Aw" } });
  });
});

describe("offersAdd", () => {
  const all = ["passkey", "authenticator_app", "security_key"];
  it("offers a passkey or an app only while there is none, and only where allowed", () => {
    expect(offersAdd("passkey", all, 0)).toBe(true);
    expect(offersAdd("passkey", all, 1)).toBe(false);
    expect(offersAdd("authenticator_app", all, 0)).toBe(true);
    expect(offersAdd("authenticator_app", all, 1)).toBe(false);
    expect(offersAdd("passkey", ["security_key"], 0)).toBe(false);
  });

  it("offers more security keys", () => {
    expect(offersAdd("security_key", all, 2)).toBe(true);
  });
});

