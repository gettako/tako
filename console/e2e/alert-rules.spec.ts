import { expect, test } from "@playwright/test"

import { mockApi } from "./fixtures/mock-api"

test("changes alert rules and shows what fired and what was not delivered", async ({
  page,
}) => {
  await mockApi(page, { authenticated: true })
  const alerts = {
    firing: [],
    rules: [
      {
        id: "node_disk",
        enabled: true,
        threshold: 85,
        minutes: 5,
        firing: ["alpha"],
        lastFiredAt: new Date().toISOString(),
        lastTarget: "alpha",
      },
      {
        id: "node_offline",
        enabled: true,
        minutes: 5,
        firing: [],
        lastFiredAt: new Date(Date.now() - 7_200_000).toISOString(),
        lastTarget: "beta",
      },
      { id: "backup_failed", enabled: true, firing: [] },
    ],
    deliveryFailures: [
      {
        channel: "Discord",
        title: "Disk on node alpha is at 91%",
        error: "HTTP 404",
        failedAt: new Date().toISOString(),
      },
    ],
  }
  await page.route("**/api/v1/alerts", (route) =>
    route.fulfill({ json: alerts })
  )
  let sent: unknown
  await page.route("**/api/v1/alerts/rules", (route) => {
    sent = route.request().postDataJSON()
    alerts.rules[0].threshold = 70
    alerts.rules[2].enabled = false
    return route.fulfill({ json: alerts })
  })

  await page.goto("/settings#notifications")
  await expect(page.getByText("Firing: alpha")).toBeVisible()
  await expect(page.getByText("Last fired 2h ago, beta")).toBeVisible()
  await expect(page.getByText("Never fired")).toBeVisible()
  await expect(page.getByText(/Discord did not take.*HTTP 404/)).toBeVisible()

  await page
    .getByRole("spinbutton", { name: "Node disk is full: threshold" })
    .fill("70")
  await page.getByRole("checkbox", { name: /Backup failed/ }).uncheck()
  await page.getByRole("button", { name: "Save alert rules" }).click()
  await expect(
    page.getByRole("button", { name: "Alert rules saved" })
  ).toBeVisible()
  expect(sent).toEqual({
    rules: [
      { id: "node_disk", enabled: true, threshold: 70, minutes: 5 },
      { id: "node_offline", enabled: true, minutes: 5 },
      { id: "backup_failed", enabled: false },
    ],
  })
})
