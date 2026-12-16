import { defineConfig, devices } from "@playwright/test"

const PORT = process.env.E2E_PORT || "3100"
const LOCAL_BASE_URL = `http://127.0.0.1:${PORT}`
const LIVE_BASE_URL = process.env.TAKO_E2E_BASE_URL?.trim() || ""
const HAS_LIVE_ENV = Boolean(
  LIVE_BASE_URL &&
    process.env.TAKO_E2E_EMAIL?.trim() &&
    process.env.TAKO_E2E_PASSWORD?.trim()
)

export default defineConfig({
  testDir: "./e2e",
  fullyParallel: true,
  forbidOnly: !!process.env.CI,
  retries: process.env.CI ? 2 : 0,
  workers: process.env.CI ? 2 : undefined,
  reporter: process.env.CI ? [["html", { open: "never" }], ["list"]] : "list",
  use: {
    baseURL: LOCAL_BASE_URL,
    trace: "on-first-retry",
    screenshot: "only-on-failure",
  },
  projects: [
    {
      name: "chromium",
      testIgnore: /.*\.live\.spec\.ts/,
      use: { ...devices["Desktop Chrome"], baseURL: LOCAL_BASE_URL },
    },
    {
      name: "live",
      testMatch: /.*\.live\.spec\.ts/,
      use: {
        ...devices["Desktop Chrome"],
        baseURL: LIVE_BASE_URL || LOCAL_BASE_URL,
      },
    },
  ],
  webServer: HAS_LIVE_ENV
    ? undefined
    : {
        // API calls are mocked at the network layer (see e2e/fixtures/mock-api.ts),
        // so no real Tako server (Incus or otherwise) is needed to boot the app.
        command: `bun run build && TAKO_SERVER_URL=http://127.0.0.1:1 PORT=${PORT} bun run start`,
        url: LOCAL_BASE_URL,
        reuseExistingServer: !process.env.CI,
        timeout: 180_000,
      },
})
