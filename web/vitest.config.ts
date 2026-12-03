import { defineConfig } from "vitest/config";

export default defineConfig({
  test: {
    server: {
      deps: {
        // next-intl imports "next/server" without an extension, which
        // Node's own resolver rejects; let Vite resolve it instead.
        inline: ["next-intl"],
      },
    },
  },
});
