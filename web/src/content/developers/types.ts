// The developer guide at /[locale]/developers (decision 0058). Each
// language has its own copy (en.ts, fr.ts) with the same sections in the
// same order; a test checks that they match.
//
// Text may contain `code` in backticks and the token {apiUrl}, filled in
// with the API's address when the page is drawn. Code samples are shared by
// both languages (samples.ts).

import type { SampleKey } from "./samples";

export type Block = string | { list: string[] } | { code: SampleKey } | { table: { head: string[]; rows: string[][] } };

export type DevSection = { id: string; title: string; body: Block[] };

export type DevGuide = {
  title: string;
  /** One sentence for search engines and link previews. */
  description: string;
  intro: string[];
  /** The heading of the list of sections. */
  contents: string;
  sections: DevSection[];
  /** The link to the reference, /v1/openapi.json. */
  reference: string;
  /** Shown for {apiUrl} when this build does not know the API's address. */
  apiUrlUnknown: string;
};
