import { expect, test, type Page } from "@playwright/test"

import { mockApi, MOCK_NODE, MOCK_USER } from "./fixtures/mock-api"

const NODES = [
  { ...MOCK_NODE, location: "Jakarta, Indonesia" },
  {
    ...MOCK_NODE,
    id: "node-2",
    name: "worker-behind",
    role: "worker",
    ipAddress: "10.0.0.2",
    os: "Debian 13",
    location: "Singapore, Singapore",
    agentVersion: "0.9.0",
    agentBuild: "behind",
    draining: true,
    ingressStatus: "disabled",
    usage: { cpuPercent: 91, memoryUsedMb: 11000, memoryLimitMb: 16384 },
  },
  {
    ...MOCK_NODE,
    id: "node-3",
    name: "worker-offline",
    role: "worker",
    ipAddress: "10.0.0.3",
    status: "offline",
    agentConnected: false,
  },
]

test.beforeEach(async ({ page }) => {
  await mockApi(page, { authenticated: true })
  await page.addInitScript(() =>
    localStorage.setItem("tako_view_mode_nodes", "grid")
  )
  await page.route("**/api/v1/nodes", (route) => route.fulfill({ json: NODES }))
  await page.route("**/api/v1/events/nodes", (route) =>
    route.fulfill({
      contentType: "text/event-stream",
      body: `data: ${JSON.stringify(NODES)}\n\n`,
    })
  )
})

test("a node card keeps rare actions in its menu and needed ones in sight", async ({
  page,
}) => {
  await page.goto("/nodes")
  await expect(page.getByText("8 Cores")).toHaveCount(3)
  await expect(
    page.getByRole("button", { name: "behind master, update" })
  ).toHaveCount(1)
  await expect(page.getByText(/^Agent offline, /)).toHaveCount(1)

  await page.getByRole("button", { name: "Actions for tako-master" }).click()
  await expect(
    page.getByRole("menuitem", { name: "Update node" })
  ).not.toHaveAttribute("aria-disabled", "true")
  await expect(page.getByRole("menuitem", { name: "Remove node" })).toHaveCount(
    0
  )
  await page.keyboard.press("Escape")
  await expect(page.getByRole("menu")).toHaveCount(0)

  await page.getByRole("button", { name: "Actions for worker-offline" }).click()
  await expect(
    page.getByRole("menuitem", { name: "Update node" })
  ).toHaveAttribute("aria-disabled", "true")
  await page.getByRole("menuitem", { name: "Remove node" }).click()
  await expect(page.getByRole("dialog")).toContainText("worker-offline")
  await expect(page).toHaveURL(/\/nodes$/)
})

test("the dashboard shows the node cards without their actions", async ({
  page,
}) => {
  await page.goto("/")
  await expect(page.getByText("behind master")).toHaveCount(1)
  await expect(page.getByText(/^Agent offline, /)).toHaveCount(1)
  await expect(
    page.getByRole("button", { name: /^(Actions for|Update) / })
  ).toHaveCount(0)
})

async function showTable(page: Page) {
  await page.addInitScript(() =>
    localStorage.setItem("tako_view_mode_nodes", "table")
  )
}

test("a node card offers every action in its menu", async ({ page }) => {
  await page.goto("/nodes")
  await page.getByRole("button", { name: "Actions for worker-behind" }).click()
  await expect(page.getByRole("menuitem")).toHaveText([
    "Update node",
    "Edit location",
    "Remove node",
  ])
  await page.getByRole("menuitem", { name: "Edit location" }).click()
  await expect(
    page.getByRole("dialog").getByLabel("Label on the map")
  ).toBeVisible()
})

test("the node table shows the actions as buttons in the row", async ({
  page,
}) => {
  await showTable(page)
  await page.goto("/nodes")
  await expect(
    page.getByRole("button", { name: "Update worker-behind" })
  ).toBeEnabled()
  await expect(
    page.getByRole("button", { name: "Update worker-offline" })
  ).toBeDisabled()
  await expect(
    page.getByRole("button", { name: "Remove tako-master" })
  ).toHaveCount(0)

  await page
    .getByRole("button", { name: "Edit location of worker-behind" })
    .click()
  const dialog = page.getByRole("dialog")
  await expect(dialog.getByLabel("Label on the map")).toBeVisible()
  await page.keyboard.press("Escape")
  await expect(dialog).toHaveCount(0)

  await page.getByRole("button", { name: "Remove worker-offline" }).click()
  await expect(dialog).toContainText("worker-offline")
})

for (const mode of ["grid", "table"]) {
  // The server refuses these actions to a member.
  test(`the ${mode} has no actions for a member`, async ({ page }) => {
    await page.addInitScript(
      (view) => localStorage.setItem("tako_view_mode_nodes", view),
      mode
    )
    await page.route("**/api/v1/auth/me", (route) =>
      route.fulfill({
        json: { authenticated: true, user: { ...MOCK_USER, role: "member" } },
      })
    )
    await page.goto("/nodes")
    await expect(page.getByText("worker-behind")).toBeVisible()
    await expect(page.getByText("behind master")).toBeVisible()
    await expect(
      page.getByRole("button", {
        name: /^(Actions for|Update|Edit location of|Remove) /,
      })
    ).toHaveCount(0)
    await expect(
      page.getByRole("button", { name: "behind master, update" })
    ).toHaveCount(0)
  })
}

for (const view of ["grid", "table"]) {
  test(`a shield tells how Fugu is doing on each node, as a ${view}`, async ({
    page,
  }) => {
    await page.addInitScript(
      (mode) => localStorage.setItem("tako_view_mode_nodes", mode),
      view
    )
    const states = [
      "running",
      "degraded",
      "engine_down",
      "down",
      "applying",
      "unknown",
      undefined,
    ]
    const nodes = states.map((fugu, i) => ({
      ...MOCK_NODE,
      id: `f${i}`,
      name: `node-${i}`,
      fugu,
    }))
    await page.route("**/api/v1/nodes", (route) =>
      route.fulfill({ json: nodes })
    )
    await page.route("**/api/v1/events/nodes", (route) =>
      route.fulfill({
        contentType: "text/event-stream",
        body: `data: ${JSON.stringify(nodes)}\n\n`,
      })
    )
    await page.goto("/nodes")
    await expect(page.getByRole("link", { name: "node-6" })).toBeVisible()
    for (const text of [
      "Fugu WAF is running",
      "Fugu WAF is degraded",
      "Fugu WAF cannot reach CrowdSec",
      "Fugu WAF is down",
      "Fugu WAF is being set up",
      "Fugu WAF state unknown",
    ]) {
      await expect(page.getByText(text)).toHaveCount(1)
    }
    await expect(page.getByText(/^Fugu WAF/)).toHaveCount(6)
    await expect(page.getByRole("columnheader", { name: "WAF" })).toHaveCount(
      view === "table" ? 1 : 0
    )
    // Nothing is pushed out of the page or the table at the usual width of a laptop.
    await expect(
      page.getByRole("button", {
        name: /^(Actions for|Edit location of) node-0$/,
      })
    ).toBeInViewport({ ratio: 1 })
    // A card that still moves into place takes the pointer off the shield.
    await expect(async () => {
      await page.mouse.move(0, 0)
      await page
        .locator("span:has(> .sr-only)", { hasText: "is running" })
        .hover()
      await expect(page.locator("[data-slot=tooltip-content]")).toContainText(
        "Fugu WAF is running",
        { timeout: 1000 }
      )
    }).toPass({ timeout: 10_000 })
  })
}

test("there is no WAF column while no node has Fugu", async ({ page }) => {
  await page.addInitScript(() =>
    localStorage.setItem("tako_view_mode_nodes", "table")
  )
  await page.goto("/nodes")
  await expect(page.getByRole("columnheader", { name: "Status" })).toBeVisible()
  await expect(page.getByRole("columnheader", { name: "WAF" })).toHaveCount(0)
})
