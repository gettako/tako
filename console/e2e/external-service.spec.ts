import { expect, test, type Page } from "@playwright/test"

import {
  MOCK_NODE,
  MOCK_PROJECT,
  MOCK_SERVICE,
  mockApi,
} from "./fixtures/mock-api"

const PANEL = {
  ...MOCK_SERVICE,
  id: "service-panel",
  name: "Hosting panel",
  slug: "hosting-panel",
  type: "external",
  upstream: "https://panel.example.com",
  image: "",
  repository: "",
  status: "healthy",
  ports: null,
  domains: ["panel.test"],
  domainDetails: undefined,
  lastDeployment: undefined,
}
const SECOND_NODE = { ...MOCK_NODE, id: "node-2", name: "tako-worker" }
const REFUSED =
  "this address cannot be used: 127.0.0.1 is the node itself, choose another one"

async function mockExternal(page: Page, list: Record<string, unknown>[]) {
  await mockApi(page, { authenticated: true })
  const sent: { call: string; body: unknown }[] = []
  await page.route(`**/api/v1/projects/${MOCK_PROJECT.id}`, (route) =>
    route.fulfill({ json: MOCK_PROJECT })
  )
  await page.route("**/api/v1/nodes", (route) =>
    route.fulfill({ json: [MOCK_NODE, SECOND_NODE] })
  )
  await page.route("**/api/v1/events/nodes", (route) =>
    route.fulfill({
      contentType: "text/event-stream",
      body: `event: snapshot\ndata: ${JSON.stringify([MOCK_NODE, SECOND_NODE])}\n\n`,
    })
  )
  await page.route(
    /\/api\/v1\/services(\/service-panel(\/upstream)?)?$/,
    (route) => {
      const request = route.request()
      const { pathname } = new URL(request.url())
      if (request.method() === "GET") {
        return route.fulfill({
          json: pathname.endsWith("/services") ? list : list[0],
        })
      }
      const body = request.postDataJSON()
      sent.push({ call: `${request.method()} ${pathname}`, body })
      if (String(body.upstream).includes("localhost")) {
        return route.fulfill({ status: 400, json: { error: REFUSED } })
      }
      if (request.method() === "POST") list.push(PANEL)
      if (request.method() === "PUT") {
        Object.assign(list[0], body)
        return route.fulfill({ json: { ...body, warning: "" } })
      }
      return route.fulfill({ status: 201, json: PANEL })
    }
  )
  return sent
}

test("an external service is connected with an address and a domain", async ({
  page,
}) => {
  const sent = await mockExternal(page, [])
  await page.goto(`/projects/${MOCK_PROJECT.id}`)
  await page.getByRole("button", { name: "Select service type" }).click()
  await page.getByRole("menuitem", { name: /External service/ }).click()
  const dialog = page.getByRole("dialog")
  await expect(dialog.getByText("Connect external service")).toBeVisible()
  await expect(dialog.getByText("Source method")).toHaveCount(0)

  const create = dialog.getByRole("button", { name: "Create Service" })
  const address = dialog.getByLabel("Address")
  await address.fill("panel.example.com")
  await dialog.getByPlaceholder("e.g. auth-gateway").fill("Hosting panel")
  await create.click()
  await expect(dialog.getByText(/Enter an address such as/)).toBeVisible()
  await address.fill("http://localhost.example.com")
  await create.click()
  await expect(dialog.getByRole("alert")).toContainText(REFUSED)
  await address.fill(PANEL.upstream)
  await dialog.getByLabel("Domain").fill("Panel.test")
  await create.click()

  await expect(page).toHaveURL(/service-panel/)
  expect(sent.at(-1)!.body).toMatchObject({
    type: "external",
    upstream: PANEL.upstream,
    domains: ["panel.test"],
    image: "",
    repository: "",
    nodeId: MOCK_NODE.id,
  })
})

test("its page has only what works without containers", async ({ page }) => {
  const list = [{ ...PANEL }] as Record<string, unknown>[]
  const sent = await mockExternal(page, list)
  const url = `/projects/${MOCK_PROJECT.id}/services/${PANEL.id}`
  await page.goto(`${url}?tab=terminal`)
  await expect(
    page.getByText("Runs outside Tako, at https://panel.example.com")
  ).toBeVisible()
  const sections = page.getByRole("navigation", { name: "Service sections" })
  await expect(sections.getByRole("button")).toHaveText([
    "Overview",
    "Service settings",
  ])
  for (const name of ["Deploy Now", "Restart"]) {
    await expect(page.getByRole("button", { name })).toHaveCount(0)
  }
  for (const text of ["CPU allocation", "Current active deployment"]) {
    await expect(page.getByText(text)).toHaveCount(0)
  }

  await sections.getByRole("button", { name: "Service settings" }).click()
  await expect(
    page
      .getByRole("navigation", { name: "Service settings sections" })
      .getByRole("button", {
        name: /General|Domains|Danger|CPU|Health|Backups/,
      })
  ).toHaveCount(3)
  const save = page.getByRole("button", { name: "Save Changes" })
  await expect(save).toBeDisabled()
  const address = page.getByRole("textbox", { name: "Address" })
  await address.fill("http://localhost.example.com")
  await save.click()
  await expect(page.getByText(REFUSED)).toBeVisible()
  await address.fill("http://192.168.1.20:8080")
  await page.getByLabel("Node", { exact: true }).click()
  await page.getByRole("option", { name: /tako-worker/ }).click()
  await expect(page.getByText(/Point the DNS/)).toBeVisible()
  await save.click()
  await expect(page.getByRole("button", { name: "Saved" })).toBeVisible()
  expect(sent.at(-1)).toEqual({
    call: `PUT /api/v1/services/${PANEL.id}/upstream`,
    body: { upstream: "http://192.168.1.20:8080", nodeId: "node-2" },
  })

  await page.goto(`${url}?tab=settings&section=domains`)
  await page.getByRole("button", { name: "Add Domain" }).click()
  const dialog = page.getByRole("dialog")
  await expect(dialog.getByLabel("Path", { exact: true })).toBeVisible()
  await expect(dialog.getByText("Target container")).toHaveCount(0)
  await expect(dialog.getByText("Target port")).toHaveCount(0)
})

test("one that does not answer reads as failed, with the reason", async ({
  page,
}) => {
  const detail = "It answers with 503"
  await mockExternal(page, [
    {
      ...PANEL,
      health: { state: "down", detail, at: new Date().toISOString() },
    },
  ])
  await page.goto(`/projects/${MOCK_PROJECT.id}`)
  await expect(page.getByText(detail)).toBeVisible()
  await expect(page.getByText("failed", { exact: true })).toBeVisible()
  await expect(page.getByRole("button", { name: "Deploy" })).toHaveCount(0)
})
