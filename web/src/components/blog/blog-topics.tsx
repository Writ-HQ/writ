"use client";

import { useState, type ReactNode } from "react";

// The blog's topic tabs: "All posts", then each topic that has a post.
// The cards are drawn on the server and handed in; choosing a topic only
// hides the others, so the page stays static.

type Props = {
  label: string;
  tabs: { key: string; label: string }[];
  items: { key: string; topic: string; card: ReactNode }[];
};

/** The items to show under a topic; "all" (the first tab) shows every one. */
export function underTopic<T extends { topic: string }>(items: T[], topic: string, all: string): T[] {
  return topic === all ? items : items.filter((i) => i.topic === topic);
}

export function BlogTopics({ label, tabs, items }: Props) {
  const [topic, setTopic] = useState(tabs[0]?.key ?? "");
  const shown = underTopic(items, topic, tabs[0]?.key ?? "");
  return (
    <div className="mt-14 lg:mt-20">
      <div role="group" aria-label={label} className="flex gap-7 overflow-x-auto border-b border-ink/[0.08] [scrollbar-width:none]">
        {tabs.map((tab) => {
          const on = tab.key === topic;
          return (
            <button
              key={tab.key}
              type="button"
              aria-pressed={on}
              onClick={() => setTopic(tab.key)}
              className={`-mb-px shrink-0 border-b-2 pb-3.5 text-[15.5px] font-medium whitespace-nowrap transition-colors ${
                on ? "border-ink text-ink" : "border-transparent text-ink/55 hover:text-ink"
              }`}
            >
              {tab.label}
            </button>
          );
        })}
      </div>
      <ul className="mt-10 grid gap-6 sm:grid-cols-2 lg:grid-cols-3">
        {shown.map((item) => (
          <li key={item.key}>{item.card}</li>
        ))}
      </ul>
    </div>
  );
}
