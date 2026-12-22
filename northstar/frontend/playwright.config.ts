import { defineConfig } from "@playwright/test";
export default defineConfig({
  testDir: "./tests/browser",
  timeout: 30_000,
  workers: 1,
  use: { channel: "chromium", baseURL: process.env.E2E_BASE_URL || "http://127.0.0.1:5173", trace: "retain-on-failure" },
});
