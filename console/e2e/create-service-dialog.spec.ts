import { expect, test, type Page } from "@playwright/test"

import {
  mockApi,
  MOCK_NODE,
  MOCK_PROJECT,
  MOCK_SERVICE,
} from "./fixtures/mock-api"

const FRESH = {
  ...MOCK_SERVICE,
  id: "service-fresh",
  name: "nginx",
  slug: "nginx",
  type: "image",
  image: "nginx:alpine",
  repository: "",
  status: "not_deployed",
  ports: null,
  domains: [],
  lastDeployment: undefined,
}
const SECOND_NODE = { ...MOCK_NODE, id: "node-2", name: "tako-worker" }

/** Services the server holds, with the requests that changed them. */
async function services(page: Page, list: object[]) {
  const sent: { method: string; path: string; body: unknown }[] = []
  await page.route("**/api/v1/nodes", (route) =>
    route.fulfill({ json: [MOCK_NODE, SECOND_NODE] })
  )
  await page.route("**/api/v1/events/nodes", (route) =>
    route.fulfill({
      contentType: "text/event-stream",
      body: `event: snapshot\ndata: ${JSON.stringify([MOCK_NODE, SECOND_NODE])}\n\n`,
    })
  )
  await page.route(/\/api\/v1\/services(\/[^/?]+)?(\/deploy)?$/, (route) => {
    const request = route.request()
    const path = new URL(request.url()).pathname
    if (request.method() === "GET") {
      return route.fulfill({
        json: path.endsWith("/services") ? list : list.at(-1),
      })
    }
    sent.push({ method: request.method(), path, body: request.postDataJSON() })
    if (request.method() === "POST" && path.endsWith("/services")) {
      list.push(FRESH)
      return route.fulfill({ status: 201, json: FRESH })
    }
    return route.fulfill({ json: FRESH })
  })
  return sent
}

test.describe("Create Service dialog", () => {
  test.beforeEach(async ({ page }) => {
    await mockApi(page, { authenticated: true })
    await page.route(`**/api/v1/projects/${MOCK_PROJECT.id}`, (route) =>
      route.fulfill({ json: MOCK_PROJECT })
    )
  })

  async function open(page: Page) {
    await page.goto(`/projects/${MOCK_PROJECT.id}`)
    await page.getByRole("button", { name: "Select service type" }).click()
    await page.getByRole("menuitem", { name: /Container image/i }).click()
    return page.getByRole("dialog")
  }

  // #396
  test("Compose comes from GitHub or a public URL, not from a template", async ({
    page,
  }) => {
    const dialog = await open(page)
    await dialog.getByRole("tab", { name: "Compose" }).click()
    await expect(dialog.getByText("Create Docker Compose stack")).toBeVisible()
    const sources = dialog.getByRole("group", { name: "Source method" })
    await expect(sources.getByRole("button")).toHaveText([
      "GitHub",
      "Public URL",
    ])
    await expect(dialog.getByText(/template/i)).toHaveCount(0)
  })

  // #397
  test("only the mandatory fields are asked for", async ({ page }) => {
    const dialog = await open(page)
    await expect(dialog.getByRole("textbox")).toHaveCount(2)
    for (const gone of [/Advanced/, /Domain/, /Environment/, /Port/, /CPU l/]) {
      await expect(dialog.getByText(gone)).toHaveCount(0)
    }
    await expect(dialog.getByRole("button", { name: /Deploy/ })).toHaveCount(0)
    await dialog.getByRole("button", { name: "Create service" }).click()
    await expect(
      dialog.getByText("Container image reference is required.")
    ).toBeVisible()
  })

  // #397
  test("create opens the detail page and deploys nothing", async ({ page }) => {
    const sent = await services(page, [])
    const dialog = await open(page)
    await dialog
      .getByPlaceholder("vaultwarden/server:latest")
      .fill("nginx:alpine")
    await dialog.getByRole("button", { name: /tako-worker/ }).click()
    await dialog.getByRole("button", { name: "Create service" }).click()

    await page.waitForURL(
      `**/projects/${MOCK_PROJECT.id}/services/${FRESH.id}**`
    )
    await expect(
      page.getByText("not deployed", { exact: true }).first()
    ).toBeVisible()
    for (const name of ["Start service", "Stop service", "Restart"]) {
      await expect(page.getByRole("button", { name })).toHaveCount(0)
    }
    expect(sent).toEqual([
      {
        method: "POST",
        path: "/api/v1/services",
        body: {
          projectId: MOCK_PROJECT.id,
          nodeId: "node-2",
          name: "nginx",
          slug: "nginx",
          type: "image",
          repository: "",
          branch: "",
          image: "nginx:alpine",
          publishToHost: false,
        },
      },
    ])

    await page.getByRole("button", { name: "Deploy now" }).click()
    await expect.poll(() => sent.length).toBe(2)
    expect(sent[1].path).toBe(`/api/v1/services/${FRESH.id}/deploy`)
  })

  // #397
  test("the node and the app port are set before the first deploy", async ({
    page,
  }) => {
    const sent = await services(page, [FRESH])
    await page.goto(
      `/projects/${MOCK_PROJECT.id}/services/${FRESH.id}?tab=settings`
    )
    await page.getByRole("combobox", { name: "Target node" }).click()
    await page.getByRole("option", { name: /tako-worker/ }).click()
    await page.getByRole("button", { name: "Save changes" }).click()
    await expect.poll(() => sent.length).toBe(1)
    expect(sent[0].body).toMatchObject({ nodeId: "node-2" })

    await page
      .getByRole("button", { name: /Domains & ports/ })
      .first()
      .click()
    const appPort = page.getByLabel("App port")
    await appPort.fill("3000")
    await page
      .locator("form")
      .filter({ has: appPort })
      .getByRole("button", { name: "Save", exact: true })
      .click()
    await expect.poll(() => sent.length).toBe(2)
    expect(sent[1].body).toEqual({ ports: [3000] })
  })

  test("a deployed service keeps its buttons and has no node choice", async ({
    page,
  }) => {
    await services(page, [MOCK_SERVICE])
    await page.goto(
      `/projects/${MOCK_PROJECT.id}/services/${MOCK_SERVICE.id}?tab=settings`
    )
    await expect(page.getByRole("button", { name: "Restart" })).toBeVisible()
    await expect(page.getByText(/^Target node: /)).toBeVisible()
    await expect(
      page.getByRole("combobox", { name: "Target node" })
    ).toHaveCount(0)
  })

  test("a name already taken on the node keeps the form open with the reason", async ({
    page,
  }) => {
    const error = 'The name "web" is already used on this node by project Shop.'
    await page.route("**/api/v1/services", (route) =>
      route.request().method() === "POST"
        ? route.fulfill({ status: 409, json: { error } })
        : route.fulfill({ json: [] })
    )
    const dialog = await open(page)
    await dialog
      .getByPlaceholder("vaultwarden/server:latest")
      .fill("nginx:alpine")
    await dialog.getByPlaceholder("e.g. auth-gateway").fill("web")
    await dialog.locator('button[type="submit"]').click()
    await expect(dialog.getByRole("alert")).toHaveText(error)
    await expect(dialog.getByPlaceholder("e.g. auth-gateway")).toHaveValue(
      "web"
    )
  })
})
