import { defineConfig, devices } from "@playwright/test"

const PORT = process.env.E2E_PORT || "3100"
const BASE_URL = `http://127.0.0.1:${PORT}`

export default defineConfig({
  testDir: "./e2e",
  fullyParallel: true,
  forbidOnly: !!process.env.CI,
  retries: process.env.CI ? 2 : 0,
  workers: process.env.CI ? 2 : undefined,
  reporter: process.env.CI ? [["html", { open: "never" }], ["list"]] : "list",
  use: {
    baseURL: BASE_URL,
    trace: "on-first-retry",
    screenshot: "only-on-failure",
  },
  projects: [
    { name: "chromium", use: { ...devices["Desktop Chrome"] } },
  ],
  webServer: {
    // API calls are mocked at the network layer (see e2e/fixtures/mock-api.ts),
    // so no real Tako server (Incus or otherwise) is needed to boot the app.
    command: `bun run build && TAKO_SERVER_URL=http://127.0.0.1:1 PORT=${PORT} bun run start`,
    url: BASE_URL,
    reuseExistingServer: !process.env.CI,
    timeout: 180_000,
  },
})
