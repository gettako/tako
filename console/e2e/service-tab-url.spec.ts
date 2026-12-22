import { expect, test, type Page } from "@playwright/test"

import { mockApi, MOCK_PROJECT, MOCK_SERVICE } from "./fixtures/mock-api"

const SERVICE_URL = `/projects/${MOCK_PROJECT.id}/services/${MOCK_SERVICE.id}`

const tabs = (page: Page) => page.getByLabel("Service sections")
const activeTab = (page: Page) => tabs(page).locator("[aria-current=true]")
const sections = (page: Page) =>
  page.getByRole("navigation", { name: "Service settings sections" })
const generalSection = (page: Page) =>
  page.getByRole("heading", { name: "General Service Settings" })
const params = (page: Page) => new URL(page.url()).search

async function mockService(page: Page) {
  await mockApi(page)
  await page.route(
    `**/api/v1/services/${MOCK_SERVICE.id}/container-logs?**`,
    (route) => route.fulfill({ json: { logs: "" } })
  )
  for (const path of [
    "deployments?**",
    `services/${MOCK_SERVICE.id}/crons`,
    `services/${MOCK_SERVICE.id}/volume-backups`,
    `services/${MOCK_SERVICE.id}/volume-backups/configs`,
  ]) {
    await page.route(`**/api/v1/${path}`, (route) =>
      route.fulfill({ json: [] })
    )
  }
  await page.routeWebSocket(/\/terminal\?/, () => {})
}

// #372: the tab lived only in React state, so a reload went back to the overview.
test("a link to a service tab opens that tab", async ({ page }) => {
  await mockService(page)
  for (const [tab, label] of [
    ["deployments", "Deployments"],
    ["terminal", "Terminal"],
    ["logs", "Logs"],
    ["crons", "Cron Jobs"],
    ["volume-backups", "Volume Backups"],
    ["settings", "Service Settings"],
  ]) {
    await page.goto(`${SERVICE_URL}?tab=${tab}`)
    await expect(activeTab(page)).toHaveText(label)
  }
  await page.reload()
  await expect(activeTab(page)).toHaveText("Service Settings")
})

test("a link to a settings section opens that section", async ({ page }) => {
  await mockService(page)
  await page.goto(`${SERVICE_URL}?tab=settings&section=health`)
  const health = page.getByRole("heading", { name: /Health Check Probes/ })
  await expect(health).toBeVisible()
  await page.reload()
  await expect(health).toBeVisible()
})

test("tabs and sections change the address, and Back and Forward follow it", async ({
  page,
}) => {
  await mockService(page)
  await page.goto(SERVICE_URL)
  await expect(activeTab(page)).toHaveText("Overview")

  await tabs(page).getByRole("button", { name: "Logs" }).click()
  await expect.poll(() => params(page)).toBe("?tab=logs")
  await tabs(page).getByRole("button", { name: "Service Settings" }).click()
  await expect.poll(() => params(page)).toBe("?tab=settings")
  await sections(page)
    .getByRole("button", { name: /^Danger Zone/ })
    .click()
  await expect.poll(() => params(page)).toBe("?tab=settings&section=danger")
  const danger = page.getByRole("button", { name: "Delete Service" })
  await expect(danger).toBeVisible()

  await page.goBack()
  await expect(danger).toBeHidden()
  await expect(activeTab(page)).toHaveText("Service Settings")
  await page.goBack()
  await expect(activeTab(page)).toHaveText("Logs")
  await page.goBack()
  await expect(activeTab(page)).toHaveText("Overview")
  expect(params(page)).toBe("")
  await page.goForward()
  await expect(activeTab(page)).toHaveText("Logs")

  // A section belongs to the settings tab, so leaving the tab drops it.
  await page.goto(`${SERVICE_URL}?tab=settings&section=danger`)
  await tabs(page).getByRole("button", { name: "Overview" }).click()
  await expect.poll(() => params(page)).toBe("")
})

test("an unknown tab or section falls back to the default", async ({
  page,
}) => {
  await mockService(page)
  // config exists for Compose services only.
  for (const tab of ["nope", "config"]) {
    await page.goto(`${SERVICE_URL}?tab=${tab}`)
    await expect(activeTab(page)).toHaveText("Overview")
  }
  await page.goto(`${SERVICE_URL}?tab=settings&section=nope`)
  await expect(generalSection(page)).toBeVisible()
})

test("a Compose service has a config tab and no limits section", async ({
  page,
}) => {
  await mockService(page)
  await page.route("**/api/v1/services", (route) =>
    route.fulfill({ json: [{ ...MOCK_SERVICE, type: "compose" }] })
  )
  await page.goto(`${SERVICE_URL}?tab=config`)
  await expect(activeTab(page)).toHaveText("Docker Compose")
  await page.goto(`${SERVICE_URL}?tab=settings&section=specs`)
  await expect(generalSection(page)).toBeVisible()
})

// Links inside the console change the address without a popstate event.
test("a link to the same service without a tab opens the overview", async ({
  page,
}) => {
  await mockService(page)
  await page.goto(`${SERVICE_URL}?tab=logs`)
  await expect(activeTab(page)).toHaveText("Logs")
  await page.keyboard.press("ControlOrMeta+k")
  await page.getByRole("option", { name: MOCK_SERVICE.name }).first().click()
  await expect.poll(() => params(page)).toBe("")
  await expect(activeTab(page)).toHaveText("Overview")
})
