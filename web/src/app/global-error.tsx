"use client";

import { useEffect } from "react";

import { reportError } from "@/lib/sentry/report";

import "./globals.css";

type Words = { title: string; body: string; retry: string; reference: string };

// The GlobalError messages from en.json and fr.json, written into the build
// by next.config.ts: this page replaces the root layout, so no translations
// are loaded here.
const words = JSON.parse(process.env.WRIT_GLOBAL_ERROR ?? "{}") as { en?: Words; fr?: Words };

// The last resort: an error the root layout itself could not survive. It
// says so in both languages, with the reference for support, and reports
// browser errors (server errors are reported where they happen).
export default function GlobalError({ error, reset }: { error: Error & { digest?: string }; reset: () => void }) {
  useEffect(() => {
    if (!error.digest) reportError(error);
  }, [error]);

  return (
    <html lang="en">
      <body className="min-h-dvh font-sans antialiased">
        <main className="mx-auto flex max-w-xl flex-col gap-8 px-6 py-24">
          {(["en", "fr"] as const).map((locale) => {
            const w = words[locale];
            if (!w) return null;
            return (
              <section key={locale} lang={locale} className="flex flex-col gap-3">
                <h1 className="text-2xl font-semibold">{w.title}</h1>
                <p>{w.body}</p>
                {error.digest ? <p className="text-sm text-neutral-600">{w.reference.replace("{id}", error.digest)}</p> : null}
                <button type="button" onClick={reset} className="self-start rounded-md border border-black px-4 py-2">
                  {w.retry}
                </button>
              </section>
            );
          })}
        </main>
      </body>
    </html>
  );
}
