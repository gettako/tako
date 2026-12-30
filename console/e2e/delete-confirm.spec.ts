import { expect, test, type Page } from "@playwright/test"

import {
  mockApi,
  MOCK_NODE,
  MOCK_PROJECT,
  MOCK_SERVICE,
} from "./fixtures/mock-api"

/** Answers a URL and counts the DELETE requests it gets. */
async function countDeletes(page: Page, url: string, json: unknown = {}) {
  const seen = { deletes: 0 }
  await page.route(url, (route) => {
    if (route.request().method() === "DELETE") {
      seen.deletes++
      return route.fulfill({ json: {} })
    }
    return route.fulfill({ json })
  })
  return seen
}

test.beforeEach(async ({ page }) => {
  await mockApi(page, { authenticated: true })
  page.on("dialog", () => {
    throw new Error("the console opened a dialog of the browser")
  })
})

for (const mode of ["grid", "table"]) {
  test(`deleting a service from the ${mode} asks for its name`, async ({
    page,
  }) => {
    await page.addInitScript(
      (view) => localStorage.setItem("tako_view_mode_services", view),
      mode
    )
    const seen = await countDeletes(
      page,
      `**/api/v1/services/${MOCK_SERVICE.id}`,
      MOCK_SERVICE
    )
    await page.goto(`/projects/${MOCK_PROJECT.id}`)
    const askToDelete = async () => {
      if (mode === "table") {
        return page
          .getByRole("button", { name: `Delete service ${MOCK_SERVICE.name}` })
          .click()
      }
      await page
        .getByRole("button", { name: `Actions for ${MOCK_SERVICE.name}` })
        .click()
      await page.getByRole("menuitem", { name: "Delete service" }).click()
    }
    await askToDelete()
    const dialog = page.getByRole("dialog")
    const confirm = dialog.getByRole("button", { name: "Delete service" })
    await expect(confirm).toBeDisabled()
    await dialog.getByRole("button", { name: "Cancel" }).click()
    await expect(dialog).toHaveCount(0)
    expect(seen.deletes).toBe(0)

    await askToDelete()
    await dialog.getByRole("textbox").fill(MOCK_SERVICE.name)
    await confirm.click()
    await expect(dialog).toHaveCount(0)
    expect(seen.deletes).toBe(1)
  })
}

test("deleting a Traefik file asks in the console", async ({ page }) => {
  const file = (name: string) => ({
    name,
    path: `/etc/traefik/${name}`,
    content: "http: {}",
    size: 8,
    updatedAt: "2026-01-01T00:00:00Z",
  })
  await page.route(`**/api/v1/nodes/${MOCK_NODE.id}/traefik/files`, (route) =>
    route.fulfill({ json: [file("traefik.yml"), file("custom.yml")] })
  )
  const seen = await countDeletes(
    page,
    `**/api/v1/nodes/${MOCK_NODE.id}/traefik/files/custom.yml`,
    file("custom.yml")
  )
  await page.goto(`/nodes/${MOCK_NODE.id}`)
  await page.getByRole("button", { name: "Traefik Config" }).click()
  await page.getByText("custom.yml").hover()
  await page.getByTitle("Delete custom.yml").click()
  const dialog = page.getByRole("dialog")
  await expect(dialog).toContainText("Delete custom.yml?")
  await page.keyboard.press("Escape")
  await expect(dialog).toHaveCount(0)
  expect(seen.deletes).toBe(0)

  await page.getByText("custom.yml").hover()
  await page.getByTitle("Delete custom.yml").click()
  await dialog.getByRole("button", { name: "Delete file" }).click()
  await expect.poll(() => seen.deletes).toBe(1)
})

test("deleting a cron job asks, and a failure is shown on the page", async ({
  page,
}) => {
  const cron = {
    id: "cron-1",
    serviceId: MOCK_SERVICE.id,
    name: "cleanup",
    schedule: "0 * * * *",
    command: "true",
    status: "active",
    createdAt: "2026-01-01T00:00:00Z",
    updatedAt: "2026-01-01T00:00:00Z",
  }
  await page.route(`**/api/v1/services/${MOCK_SERVICE.id}/crons`, (route) =>
    route.fulfill({ json: [cron] })
  )
  let deletes = 0
  await page.route(
    `**/api/v1/services/${MOCK_SERVICE.id}/crons/cron-1`,
    (route) => {
      deletes++
      return route.fulfill({ status: 500, json: { error: "disk full" } })
    }
  )
  await page.goto(
    `/projects/${MOCK_PROJECT.id}/services/${MOCK_SERVICE.id}?tab=crons`
  )
  await page.getByRole("button", { name: "Delete cron job" }).click()
  const dialog = page.getByRole("dialog")
  await expect(dialog).toContainText("Delete cleanup?")
  expect(deletes).toBe(0)
  await dialog.getByRole("button", { name: "Delete cron job" }).click()
  await expect(
    page.getByText("Could not delete the cron job: disk full")
  ).toBeVisible()
})

test("an update during a deployment asks in the console", async ({ page }) => {
  const asked: string[] = []
  await page.route("**/api/v1/system/ota**", (route) => {
    if (route.request().method() !== "POST") return route.fallback()
    asked.push(route.request().postData() ?? "")
    return asked.length === 1
      ? route.fulfill({
          status: 409,
          json: {
            error: "1 deployment(s) still running.",
            code: "deployments_in_progress",
          },
        })
      : route.fulfill({ status: 500, json: { error: "stopped here" } })
  })
  await page.goto("/settings")
  await page.getByRole("button", { name: "Update Tako" }).click()
  await page.getByRole("button", { name: "Start Update" }).click()
  await page
    .getByRole("dialog", { name: "Update anyway?" })
    .getByRole("button", { name: "Update anyway" })
    .click()
  await expect.poll(() => asked.length).toBe(2)
  await expect(page.getByText("stopped here")).toBeVisible()
})
