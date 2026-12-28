import { expect, test } from "@playwright/test"

import { mockApi, MOCK_PROJECT, MOCK_SERVICE } from "./fixtures/mock-api"

const settings = `/projects/${MOCK_PROJECT.id}/services/${MOCK_SERVICE.id}?tab=settings&section=backups`
const api = `**/api/v1/services/${MOCK_SERVICE.id}/backup`

test("names what a restore overwrites and shows how it ends (#546)", async ({
  page,
}) => {
  await mockApi(page, { authenticated: true })
  const restores: Record<string, unknown>[] = []
  let sent: unknown
  await page.route(`${api}/history`, (route) =>
    route.fulfill({
      json: {
        backups: [
          {
            id: "sb-1",
            startedAt: "2026-12-28T02:00:00Z",
            status: "completed",
            sizeBytes: 5_242_880,
          },
          {
            id: "sb-0",
            startedAt: "2026-12-27T02:00:00Z",
            status: "failed",
            sizeBytes: 0,
            error: "the postgres dump is empty",
          },
        ],
        restores,
      },
    })
  )
  await page.route(`${api}/sb-1/restore`, (route, request) => {
    if (request.method() === "GET") {
      return route.fulfill({
        json: { service: "store", database: "shop", newService: true },
      })
    }
    sent = request.postDataJSON()
    restores.unshift({
      id: "sr-1",
      backupId: "sb-1",
      serviceId: MOCK_SERVICE.id,
      serviceName: "store",
      database: "shop",
      status: "running",
      step: "Replacing the data",
      startedAt: "2026-12-29T08:00:00Z",
    })
    return route.fulfill({ status: 202, json: restores[0] })
  })

  await page.goto(settings)
  await expect(
    page.getByText("Failed: the postgres dump is empty")
  ).toBeVisible()
  const restore = page.getByRole("button", { name: "Restore", exact: true })
  await expect(restore).toHaveCount(1)
  await restore.click()

  const dialog = page.getByRole("dialog")
  await expect(dialog).toContainText(
    "This overwrites the database shop of store."
  )
  const go = dialog.getByRole("button", { name: "Overwrite and restore" })
  await expect(go).toBeDisabled()

  await dialog.getByRole("button", { name: "New service" }).click()
  await expect(dialog).toContainText("store is not touched")
  await expect(
    dialog.getByRole("button", { name: "Create and restore" })
  ).toBeEnabled()

  await dialog.getByRole("button", { name: "This service" }).click()
  await dialog.getByLabel("Type the service name to confirm").fill("store")
  await go.click()
  await expect(dialog).toBeHidden()
  expect(sent).toEqual({ into: "same", service: "store", database: "shop" })

  await expect(
    page.getByText("Restoring into store: Replacing the data")
  ).toBeVisible()
  await expect(restore).toBeDisabled()

  Object.assign(restores[0], {
    status: "failed",
    error: "ERROR: syntax error. The data of store was not changed.",
  })
  await expect(page.getByRole("alert").first()).toContainText(
    "The data of store was not changed."
  )
  await expect(restore).toBeEnabled()
})

test("a backup that does not fit cannot be restored (#546)", async ({
  page,
}) => {
  await mockApi(page, { authenticated: true })
  await page.route(`${api}/history`, (route) =>
    route.fulfill({
      json: {
        backups: [
          {
            id: "sb-1",
            startedAt: "2026-12-28T02:00:00Z",
            status: "completed",
            sizeBytes: 100,
          },
        ],
        restores: [],
      },
    })
  )
  await page.route(`${api}/sb-1/restore`, (route) =>
    route.fulfill({
      status: 409,
      json: {
        error: "this is a backup of postgres and the service runs mysql",
      },
    })
  )
  await page.goto(settings)
  await page.getByRole("button", { name: "Restore", exact: true }).click()
  const dialog = page.getByRole("dialog")
  await expect(dialog.getByRole("alert")).toContainText(
    "the service runs mysql"
  )
  await expect(
    dialog.getByRole("button", { name: "Overwrite and restore" })
  ).toBeDisabled()
})
