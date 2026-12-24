import { expect, test } from "@playwright/test"

import {
  mockApi,
  MOCK_NODE,
  MOCK_PROJECT,
  MOCK_SERVICE,
} from "./fixtures/mock-api"

test.describe("Authenticated dashboard", () => {
  test.beforeEach(async ({ page }) => {
    await mockApi(page, { authenticated: true })
  })

  test("loads the dashboard with live data", async ({ page }) => {
    await page.goto("/dashboard")
    await expect(page).toHaveURL(/\/dashboard$/)
    await expect(page.getByText(MOCK_NODE.name).first()).toBeVisible()
  })

  test("shows the disk of the cluster, by size and not as an average", async ({
    page,
  }) => {
    const node = (id: string, diskTotalGb: number, diskUsedGb: number) => ({
      ...MOCK_NODE,
      id,
      name: id,
      diskTotalGb,
      usage: { ...MOCK_NODE.usage, diskTotalGb, diskUsedGb },
    })
    const nodes = [node("big", 900, 90), node("small", 100, 90)]
    await page.route("**/api/v1/nodes", (route) =>
      route.fulfill({ json: nodes })
    )
    await page.route("**/api/v1/events/nodes", (route) =>
      route.fulfill({
        contentType: "text/event-stream",
        body: `event: snapshot\ndata: ${JSON.stringify(nodes)}\n\n`,
      })
    )
    await page.goto("/dashboard")
    const disk = page.getByRole("link", { name: /^Disk, total/ })
    await expect(disk).toContainText("18%")
    await expect(disk).toContainText("820 GB free")
  })

  test("does not call a cluster with restarting containers operational", async ({
    page,
  }) => {
    const service = (name: string, state: string) => ({
      ...MOCK_SERVICE,
      id: name,
      name,
      slug: name,
      containers: [
        {
          name: `${name}-worker`,
          state,
          restartCount: 0,
          exitCode: 0,
          oomKilled: false,
        },
      ],
    })
    await page.route("**/api/v1/services", (route) =>
      route.fulfill({
        json: [
          service("shop", "restarting"),
          service("blog", "restarting"),
          service("docs", "running"),
        ],
      })
    )
    await page.goto("/")
    const section = page.getByRole("region", {
      name: "2 services with failing containers",
    })
    await expect(section.getByRole("listitem")).toHaveCount(2)
    await expect(page.getByText("All systems operational")).toHaveCount(0)
    await expect(page.getByRole("link", { name: /^Services/ })).toContainText(
      "1/3"
    )
  })

  test("lists domains whose certificate needs attention", async ({ page }) => {
    const domain = (name: string, certificate?: object) => ({
      id: name,
      domain: name,
      ssl: true,
      primary: false,
      port: 3000,
      path: "/",
      createdAt: "2026-12-01T00:00:00Z",
      certificate,
    })
    const read = { issuer: "R11", checkedAt: "2026-12-22T00:00:00Z" }
    await page.route("**/api/v1/services", (route) =>
      route.fulfill({
        json: [
          {
            ...MOCK_SERVICE,
            domainDetails: [
              domain("fine.example.com", {
                ...read,
                status: "valid",
                daysLeft: 70,
                expiresAt: "2027-03-02T00:00:00Z",
              }),
              domain("new.example.com"),
              domain("soon.example.com", {
                ...read,
                status: "expiring",
                daysLeft: 9,
                expiresAt: "2026-12-31T00:00:00Z",
              }),
              domain("late.example.com", {
                ...read,
                status: "expired",
                daysLeft: 0,
                expiresAt: "2026-12-20T00:00:00Z",
              }),
            ],
          },
        ],
      })
    )
    await page.goto("/dashboard")
    const section = page.getByRole("region", {
      name: "Certificates that need attention",
    })
    await expect(section.getByRole("listitem")).toHaveText([
      /late\.example\.com.*expired on 20 Dec 2026/,
      /soon\.example\.com.*expires in 9 days/,
    ])
    await expect(
      page.getByText("2 domains with a certificate problem")
    ).toBeVisible()
    await page.screenshot({ path: "test-results/certificates.png" })
  })

  test("shows how old each backup is and flags problems", async ({ page }) => {
    const ago = (hours: number) =>
      new Date(Date.now() - hours * 3_600_000).toISOString()
    await page.route("**/api/v1/backups/status", (route) =>
      route.fulfill({
        json: {
          snapshot: {
            state: "copy_failed",
            scheduled: true,
            lastSuccessAt: ago(5),
            locations: ["local"],
            error: "s3 response 403",
          },
          services: [
            {
              serviceId: "a",
              serviceName: "analytics",
              projectId: "p",
              state: "ok",
              scheduled: true,
              lastSuccessAt: ago(2),
              locations: ["s3"],
            },
            {
              serviceId: "b",
              serviceName: "postgres",
              projectId: "p",
              state: "failed",
              scheduled: true,
              lastSuccessAt: ago(72),
              locations: ["s3"],
              failedAt: ago(1),
            },
            {
              serviceId: "c",
              serviceName: "redis",
              projectId: "p",
              state: "none",
              scheduled: false,
            },
          ],
        },
      })
    )
    await page.goto("/")
    const card = page.getByRole("region", { name: "Backups" })
    await expect(card.getByRole("listitem")).toHaveText([
      /Cluster snapshot.*5h ago.*S3 upload failed/,
      /postgres.*3d ago.*Failed 1h ago/,
      "1 service up to date",
      "1 service never backed up",
    ])
    await expect(page.getByText("Backups need attention")).toBeVisible()
    await expect(card.getByText("No backup schedule")).toBeHidden()
    await card.getByRole("link", { name: "Settings" }).click()
    await expect(page).toHaveURL(/\/settings#backups$/)
  })

  test("activity is exactly as tall as the nodes, however long it is", async ({
    page,
  }) => {
    await page.setViewportSize({ width: 1440, height: 900 })
    await page.route("**/api/v1/audit-logs**", (route) =>
      route.fulfill({
        json: Array.from({ length: 30 }, (_, i) => ({
          id: `aud-${i}`,
          actor: { id: "u", name: "operator", email: "" },
          action: "deploy_service",
          targetType: "service",
          targetId: "s",
          targetName: "storefront-api",
          ipAddress: "",
          timestamp: new Date(Date.now() - i * 3_600_000).toISOString(),
        })),
      })
    )
    await page.goto("/")
    const activity = page.getByRole("region", { name: "Recent activity" })
    await expect(activity.getByRole("listitem")).toHaveCount(20)
    const panel = await activity.locator("> div").last().boundingBox()
    const nodes = await page
      .getByRole("region", { name: /^Nodes/ })
      .locator("> div")
      .last()
      .boundingBox()
    expect(panel!.y).toBeCloseTo(nodes!.y, 0)
    expect(panel!.height).toBeCloseTo(nodes!.height, 0)
  })

  test("says so when no backup schedule is set", async ({ page }) => {
    await page.goto("/")
    const card = page.getByRole("region", { name: "Backups" })
    await expect(card).toContainText("No backup schedule is set")
    await expect(card).toContainText("Never")
  })

  test("navigates to Projects via the sidebar and lists the mocked project", async ({
    page,
  }) => {
    await page.goto("/dashboard")
    await page.getByRole("link", { name: "Projects" }).first().click()
    await expect(page).toHaveURL(/\/projects$/)
    await expect(page.getByText(MOCK_PROJECT.name).first()).toBeVisible()
  })

  test("navigates to Nodes via the sidebar and lists the mocked node", async ({
    page,
  }) => {
    await page.goto("/dashboard")
    await page.getByRole("link", { name: "Nodes" }).first().click()
    await expect(page).toHaveURL(/\/nodes$/)
    await expect(page.getByText(MOCK_NODE.name).first()).toBeVisible()
  })

  test("opens the profile page from the user menu route", async ({ page }) => {
    await page.goto("/profile")
    await expect(page).toHaveURL(/\/profile$/)
  })

  test("opens settings without crashing", async ({ page }) => {
    await page.goto("/settings")
    await expect(page).toHaveURL(/\/settings$/)
  })

  test("opens audit logs without crashing", async ({ page }) => {
    await page.goto("/audit-logs")
    await expect(page).toHaveURL(/\/audit-logs$/)
  })
})
