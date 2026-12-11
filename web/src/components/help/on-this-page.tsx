"use client";

import { useEffect, useState } from "react";

// The page's sections, down the right-hand side, with the one being read
// marked: the last whose heading has passed under the sticky bars.
export function OnThisPage({ title, sections }: { title: string; sections: { id: string; label: string }[] }) {
  const [current, setCurrent] = useState(sections[0]?.id);
  const ids = sections.map((s) => s.id).join(" ");

  useEffect(() => {
    const read = () => {
      const all = ids.split(" ");
      const atEnd = window.innerHeight + window.scrollY >= document.documentElement.scrollHeight - 2;
      const passed = all.filter((id) => (document.getElementById(id)?.getBoundingClientRect().top ?? Infinity) < 180);
      setCurrent(atEnd ? all.at(-1) : (passed.at(-1) ?? all[0]));
    };
    read();
    window.addEventListener("scroll", read, { passive: true });
    return () => window.removeEventListener("scroll", read);
  }, [ids]);

  return (
    <nav aria-labelledby="on-this-page" className="text-[13.5px]">
      <p id="on-this-page" className="flex items-center gap-2 leading-5 font-medium">
        <svg className="size-4 text-ink/50" viewBox="0 0 16 16" fill="none" stroke="currentColor" strokeWidth="1.2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
          <path d="M1.5 2.5h3.5v3.5H1.5zM1.5 10h3.5v3.5H1.5zM8 3h6.5M8 5.5h4M8 10.5h6.5M8 13h4" />
        </svg>
        {title}
      </p>
      <ul className="mt-3 flex flex-col gap-0.5 border-l border-line">
        {sections.map(({ id, label }) => {
          const on = id === current;
          return (
            <li key={id}>
              <a
                href={`#${id}`}
                aria-current={on ? "location" : undefined}
                className={`-ml-px block border-l py-1.5 pl-3.5 leading-[19px] transition-colors ${on ? "border-accent font-medium text-accent" : "border-transparent text-ink/55 hover:text-ink"}`}
              >
                {label}
              </a>
            </li>
          );
        })}
      </ul>
    </nav>
  );
}
