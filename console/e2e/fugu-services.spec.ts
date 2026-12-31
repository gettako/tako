import { expect, test, type Page } from "@playwright/test"

import {
  MOCK_PROJECT,
  MOCK_SERVICE,
  MOCK_USER,
  mockApi,
} from "./fixtures/mock-api"

const SHOTS = process.env.SHOTS

const HOUR = 3_600_000

async function mockModes(page: Page, role = "admin") {
  await mockApi(page, { authenticated: true })
  await page.route("**/api/v1/auth/me", (route) =>
    route.fulfill({
      json: { authenticated: true, user: { ...MOCK_USER, role } },
    })
  )
  const bare = { ...MOCK_SERVICE, id: "bare", name: "blog" }
  await page.route("**/api/v1/services", (route) =>
    route.fulfill({ json: [MOCK_SERVICE, bare] })
  )
  let mode = "block"
  const saved: Record<string, unknown>[] = []
  await page.route("**/api/v1/fugu/services", (route) =>
    route.fulfill({
      json: [
        {
          serviceId: MOCK_SERVICE.id,
          mode,
          installed: true,
          attacks: 1240,
          lastAttack: new Date(Date.now() - 2 * HOUR).toISOString(),
        },
        { serviceId: "bare", mode: "off", installed: false, attacks: 0 },
      ],
    })
  )
  await page.route(`**/api/v1/services/${MOCK_SERVICE.id}/fugu`, (route) => {
    if (route.request().method() === "PUT") {
      saved.push(route.request().postDataJSON())
      mode = String(saved.at(-1)?.mode)
    }
    return route.fulfill({
      json: {
        mode,
        profile: "strict",
        failClosed: true,
        ban: "4h",
        exclusions: [{ path: "/a", rule: "native_rule:942100" }],
        node: {
          installed: true,
          applying: false,
          queued: false,
          removing: false,
          error: "",
          usage: {},
          rules: {},
        },
        bans: [],
      },
    })
  })
  await page.route("**/api/v1/fugu/pro", (route) =>
    route.fulfill({ json: { installed: false } })
  )
  await page.goto("/fugu?tab=services")
  return saved
}

test("the mode of a service changes in the list, and nothing else does", async ({
  page,
}) => {
  const saved = await mockModes(page)
  if (SHOTS) await page.screenshot({ path: `${SHOTS}/s-first.png` })
  const panel = page.getByRole("region", { name: "Services" })
  const modes = panel.getByRole("group", {
    name: `Mode of ${MOCK_SERVICE.name}`,
  })
  const active = modes.locator("[aria-pressed=true]")
  await expect(active).toHaveText("Block")
  await expect(
    panel.getByRole("link", { name: "Fugu is not on this node" })
  ).toHaveCount(1)

  const dialog = page.getByRole("dialog")
  await modes.getByRole("button", { name: "Off" }).click()
  await expect(dialog).toContainText(
    `Switch Fugu off for ${MOCK_SERVICE.name}?`
  )
  await dialog.getByRole("button", { name: "Cancel" }).click()
  await expect(dialog).toHaveCount(0)
  expect(saved).toEqual([])

  await modes.getByRole("button", { name: "Monitor" }).click()
  await dialog.getByRole("button", { name: "Stop Blocking" }).click()
  await expect(active).toHaveText("Monitor")
  expect(saved).toEqual([
    {
      mode: "monitor",
      profile: "strict",
      failClosed: true,
      ban: "4h",
      exclusions: [{ path: "/a", rule: "native_rule:942100" }],
    },
  ])
  await expect(
    panel.getByRole("link", { name: MOCK_SERVICE.name })
  ).toHaveAttribute(
    "href",
    new RegExp(
      `^/projects/${MOCK_PROJECT.id}/services/${MOCK_SERVICE.id}/?\\?tab=fugu$`
    )
  )
  if (SHOTS) {
    await expect(dialog).toHaveCount(0)
    await page.screenshot({ path: `${SHOTS}/s-light.png` })
    await page.emulateMedia({ colorScheme: "dark" })
    await page.setViewportSize({ width: 375, height: 700 })
    await page.waitForTimeout(300)
    await page.screenshot({ path: `${SHOTS}/s-phone.png` })
  }
})

test("a member sees the modes and cannot change them", async ({ page }) => {
  await mockModes(page, "member")
  const panel = page.getByRole("region", { name: "Services" })
  await expect(panel.getByRole("cell", { name: "Block" })).toBeVisible()
  await expect(panel.getByRole("cell").getByRole("button")).toHaveCount(0)
  await expect(panel.getByRole("checkbox")).toHaveCount(0)
})

test("the figures and the search choose the services", async ({ page }) => {
  await mockModes(page)
  const panel = page.getByRole("region", { name: "Services" })
  const rows = panel.getByRole("row")
  await expect(rows).toHaveCount(3)
  await expect(rows.nth(1)).toContainText("1,240")
  await expect(rows.nth(1)).toContainText("2h ago")
  await expect(rows.nth(2)).toContainText("Not checked")

  const missing = panel.getByRole("button", { name: "1 No Fugu on the node" })
  await missing.click()
  await expect(missing).toHaveAttribute("aria-pressed", "true")
  await expect(rows).toHaveCount(2)
  await expect(rows.nth(1)).toContainText("blog")
  await missing.click()
  await expect(rows).toHaveCount(3)

  await panel.getByRole("searchbox").fill("STOREFRONT")
  await panel.getByRole("button", { name: "0 Monitor or Off" }).click()
  await expect(panel.getByText("No matching services")).toBeVisible()
  await panel.getByRole("button", { name: "Reset Filters" }).click()
  await expect(rows).toHaveCount(3)
})

test("several services change at once, and one that fails is named", async ({
  page,
}) => {
  await mockApi(page, { authenticated: true })
  const modes: Record<string, string> = {
    api: "block",
    blog: "monitor",
    shop: "block",
    web: "off",
  }
  await page.route("**/api/v1/services", (route) =>
    route.fulfill({
      json: Object.keys(modes).map((id) => ({ ...MOCK_SERVICE, id, name: id })),
    })
  )
  await page.route("**/api/v1/fugu/services", (route) =>
    route.fulfill({
      json: Object.entries(modes).map(([serviceId, mode]) => ({
        serviceId,
        mode,
        installed: true,
        attacks: 3,
      })),
    })
  )
  const saved: string[] = []
  await page.route("**/api/v1/services/*/fugu", (route) => {
    const id = route.request().url().split("/").at(-2)!
    if (route.request().method() === "PUT") {
      if (id === "shop") {
        return route.fulfill({ status: 500, json: { error: "disk is full" } })
      }
      modes[id] = route.request().postDataJSON().mode
      saved.push(id)
    }
    return route.fulfill({
      json: {
        mode: modes[id],
        profile: "standard",
        failClosed: false,
        ban: "",
        exclusions: [],
        node: {},
        bans: [],
      },
    })
  })
  await page.route("**/api/v1/fugu/pro", (route) =>
    route.fulfill({ json: { installed: false } })
  )
  await page.goto("/fugu?tab=services")
  const panel = page.getByRole("region", { name: "Services" })
  await panel.getByRole("checkbox", { name: "Choose all services" }).check()

  // What a filter hides is left out.
  await panel.getByRole("searchbox").fill("shop")
  await expect(
    panel.getByRole("button", { name: "Change Mode of 1" })
  ).toBeVisible()
  await panel.getByRole("searchbox").fill("")

  await panel.getByRole("button", { name: "Change Mode of 4" }).click()
  await page.getByRole("menuitem", { name: "Monitor" }).click()
  const dialog = page.getByRole("dialog")
  await expect(dialog).toContainText("Stop blocking on 2 services?")
  await expect(dialog).toContainText("This is for api and shop.")
  if (SHOTS) await page.screenshot({ path: `${SHOTS}/s-many.png` })
  await dialog.getByRole("button", { name: "Stop Blocking" }).click()
  await expect(panel.getByRole("alert")).toHaveText(
    "Could not change the mode of shop: disk is full"
  )
  expect(saved).toEqual(["api", "web"]) // blog has it already
  await expect(
    panel
      .getByRole("group", { name: "Mode of api" })
      .locator("[aria-pressed=true]")
  ).toHaveText("Monitor")
})
