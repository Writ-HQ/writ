import { readFileSync } from "node:fs";
import { describe, expect, it } from "vitest";

import { eventKey, eventTypes, eventTypesFor, isEventType, looksLikeEndpoint } from "./webhooks";

describe("webhooks", () => {
  it("offers the events the API sends, in its order", () => {
    const spec = readFileSync(new URL("../../../../openapi/openapi.yaml", import.meta.url), "utf8");
    const block = /\n {4}WebhookEventType:\n[\s\S]*? {6}enum:\n((?: {8}- \S+\n)+)/.exec(spec);
    expect(block).not.toBeNull();
    const inSpec = (block?.[1] ?? "").trim().split("\n").map((l) => l.trim().replace(/^- /, ""));
    expect([...eventTypes]).toEqual(inSpec);
    expect(isEventType("webhook.test")).toBe(false);
    expect(eventKey("person.created")).toBe("person__created");
  });

  it("offers membership events only with the nonprofit pack", () => {
    expect(eventTypesFor([])).not.toContain("membership.started");
    expect(eventTypesFor(["nonprofit", "payments"])).toEqual(eventTypes);
  });

  it("checks an address the way the API does, roughly", () => {
    expect(looksLikeEndpoint("https://hooks.example.test/in")).toBe(true);
    expect(looksLikeEndpoint("http://hooks.example.test/in")).toBe(false);
    expect(looksLikeEndpoint("https://user:pw@hooks.example.test/")).toBe(false);
    expect(looksLikeEndpoint("not a url")).toBe(false);
  });
});
