import { expect, test } from "@playwright/test"

import {
  mockApi,
  MOCK_NODE,
  MOCK_PROJECT,
  MOCK_SERVICE,
} from "./fixtures/mock-api"

test.describe("Per-service Volume Backups tab (#33)", () => {
  test("creates a volume backup plan, triggers backup, and restores with confirmation", async ({
    page,
  }) => {
    await mockApi(page, { authenticated: true })

    const serviceWithVolume = {
      ...MOCK_SERVICE,
      volumes: [
        {
          type: "volume",
          source: "pg-data",
          target: "/var/lib/postgresql/data",
          readOnly: false,
        },
      ],
    }

    const configs: Record<string, unknown>[] = []
    const backups: Record<string, unknown>[] = []
    let restoreCalled = false

    await page.route("**/api/v1/services", (route) =>
      route.fulfill({
        status: 200,
        contentType: "application/json",
        body: JSON.stringify([serviceWithVolume]),
      })
    )
    await page.route(`**/api/v1/nodes/${MOCK_NODE.id}`, (route) =>
      route.fulfill({
        status: 200,
        contentType: "application/json",
        body: JSON.stringify(MOCK_NODE),
      })
    )
    await page.route(
      `**/api/v1/services/${MOCK_SERVICE.id}/volume-backups/configs`,
      async (route, req) => {
        if (req.method() === "POST") {
          const body = req.postDataJSON() as Record<string, unknown>
          const created = {
            id: "vb-cfg-1",
            serviceId: MOCK_SERVICE.id,
            ...body,
            lastBackupAt: "",
            lastBackupStatus: "",
            createdAt: new Date().toISOString(),
            updatedAt: new Date().toISOString(),
          }
          configs.push(created)
          return route.fulfill({
            status: 201,
            contentType: "application/json",
            body: JSON.stringify(created),
          })
        }
        return route.fulfill({
          status: 200,
          contentType: "application/json",
          body: JSON.stringify(configs),
        })
      }
    )
    await page.route(
      `**/api/v1/services/${MOCK_SERVICE.id}/volume-backups/trigger`,
      async (route) => {
        const created = {
          id: "vb-bak-1",
          serviceId: MOCK_SERVICE.id,
          configId: "vb-cfg-1",
          volumeSource: "pg-data",
          volumeTarget: "/var/lib/postgresql/data",
          volumeType: "volume",
          filename: "pg-data-20261217.tar.gz",
          s3Key: "",
          destinationBucketId: "",
          sizeBytes: 1048576,
          checksum: "sha256:abcdef0123456789abcdef",
          status: "completed",
          storageSource: "local",
          createdAt: new Date().toISOString(),
        }
        backups.unshift(created)
        return route.fulfill({
          status: 201,
          contentType: "application/json",
          body: JSON.stringify(created),
        })
      }
    )
    await page.route(
      `**/api/v1/services/${MOCK_SERVICE.id}/volume-backups/vb-bak-1/restore`,
      async (route) => {
        restoreCalled = true
        return route.fulfill({
          status: 200,
          contentType: "application/json",
          body: JSON.stringify(backups[0]),
        })
      }
    )
    await page.route(
      `**/api/v1/services/${MOCK_SERVICE.id}/volume-backups`,
      (route) =>
        route.fulfill({
          status: 200,
          contentType: "application/json",
          body: JSON.stringify(backups),
        })
    )

    await page.goto(`/projects/${MOCK_PROJECT.id}/services/${MOCK_SERVICE.id}`)
    await page.getByRole("button", { name: /^Volume Backups$/i }).click()

    await expect(
      page.getByText("Volume Backup Schedules", { exact: true })
    ).toBeVisible()

    // Create a plan
    await page.getByRole("button", { name: /Add Backup Plan/i }).click()
    const dialog = page.getByRole("dialog")
    await Promise.all([
      page.waitForResponse(
        (res) =>
          res.url().includes("/volume-backups/configs") &&
          res.request().method() === "POST"
      ),
      dialog.getByRole("button", { name: /Create Plan/i }).click(),
    ])

    await expect(page.getByText(/pg-data/).first()).toBeVisible()

    // Trigger Backup Now
    await Promise.all([
      page.waitForResponse(
        (res) =>
          res.url().includes("/volume-backups/trigger") &&
          res.request().method() === "POST"
      ),
      page.getByRole("button", { name: /Backup Now/i }).click(),
    ])

    await expect(page.getByText("pg-data-20261217.tar.gz")).toBeVisible()
    await expect(page.getByText("1.0 MB")).toBeVisible()

    // Restore with confirmation
    await page.getByRole("button", { name: /^Restore$/i }).click()
    const restoreDialog = page.getByRole("dialog")
    await expect(restoreDialog.getByText(/SHA-256 checksum/i)).toBeVisible()

    await Promise.all([
      page.waitForResponse(
        (res) =>
          res.url().includes("/volume-backups/vb-bak-1/restore") &&
          res.request().method() === "POST"
      ),
      restoreDialog.getByRole("button", { name: /Confirm Restore/i }).click(),
    ])

    expect(restoreCalled).toBe(true)
  })
})
