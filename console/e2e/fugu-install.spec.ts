import { expect, test } from "@playwright/test"

import { mockApi, MOCK_NODE } from "./fixtures/mock-api"

for (const { memoryUsedMb, warns } of [
  { memoryUsedMb: 16000, warns: true },
  { memoryUsedMb: 4096, warns: false },
]) {
  test(`installing Fugu ${warns ? "warns" : "does not warn"} with ${memoryUsedMb} of 16384 MB in use`, async ({
    page,
  }) => {
    await mockApi(page, { authenticated: true })
    const node = {
      ...MOCK_NODE,
      usage: { ...MOCK_NODE.usage, memoryUsedMb },
    }
    let installed = false
    await page.route("**/api/v1/nodes", (route) =>
      route.fulfill({ json: [node] })
    )
    await page.route(`**/api/v1/nodes/${node.id}`, (route) =>
      route.fulfill({ json: node })
    )
    await page.route(`**/api/v1/nodes/${node.id}/fugu`, (route) => {
      if (route.request().method() === "POST") installed = true
      return route.fulfill({
        json: {
          installed,
          applying: false,
          queued: false,
          removing: false,
          error: "",
          usage: {},
          rules: {},
        },
      })
    })
    await page.goto(`/nodes/${node.id}`)
    await page.getByRole("button", { name: "Fugu", exact: true }).click()
    await page.getByRole("button", { name: "Install Fugu" }).click()

    const dialog = page.getByRole("dialog")
    await expect(dialog.getByText("Install Fugu on")).toBeVisible()
    await expect(dialog.getByText("Fugu needs at least 512 MB")).toHaveCount(
      warns ? 1 : 0
    )
    // It is the choice of the person, so the warning does not stop it.
    await dialog.getByRole("button", { name: "Install Fugu" }).click()
    await expect(page.getByText("Running")).toBeVisible()
  })
}

test("a failed installation says why and can be tried again", async ({
  page,
}) => {
  await mockApi(page, { authenticated: true })
  const why = "Fugu was not installed: Fugu: could not download it"
  let error = ""
  await page.route("**/api/v1/nodes", (route) =>
    route.fulfill({ json: [MOCK_NODE] })
  )
  await page.route(`**/api/v1/nodes/${MOCK_NODE.id}`, (route) =>
    route.fulfill({ json: MOCK_NODE })
  )
  await page.route(`**/api/v1/nodes/${MOCK_NODE.id}/fugu`, (route) => {
    if (route.request().method() === "POST") error = why
    return route.fulfill({
      json: {
        installed: false,
        applying: false,
        queued: false,
        removing: false,
        error,
        usage: {},
        rules: {},
      },
    })
  })
  await page.goto(`/nodes/${MOCK_NODE.id}?tab=fugu`)
  await page.getByRole("button", { name: "Install Fugu" }).click()
  await page
    .getByRole("dialog")
    .getByRole("button", { name: "Install Fugu" })
    .click()
  await expect(page.getByText(why)).toBeVisible()
  await expect(page.getByText("Not installed", { exact: true })).toBeVisible()
  await expect(
    page.getByRole("main").getByRole("button", { name: "Install Fugu" })
  ).toBeEnabled()
})

test("a rise in what CrowdSec used can be read from the chart", async ({
  page,
}) => {
  await mockApi(page, { authenticated: true })
  await page.route("**/api/v1/nodes", (route) =>
    route.fulfill({ json: [MOCK_NODE] })
  )
  await page.route(`**/api/v1/nodes/${MOCK_NODE.id}`, (route) =>
    route.fulfill({ json: MOCK_NODE })
  )
  const usage = (cpuPercent: number, memoryUsedMb: number) => ({
    cpuPercent,
    memoryUsedMb,
  })
  await page.route(`**/api/v1/nodes/${MOCK_NODE.id}/fugu`, (route) =>
    route.fulfill({
      json: {
        installed: true,
        applying: false,
        error: "",
        usage: { fugu: usage(0.1, 3), crowdsec: usage(0.4, 105) },
        rules: {},
      },
    })
  )
  await page.route(`**/api/v1/nodes/${MOCK_NODE.id}/fugu/usage`, (route) =>
    route.fulfill({
      json: [0, 1, 2].map((i) => ({
        at: new Date(Date.now() - (3 - i) * 300_000).toISOString(),
        fugu: usage(1, 3),
        crowdsec: i === 1 ? usage(87.5, 310) : usage(0.4, 105),
      })),
    })
  )
  await page.goto(`/nodes/${MOCK_NODE.id}?tab=fugu`)
  await expect(page.getByText("CrowdSec 0.4%")).toBeVisible()
  const charts = page.getByRole("region", { name: "Usage", exact: true })
  await charts.locator("svg").first().hover()
  await expect(charts.getByText("CrowdSec 87.5%")).toBeVisible()
  await expect(page.getByText("CrowdSec 310 MB")).toBeVisible()
})

test("the usage of Fugu shows soon after it started", async ({ page }) => {
  await mockApi(page, { authenticated: true })
  const crowdsec = { cpuPercent: 0.4, memoryUsedMb: 105 }
  let asked = 0
  await page.route("**/api/v1/nodes", (route) =>
    route.fulfill({ json: [MOCK_NODE] })
  )
  await page.route(`**/api/v1/nodes/${MOCK_NODE.id}`, (route) =>
    route.fulfill({ json: MOCK_NODE })
  )
  // CrowdSec starts first, so its figures are there before those of Fugu.
  await page.route(`**/api/v1/nodes/${MOCK_NODE.id}/fugu`, (route) =>
    route.fulfill({
      json: {
        installed: true,
        applying: false,
        error: "",
        usage:
          asked++ === 0
            ? { crowdsec }
            : { crowdsec, fugu: { cpuPercent: 0, memoryUsedMb: 0 } },
        rules: {},
      },
    })
  )
  await page.goto(`/nodes/${MOCK_NODE.id}?tab=fugu`)
  await expect(page.getByText("Unknown")).toHaveCount(2)
  await expect(page.getByText("< 1 MB")).toBeVisible({ timeout: 10_000 })
  await expect(page.getByText("Unknown")).toHaveCount(0)
  await expect(page.getByText("The chart starts in a few minutes")).toHaveCount(
    2
  )
})
