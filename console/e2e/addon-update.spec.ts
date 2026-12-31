import { expect, test, type Page } from "@playwright/test"

import { MOCK_NODE, MOCK_USER, mockApi } from "./fixtures/mock-api"

const BUILD = "5350215e6502b2c8b29a93c1521db2e100279e3f"
const NEXT = "a4f44d15f0e1cadcf7526ad1317f54872900b021"

interface Update {
  build?: string
  available: boolean
  checking: boolean
  updating: boolean
  error?: string
}

const OLD: Update = {
  build: BUILD,
  available: true,
  checking: false,
  updating: false,
}

/** Fugu on a node and Tako Pro. An update ends as `after` says. */
async function mockAddons(
  page: Page,
  { update = OLD as Update | null, after = OLD, role = "admin" } = {}
) {
  await mockApi(page, { authenticated: true })
  await page.route("**/api/v1/auth/me", (route) =>
    route.fulfill({
      json: { authenticated: true, user: { ...MOCK_USER, role } },
    })
  )
  const node = { ...MOCK_NODE, fugu: "running" }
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
  const calls: string[] = []
  let now = update
  const answer = (path: string, state: object) =>
    page.route(new RegExp(`/api/v1${path}(/update)?$`), (route) => {
      const url = new URL(route.request().url())
      if (route.request().method() === "POST") {
        calls.push(url.pathname)
        now = { ...OLD, updating: true }
      } else if (now?.updating) {
        const shown = now
        now = after
        return route.fulfill({ json: { ...state, update: shown } })
      }
      return route.fulfill({ json: { ...state, ...(now && { update: now }) } })
    })
  const state = { installed: true, applying: false, error: "" }
  await answer(`/nodes/${node.id}/fugu`, {
    ...state,
    queued: false,
    removing: false,
    health: "running",
    usage: { fugu: { cpuPercent: 1, memoryUsedMb: 3 } },
    rules: {},
  })
  await answer("/fugu/pro", {
    ...state,
    available: true,
    installationId: "0123456789abcdef0123456789abcdef",
    status: { phase: "none", pro: false, nodesInUse: 1 },
  })
  return calls
}

for (const { name, path, api } of [
  {
    name: "Fugu",
    path: `/nodes/${MOCK_NODE.id}?tab=fugu`,
    api: `/api/v1/nodes/${MOCK_NODE.id}/fugu/update`,
  },
  {
    name: "Tako Pro",
    path: "/settings#tako-pro",
    api: "/api/v1/fugu/pro/update",
  },
]) {
  test(`${name} is updated after a question`, async ({ page }) => {
    const calls = await mockAddons(page, {
      after: { ...OLD, build: NEXT, available: false },
    })
    await page.goto(path)
    const main = page.getByRole("main")
    await expect(main.getByText("Update available")).toBeVisible()
    await expect(main.getByText("5350215")).toBeVisible()

    await main.getByRole("button", { name: `Update ${name}` }).click()
    expect(calls).toEqual([])
    await page
      .getByRole("dialog")
      .getByRole("button", { name: `Update ${name}` })
      .click()
    await expect(main.getByText("Updating...")).toBeVisible()
    await expect(
      main.getByRole("button", { name: `Uninstall ${name}` })
    ).toBeDisabled()
    await expect(main.getByText("a4f44d1")).toBeVisible()
    await expect(main.getByText("Update available")).toHaveCount(0)
    expect(calls).toEqual([api])
  })

  test(`a failed update of ${name} says why`, async ({ page }) => {
    const error = "The update failed: could not download it"
    await mockAddons(page, { after: { ...OLD, error } })
    await page.goto(path)
    const main = page.getByRole("main")
    await main.getByRole("button", { name: `Update ${name}` }).click()
    await page
      .getByRole("dialog")
      .getByRole("button", { name: `Update ${name}` })
      .click()
    await expect(main.getByText(error)).toBeVisible()
    await expect(main.getByText("5350215")).toBeVisible()
    await expect(
      main.getByRole("button", { name: `Update ${name}` })
    ).toBeEnabled()
  })

  test(`a release shows no update of ${name}`, async ({ page }) => {
    await mockAddons(page, { update: null })
    await page.goto(path)
    const main = page.getByRole("main")
    await expect(
      main.getByRole("button", { name: `Uninstall ${name}` })
    ).toBeVisible()
    await expect(main.getByText("5350215")).toHaveCount(0)
    await expect(main.getByText("Update available")).toHaveCount(0)
  })
}

test("only an admin gets the button", async ({ page }) => {
  await mockAddons(page, { role: "member" })
  await page.goto(`/nodes/${MOCK_NODE.id}?tab=fugu`)
  await expect(page.getByText("Update available")).toBeVisible()
  await expect(page.getByRole("button", { name: "Update Fugu" })).toHaveCount(0)
})

test("the Fugu page leads to the nodes with an older Fugu", async ({
  page,
}) => {
  await mockAddons(page)
  await page.goto("/fugu?tab=services")
  const main = page.getByRole("main")
  await expect(main.getByText("Update available")).toBeVisible()
  await main.getByRole("link", { name: MOCK_NODE.name }).click()
  await expect(page.getByRole("button", { name: "Update Fugu" })).toBeVisible()
})
