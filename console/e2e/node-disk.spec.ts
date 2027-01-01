import { expect, test, type Page } from "@playwright/test"

import { mockApi, MOCK_NODE, MOCK_USER } from "./fixtures/mock-api"

const GB = 1024 ** 3

async function openNode(page: Page, role = "admin") {
  await mockApi(page, { authenticated: true })
  await page.route("**/api/v1/auth/me", (route) =>
    route.fulfill({
      json: { authenticated: true, user: { ...MOCK_USER, role } },
    })
  )
  const node = {
    ...MOCK_NODE,
    diskTotalGb: 40,
    usage: { ...MOCK_NODE.usage, diskUsedGb: 30, diskTotalGb: 40 },
  }
  await page.route("**/api/v1/nodes", (route) =>
    route.fulfill({ json: [node] })
  )
  await page.route(`**/api/v1/nodes/${node.id}`, (route) =>
    route.fulfill({ json: node })
  )
  await page.route("**/api/v1/events/nodes", (route) =>
    route.fulfill({
      contentType: "text/event-stream",
      body: `event: snapshot\ndata: ${JSON.stringify([node])}\n\n`,
    })
  )
  const disk = {
    images: 6 * GB,
    containers: 2048,
    volumes: 3.5 * GB,
    buildCache: 14 * GB,
    logs: 5 * GB,
    prunable: 12 * GB,
  }
  await page.route("**/api/v1/nodes/*/disk-usage", (route) =>
    route.fulfill({ json: disk })
  )
  const pruned: unknown[] = []
  await page.route("**/api/v1/nodes/*/prune", (route) => {
    pruned.push(route.request().postDataJSON())
    disk.buildCache -= disk.prunable
    disk.prunable = 0
    return route.fulfill({ json: { spaceReclaimedBytes: 12 * GB } })
  })
  return pruned
}

const dockerUsage = (page: Page) =>
  page.getByRole("button", { name: "What Docker uses" })

test("the disk of a node is split, and a large build cache can be pruned", async ({
  page,
}) => {
  const pruned = await openNode(page)
  await page.goto(`/nodes/${MOCK_NODE.id}`)
  await expect(page.getByText("Build Cache", { exact: true })).toHaveCount(0)
  const popover = page.getByRole("dialog", { name: "What Docker Uses" })
  await dockerUsage(page).press("Enter")
  await expect(popover.locator("dl > div")).toHaveText([
    "Build Cache14 GB",
    "Images6 GB",
    "Container Logs5 GB",
    "Volumes3.5 GB",
    "Containers2 KB",
  ])
  await page.keyboard.press("Escape")
  await expect(popover).toHaveCount(0)
  await expect(dockerUsage(page)).toBeFocused()

  await expect(
    page.getByRole("region", { name: "Container logs" })
  ).toContainText("take 5 GB of this disk")

  const warning = page.getByRole("region", { name: "Build cache" })
  await expect(warning).toContainText("would free 12 GB")
  await warning.getByRole("button", { name: "Prune Docker Cache" }).click()
  await page
    .getByRole("dialog")
    .getByRole("button", { name: "Prune", exact: true })
    .click()
  await expect(warning).toHaveCount(0)
  await dockerUsage(page).click()
  await expect(
    popover.locator("dl > div").filter({ hasText: "Build Cache" })
  ).toContainText("2 GB")
  expect(pruned).toEqual([{ pruneBuildCache: true }])
})

test("a member sees the warning without the prune", async ({ page }) => {
  await openNode(page, "member")
  await page.goto(`/nodes/${MOCK_NODE.id}`)
  const warning = page.getByRole("region", { name: "Build cache" })
  await expect(warning).toBeVisible()
  await expect(warning.getByRole("button")).toHaveCount(0)
})

test("a node that cannot measure its disk says why", async ({ page }) => {
  await openNode(page)
  await page.route("**/api/v1/nodes/*/disk-usage", (route) =>
    route.fulfill({
      status: 502,
      json: { error: "the agent is too old for this, update the node first" },
    })
  )
  await page.goto(`/nodes/${MOCK_NODE.id}`)
  await page
    .getByRole("button", { name: "What Docker uses, not measured" })
    .click()
  await expect(page.getByText(/Docker data not measured/)).toContainText(
    "update the node first"
  )
  await expect(page.getByText("Build Cache")).toHaveCount(0)
})

test("logs that were not measured are left out", async ({ page }) => {
  await openNode(page)
  await page.route("**/api/v1/nodes/*/disk-usage", (route) =>
    route.fulfill({
      json: {
        images: GB,
        containers: 0,
        volumes: 0,
        buildCache: 0,
        logs: -1,
        prunable: 0,
      },
    })
  )
  await page.goto(`/nodes/${MOCK_NODE.id}`)
  await dockerUsage(page).click()
  await expect(page.getByText("Build Cache")).toBeVisible()
  await expect(page.getByText("Container Logs")).toHaveCount(0)
})
