import { defineConfig } from "@playwright/test";
import { allureResults } from "./test/browser/setup.mjs";

export default defineConfig({
  testDir: "test/browser",
  globalSetup: "./test/browser/setup.mjs",
  outputDir: ".local/browser-results",
  fullyParallel: true,
  forbidOnly: !!process.env.CI,
  // The hub rejects a fifth simultaneous sign-in.
  workers: 4,
  reporter: [
    ["list"],
    // The report is public: show the named steps, not every click with its typed password.
    ["allure-playwright", { resultsDir: allureResults, detail: false }],
  ],
  use: { trace: "retain-on-failure", screenshot: "only-on-failure" },
});
