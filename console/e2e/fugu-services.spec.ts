import { expect, test, type Page } from "@playwright/test"

import {
  MOCK_PROJECT,
  MOCK_SERVICE,
  MOCK_USER,
  mockApi,
} from "./fixtures/mock-api"

const SHOTS = process.env.SHOTS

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
        { serviceId: MOCK_SERVICE.id, mode, installed: true },
        { serviceId: "bare", mode: "off", installed: false },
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
  await expect(panel.getByRole("button")).toHaveCount(0)
})
