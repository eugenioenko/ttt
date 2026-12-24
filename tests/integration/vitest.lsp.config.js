import { defineConfig } from "vitest/config";

export default defineConfig({
  test: {
    include: ["lsp.test.js"],
    hookTimeout: 15000,
  },
});
