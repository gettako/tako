import { defineConfig } from "@playwright/test"

import e2e from "./playwright.config"

/** Takes the pictures of the README, the docs and gettako.dev from an invented cluster. */
export default defineConfig({
  ...e2e,
  testDir: "./screenshots",
  testMatch: "*.shots.ts",
  retries: 0,
  reporter: "list",
  use: {
    ...e2e.use,
    browserName: "chromium",
    locale: "en-US",
    timezoneId: "UTC",
  },
  projects: [
    {
      name: "desktop",
      use: { viewport: { width: 1600, height: 1000 }, deviceScaleFactor: 2 },
    },
    {
      name: "phone",
      use: { viewport: { width: 390, height: 720 }, deviceScaleFactor: 3 },
    },
  ],
})
