import { expect, test, type Page } from "@playwright/test"

import {
  mockApi,
  MOCK_NODE,
  MOCK_PROJECT,
  MOCK_SERVICE,
} from "./fixtures/mock-api"

const WARNING =
  "Saved, but the node did not update its routes: the agent is offline"
const domain = (name: string, primary: boolean) => ({
  id: `dom-${name}`,
  domain: name,
  ssl: true,
  primary,
  port: 3000,
  path: "/",
  createdAt: "2026-01-01T00:00:00Z",
})

/** A server with one service. It takes domain changes and actions, and refuses anything else. */
async function mockServer(page: Page, status = "running") {
  await mockApi(page, { authenticated: true })
  const state = {
    warning: WARNING as string | undefined,
    // What the action answers, and the status it leaves behind.
    failure: null as { error: string; status: string } | null,
    service: {
      ...MOCK_SERVICE,
      status,
      domainDetails: [
        domain("a.example.com", true),
        domain("b.example.com", false),
      ],
      containers: [{ name: "tako-app-storefront-api", state: "running" }],
    },
  }
  await page.route(`**/api/v1/nodes/${MOCK_NODE.id}`, (route) =>
    route.fulfill({ json: MOCK_NODE })
  )
  await page.route("**/api/v1/services", (route) =>
    route.fulfill({ json: [state.service] })
  )
  await page.route(`**/api/v1/services/${MOCK_SERVICE.id}**`, (route) => {
    const request = route.request()
    if (request.url().endsWith("/fugu")) return route.fallback()
    if (request.method() === "GET")
      return route.fulfill({ json: state.service })
    const body = request.postDataJSON()
    const keys = Object.keys(body ?? {}).join()
    if (request.method() === "PATCH" && keys === "action") {
      if (state.failure) {
        state.service = { ...state.service, status: state.failure.status }
        return route.fulfill({
          status: 502,
          json: { error: state.failure.error },
        })
      }
      const next =
        body.action === "stop"
          ? "stopped"
          : state.service.maintenanceMode
            ? "maintenance"
            : "running"
      state.service = { ...state.service, status: next }
      return route.fulfill({ json: state.service })
    }
    if (request.method() === "PATCH" && keys === "maintenanceMode") {
      state.service = {
        ...state.service,
        maintenanceMode: body.maintenanceMode,
        status: body.maintenanceMode ? "maintenance" : "healthy",
      }
      return route.fulfill({ json: state.service })
    }
    if (request.method() === "PATCH" && keys === "domains") {
      state.service = {
        ...state.service,
        domainDetails: body.domains.map(
          (d: { domain: string; isPrimary: boolean }) =>
            domain(d.domain, d.isPrimary)
        ),
      }
      return route.fulfill({
        json: { ...state.service, warning: state.warning },
      })
    }
    return route.fulfill({ status: 400, json: { error: `refused: ${keys}` } })
  })
  return state
}

const servicePage = `/projects/${MOCK_PROJECT.id}/services/${MOCK_SERVICE.id}`

async function chooseServiceAction(page: Page, name: string) {
  await page.getByRole("button", { name: "More actions" }).click()
  await page.getByRole("menuitem", { name, exact: true }).click()
}

/** Restart and Stop Service ask first. */
async function confirm(page: Page, name: string) {
  const dialog = page.getByRole("dialog")
  await dialog.getByRole("button", { name, exact: true }).click()
  await expect(dialog).toHaveCount(0)
}

async function openDomains(page: Page) {
  await page.goto(servicePage)
  await page.getByRole("button", { name: "Service settings" }).click()
  await page
    .getByRole("button", { name: /Domains & ports/ })
    .first()
    .click()
}

// #257
test("a domain change the node did not apply shows the warning, and a clean one clears it", async ({
  page,
}) => {
  const state = await mockServer(page)
  await openDomains(page)
  await page.getByTitle("Delete Domain").last().click()
  await page
    .getByRole("dialog")
    .getByRole("button", { name: "Delete Domain" })
    .click()
  await expect(page.getByText(WARNING)).toBeVisible()
  expect(state.service.domainDetails).toHaveLength(1)

  state.warning = undefined
  await page.getByRole("button", { name: "Add Domain" }).click()
  const dialog = page.getByRole("dialog")
  await dialog.getByRole("textbox").first().fill("c.example.com")
  await dialog.getByRole("combobox", { name: "Entry point" }).click()
  await page.getByRole("option").first().click()
  await dialog.getByRole("button", { name: "Add Domain" }).click()
  await expect(dialog).toHaveCount(0)
  await expect(page.getByText("c.example.com").first()).toBeVisible()
  await expect(page.getByText(WARNING)).toHaveCount(0)
})

// #401: the compose file is only in the repository, so there is no composeFile.
test("a domain of a Compose stack from a repository targets the chosen service", async ({
  page,
}) => {
  const state = await mockServer(page)
  Object.assign(state.service, {
    type: "docker-compose",
    repository: "https://github.com/acme/league",
    ports: [80],
    composeServices: [
      { name: "app", ports: [80, 8000] },
      { name: "worker", ports: [] },
    ],
  })
  await openDomains(page)
  await page.getByRole("button", { name: "Add Domain" }).click()
  const dialog = page.getByRole("dialog")
  await dialog.getByRole("textbox").first().fill("league.example.com")
  await dialog.getByRole("combobox", { name: "Target container" }).click()
  await expect(page.getByRole("option")).toHaveCount(2)
  await page.getByRole("option", { name: /^app/ }).click()
  await dialog.getByRole("combobox", { name: "Target port" }).click()
  await page.getByRole("option", { name: /8000/ }).click()
  await dialog.getByRole("combobox", { name: "Entry point" }).click()
  await page.getByRole("option").first().click()
  const saved = page.waitForRequest((r) => r.method() === "PATCH")
  await dialog.getByRole("button", { name: "Add Domain" }).click()
  expect((await saved).postDataJSON().domains.at(-1)).toMatchObject({
    domain: "league.example.com",
    port: 8000,
    targetService: "app",
  })
})

// #257
for (const [status, button, error] of [
  ["running", "Restart", "The agent did not restart the service: offline"],
  ["running", "Stop Service", "The agent did not stop the service: offline"],
  ["stopped", "Start Service", "The agent did not start the service: offline"],
]) {
  test(`a refused ${button} shows the reason and keeps the status`, async ({
    page,
  }) => {
    const state = await mockServer(page, status)
    state.failure = { error, status }
    await page.goto(servicePage)
    if (button === "Stop Service") {
      await chooseServiceAction(page, button)
    } else {
      await page.getByRole("button", { name: button, exact: true }).click()
    }
    if (button !== "Start Service") await confirm(page, button)

    await expect(page.getByRole("alert").getByText(error)).toBeVisible()
    if (button === "Stop Service") {
      await page.getByRole("button", { name: "More actions" }).click()
      await expect(page.getByRole("menuitem", { name: button })).toBeVisible()
    } else {
      await expect(
        page.getByRole("button", { name: button, exact: true })
      ).toBeVisible()
    }
  })
}

// #257: the server answers 502 here although the service did stop.
test("a stop that worked only halfway shows the real status", async ({
  page,
}) => {
  const state = await mockServer(page)
  const error =
    "The service is stopped, but its routes are still there: offline"
  state.failure = { error, status: "stopped" }
  await page.goto(servicePage)
  await chooseServiceAction(page, "Stop Service")
  await confirm(page, "Stop Service")
  await expect(page.getByRole("alert").getByText(error)).toBeVisible()
  await expect(
    page.getByRole("button", { name: "Start Service" })
  ).toBeVisible()
})

// #257
test("a refused restart from the node page shows the reason", async ({
  page,
}) => {
  const state = await mockServer(page)
  state.failure = { error: "The agent did not restart it", status: "running" }
  await page.goto(`/nodes/${MOCK_NODE.id}`)
  await page.getByRole("button", { name: /Containers/i }).click()
  await page.getByRole("button", { name: "Restart Service" }).click()
  await page
    .getByRole("dialog")
    .getByRole("button", { name: "Restart" })
    .click()
  await expect(
    page.getByRole("alert").getByText("The agent did not restart it")
  ).toBeVisible()
})

for (const { width, height } of [
  { width: 1440, height: 900 },
  { width: 390, height: 844 },
]) {
  test(`the service header and tabs at ${width}px`, async ({ page }) => {
    await page.setViewportSize({ width, height })
    await mockServer(page)
    await page.goto(servicePage)
    const header = page.locator("header").filter({ hasText: MOCK_SERVICE.name })
    await expect(header.getByRole("button", { name: "Restart" })).toBeVisible()
    const deploy = header.getByRole("button", { name: "Deploy Now" })
    await expect(deploy).toBeVisible()
    await expect(deploy).toHaveClass(/bg-primary/)
    await expect(
      header.getByRole("button", { name: /Start Maintenance|Stop Service/ })
    ).toHaveCount(0)

    const tabs = page.getByRole("navigation", { name: "Service sections" })
    await expect(tabs.getByRole("button").nth(0)).toHaveText("Overview")
    await expect(tabs.getByRole("button").nth(1)).toHaveText("Deployments")
    await expect(tabs.getByRole("button").nth(2)).toHaveText("Logs")
    await expect(tabs.getByRole("button").last()).toHaveText("Service settings")

    await header.getByRole("button", { name: "More actions" }).click()
    const menu = page.getByRole("menu")
    await expect(menu.getByRole("menuitem")).toHaveText([
      "Start Maintenance",
      "Stop Service",
    ])
    await expect(menu.getByRole("separator")).toHaveCount(1)
    await expect(menu.getByRole("menuitem").last()).toHaveClass(
      /text-destructive/
    )
  })
}

// #420: maintenance showed as stopped, and nothing in the console could end it.
test("maintenance has its own state and can be ended", async ({ page }) => {
  await mockServer(page, "healthy")
  await page.goto(`/projects/${MOCK_PROJECT.id}/services/${MOCK_SERVICE.id}`)
  const header = page.locator("header").filter({ hasText: MOCK_SERVICE.name })
  const button = (name: string) =>
    header.getByRole("button", { name, exact: true })

  await chooseServiceAction(page, "Start Maintenance")
  await page
    .getByRole("alertdialog")
    .or(page.getByRole("dialog"))
    .getByRole("button", { name: "Start Maintenance" })
    .click()
  await expect(header.getByText("maintenance", { exact: true })).toBeVisible()

  // The containers still run, so they can be restarted and stopped.
  await button("Restart").click()
  await confirm(page, "Restart")
  await expect(header.getByText("maintenance", { exact: true })).toBeVisible()
  await chooseServiceAction(page, "Stop Service")
  await confirm(page, "Stop Service")
  await expect(header.getByText("stopped", { exact: true })).toBeVisible()
  await button("Start Service").click()
  await expect(header.getByText("maintenance", { exact: true })).toBeVisible()

  await chooseServiceAction(page, "End Maintenance")
  await expect(header.getByText("running", { exact: true })).toBeVisible()
})

test("an admin can create and revoke a maintenance link", async ({ page }) => {
  await mockServer(page)
  const domain = "a.example.com"
  const link = {
    id: "preview-1",
    domain,
    expiresAt: new Date(Date.now() + 6 * 60 * 60 * 1000).toISOString(),
  }
  const url = "https://a.example.com/.tako/bypass#one-time-view"
  let active = false
  await page.route(
    "**/api/v1/services/*/maintenance-bypasses**",
    async (route) => {
      const request = route.request()
      if (request.method() === "GET")
        return route.fulfill({ json: active ? [link] : [] })
      if (request.method() === "POST") {
        expect(request.postDataJSON()).toEqual({ domainId: `dom-${domain}` })
        active = true
        return route.fulfill({ status: 201, json: { ...link, url } })
      }
      expect(request.method()).toBe("DELETE")
      expect(request.url()).toMatch(/\/preview-1$/)
      active = false
      return route.fulfill({ status: 204 })
    }
  )
  await page.goto(`/projects/${MOCK_PROJECT.id}/services/${MOCK_SERVICE.id}`)
  await chooseServiceAction(page, "Start Maintenance")
  await page
    .getByRole("alertdialog")
    .or(page.getByRole("dialog"))
    .getByRole("button", { name: "Start Maintenance" })
    .click()
  await chooseServiceAction(page, "Maintenance Links")
  const dialog = page.getByRole("dialog", { name: "Maintenance Links" })
  await expect(dialog.getByText("No active links.")).toBeVisible()
  await dialog.getByRole("button", { name: "Create Link" }).click()
  await expect(dialog.getByLabel("New link")).toHaveValue(url)
  await expect(dialog.getByRole("link", { name: "Open Link" })).toHaveAttribute(
    "href",
    url
  )
  await expect(dialog.getByText(/\d+m left/)).toBeVisible()
  await dialog.getByRole("button", { name: "Revoke" }).click()
  await page.getByRole("button", { name: "Revoke Link" }).click()
  await expect(dialog.getByText("No active links.")).toBeVisible()
  await expect(dialog.getByLabel("New link")).toHaveCount(0)
})

test("restart and stop do nothing until they are confirmed", async ({
  page,
}) => {
  await mockServer(page)
  const writes: string[] = []
  page.on("request", (request) => {
    if (request.method() !== "GET") writes.push(request.url())
  })
  await page.goto(servicePage)
  const dialog = page.getByRole("dialog")
  await page.getByRole("button", { name: "Restart", exact: true }).click()
  await expect(dialog).toContainText(`Restart ${MOCK_SERVICE.name}?`)
  await dialog.getByRole("button", { name: "Cancel" }).click()
  await expect(dialog).toHaveCount(0)
  await chooseServiceAction(page, "Stop Service")
  await expect(dialog).toContainText(`Stop ${MOCK_SERVICE.name}?`)
  await dialog.getByRole("button", { name: "Cancel" }).click()
  await expect(dialog).toHaveCount(0)
  expect(writes).toEqual([])
})
