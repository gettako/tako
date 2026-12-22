import { expect, test } from "@playwright/test"

import { mockApi, MOCK_NODE, MOCK_SERVICE } from "./fixtures/mock-api"

test.describe("Node detail page", () => {
  test("renders node status, hardware info, metrics, containers, and traefik config", async ({
    page,
  }) => {
    await mockApi(page, { authenticated: true })

    await page.route(`**/api/v1/nodes/${MOCK_NODE.id}`, (route) =>
      route.fulfill({
        status: 200,
        contentType: "application/json",
        body: JSON.stringify(MOCK_NODE),
      })
    )

    await page.route(`**/api/v1/nodes/${MOCK_NODE.id}/metrics**`, (route) =>
      route.fulfill({
        status: 200,
        contentType: "application/json",
        body: JSON.stringify([
          {
            timestamp: new Date().toISOString(),
            cpu: 14.5,
            memory: 4096,
            memoryPercent: 25,
            networkRx: 120,
            networkTx: 85,
            disk: 42,
            diskPercent: 21,
          },
        ]),
      })
    )

    await page.route(`**/api/v1/nodes/${MOCK_NODE.id}/traefik**`, (route) =>
      route.fulfill({
        status: 200,
        contentType: "application/json",
        body: JSON.stringify({
          config:
            "http:\n  routers:\n    storefront:\n      rule: Host(`storefront.gettako.dev`)",
        }),
      })
    )

    await page.route(
      `**/api/v1/nodes/${MOCK_NODE.id}/traefik/version`,
      (route) =>
        route.fulfill({
          status: 200,
          contentType: "application/json",
          body: JSON.stringify({ current: "v3.1.0", pinned: "v3.8.3" }),
        })
    )

    const containerName = `tako-app-${MOCK_SERVICE.slug}-abc1234`
    await page.route("**/api/v1/services", (route) =>
      route.fulfill({
        json: [
          {
            ...MOCK_SERVICE,
            containers: [
              {
                name: containerName,
                state: "running",
                restartCount: 0,
                exitCode: 0,
                oomKilled: false,
              },
            ],
          },
        ],
      })
    )

    await page.goto(`/nodes/${MOCK_NODE.id}`)
    await expect(page.getByText(MOCK_NODE.name).first()).toBeVisible()
    await expect(page.getByText(MOCK_NODE.dockerVersion).first()).toBeVisible()
    // Node detail shows the OS logo and the full OS text.
    await expect(
      page.getByRole("img", { name: MOCK_NODE.os }).first()
    ).toBeVisible()
    await expect(
      page.locator("span.font-mono").filter({ hasText: MOCK_NODE.os }).first()
    ).toBeVisible()

    // Nothing on the page is invented or repeated.
    await expect(page.getByText("Agent Report")).toHaveCount(0)
    await expect(page.getByText(/Load Avg/)).toHaveCount(0)
    await expect(page.getByText("mTLS 1.3")).toHaveCount(0)
    await expect(page.getByText("Mount /var/lib/docker")).toHaveCount(0)

    // Switch to Containers tab and verify the reported container appears
    await page.getByRole("button", { name: /Containers/i }).click()
    await expect(page.getByText(containerName).first()).toBeVisible()

    // Switch to Traefik Config tab without crashing
    await page.getByRole("button", { name: /Traefik/i }).click()
    await expect(page.getByText(/Traefik/i).first()).toBeVisible()

    // The upgrade asks first and does not claim latest or zero-downtime.
    let upgrades = 0
    await page.route(
      `**/api/v1/nodes/${MOCK_NODE.id}/traefik/upgrade**`,
      (route) => {
        upgrades++
        return route.fulfill({
          status: 200,
          contentType: "application/json",
          body: "{}",
        })
      }
    )
    await page.getByRole("button", { name: "Upgrade Traefik" }).click()
    const dialog = page.getByRole("dialog")
    await expect(dialog.getByText(/briefly interrupted/)).toBeVisible()
    await expect(
      dialog.getByText(/Running v3\.1\.0, this release pins v3\.8\.3/)
    ).toBeVisible()
    await expect(dialog.getByText(/zero-downtime|latest/i)).toHaveCount(0)
    expect(upgrades).toBe(0)
    await dialog.getByRole("button", { name: "Cancel" }).click()
    expect(upgrades).toBe(0)
  })
})
