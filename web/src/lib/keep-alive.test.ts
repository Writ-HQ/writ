import { readFileSync } from "node:fs";
import { expect, test } from "vitest";

// The load balancer keeps idle connections for 60 seconds. A server that
// closes them sooner makes some requests fail with a 502.
test("idle connections outlive the load balancer's", () => {
  const dockerfile = readFileSync(
    new URL("../../Dockerfile", import.meta.url),
    "utf8",
  );
  const timeout = /KEEP_ALIVE_TIMEOUT=(\d+)/.exec(dockerfile)?.[1];
  expect(Number(timeout)).toBeGreaterThan(60_000);
});
