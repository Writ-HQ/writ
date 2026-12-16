import { describe, expect, it } from "vitest";

import { posts } from "../../content/blog/posts";

import { underTopic } from "./blog-topics";

describe("blog topic tabs", () => {
  const items = posts.map((p) => ({ key: p.slug, topic: p.topic }));

  it("shows every post under All posts", () => {
    expect(underTopic(items, "all", "all")).toEqual(items);
  });

  it("shows only a topic's posts under its tab, and every topic has one", () => {
    for (const topic of new Set(items.map((i) => i.topic))) {
      const shown = underTopic(items, topic, "all");
      expect(shown.length).toBeGreaterThan(0);
      expect(shown.every((i) => i.topic === topic)).toBe(true);
    }
  });
});
