import { describe, expect, it } from "vitest";

import { configuredOrigin, siteOrigin } from "./origin";

describe("siteOrigin", () => {
  it("prefers APP_URL to the server's own address", () => {
    expect(siteOrigin("http://0.0.0.0:3000/en/app", "https://app.staging.example.ca")).toBe("https://app.staging.example.ca");
  });

  it("keeps only APP_URL's origin", () => {
    expect(siteOrigin("http://0.0.0.0:3000/x", " https://app.example.test/some/path ")).toBe("https://app.example.test");
  });

  it("falls back to the request without a usable APP_URL", () => {
    expect(siteOrigin("http://localhost:3000/en/app", undefined)).toBe("http://localhost:3000");
    expect(siteOrigin("http://localhost:3000/en/app", "")).toBe("http://localhost:3000");
    expect(siteOrigin("http://localhost:3000/en/app", "not a url")).toBe("http://localhost:3000");
  });
});

describe("configuredOrigin", () => {
  it("keeps only APP_URL's origin", () => {
    expect(configuredOrigin(" https://app.example.test/some/path ")).toBe("https://app.example.test");
  });

  it("is null without a usable APP_URL", () => {
    expect(configuredOrigin(undefined)).toBeNull();
    expect(configuredOrigin("")).toBeNull();
    expect(configuredOrigin("not a url")).toBeNull();
  });
});
