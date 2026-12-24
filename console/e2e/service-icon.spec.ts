import { expect, test } from "@playwright/test"

import { mockApi, MOCK_PROJECT, MOCK_SERVICE } from "./fixtures/mock-api"

const PNG = Buffer.from(
  "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNkYPhfDwAChwGA60e6kgAAAABJRU5ErkJggg==",
  "base64"
)

test("shows the favicon, takes an uploaded logo and goes back", async ({
  page,
}) => {
  await mockApi(page, { authenticated: true })
  await page.route(`**/api/v1/projects/${MOCK_PROJECT.id}`, (route) =>
    route.fulfill({ json: MOCK_PROJECT })
  )
  const base = `/api/v1/services/${MOCK_SERVICE.id}/icon`
  const service: Record<string, unknown> = {
    ...MOCK_SERVICE,
    icon: { url: `${base}?v=1`, uploaded: false },
  }
  await page.route("**/api/v1/services", (route) =>
    route.fulfill({ json: [service] })
  )
  await page.route(`**/api/v1/services/${MOCK_SERVICE.id}`, (route) =>
    route.fulfill({ json: service })
  )
  await page.route(`**${base}?v=*`, (route) =>
    route.fulfill({ contentType: "image/png", body: PNG })
  )
  await page.route(`**${base}`, (route) => {
    const uploaded = route.request().method() === "PUT"
    if (uploaded)
      expect(route.request().headers()["content-type"]).toBe("image/png")
    service.icon = { url: `${base}?v=${uploaded ? 2 : 1}`, uploaded }
    return route.fulfill({ json: { icon: service.icon } })
  })
  await page.route(`**${base}/refresh`, (route) =>
    route.fulfill({
      status: 502,
      json: { error: "no icon from app.test: app.test answered HTTP 503" },
    })
  )

  await page.goto(`/projects/${MOCK_PROJECT.id}`)
  await expect(page.locator(`img[src="${base}?v=1"]`).first()).toBeVisible()

  await page.goto(`/projects/${MOCK_PROJECT.id}/services/${MOCK_SERVICE.id}`)
  await page.getByRole("button", { name: "Service Settings" }).click()
  await expect(
    page.getByText("Favicon of the primary domain", { exact: true })
  ).toBeVisible()
  await page.getByRole("button", { name: "Refresh Favicon" }).click()
  await expect(page.getByText(/answered HTTP 503/)).toBeVisible()

  await page
    .getByLabel("Choose a logo")
    .setInputFiles({ name: "logo.png", mimeType: "image/png", buffer: PNG })
  await expect(page.getByText("Uploaded logo")).toBeVisible()
  await expect(page.locator(`img[src="${base}?v=2"]`).first()).toBeVisible()

  await page.getByRole("button", { name: "Use Favicon" }).click()
  await page.getByRole("button", { name: "Remove logo" }).click()
  await expect(
    page.getByText("Favicon of the primary domain", { exact: true })
  ).toBeVisible()
})

test("falls back to the type icon when the image does not load", async ({
  page,
}) => {
  await mockApi(page, { authenticated: true })
  await page.route(`**/api/v1/projects/${MOCK_PROJECT.id}`, (route) =>
    route.fulfill({ json: MOCK_PROJECT })
  )
  const url = `/api/v1/services/${MOCK_SERVICE.id}/icon?v=9`
  await page.route("**/api/v1/services", (route) =>
    route.fulfill({
      json: [{ ...MOCK_SERVICE, icon: { url, uploaded: false } }],
    })
  )
  const failed = page.waitForRequest(`**${url}`)
  await page.route(`**${url}`, (route) => route.fulfill({ status: 404 }))
  await page.goto(`/projects/${MOCK_PROJECT.id}`)
  await failed
  await expect(page.locator(`img[src="${url}"]`)).toHaveCount(0)
  await expect(page.getByText(MOCK_SERVICE.name).first()).toBeVisible()
})

test("serves icons with a sandbox, so an SVG cannot run scripts", async ({
  request,
}) => {
  const res = await request.get("/api/v1/services/any/icon?v=1")
  expect(res.headers()["content-security-policy"]).toBe(
    "default-src 'none'; style-src 'unsafe-inline'; sandbox"
  )
})
