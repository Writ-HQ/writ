import * as client from "openid-client";
import { describe, expect, it } from "vitest";

import { discoveryOptions } from "./oidc";

describe("discoveryOptions", () => {
  it("allows plain http for the local Zitadel on localhost", () => {
    const options = discoveryOptions(new URL("http://localhost:8180"));
    expect(options.execute).toEqual([client.allowInsecureRequests]);
  });

  it("keeps https issuers strict", () => {
    const options = discoveryOptions(new URL("https://auth.staging.example.ca"));
    expect(options.execute).toBeUndefined();
    expect(options.timeout).toBeGreaterThan(0);
  });
});
