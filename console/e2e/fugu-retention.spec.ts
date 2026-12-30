import { expect, test, type Page } from "@playwright/test"

import { mockApi } from "./fixtures/mock-api"

const event = {
  seq: 1,
  id: "01TEST",
  serviceId: "s",
  serviceName: "Shop",
  projectId: "p",
  at: new Date().toISOString(),
  action: "blocked",
  clientIp: "192.0.2.7",
  method: "GET",
  host: "shop.example.com",
  path: "/.env",
  rules: [],
}

async function openFugu(page: Page) {
  await mockApi(page, { authenticated: true })
  let events = [event]
  let eventDays = 14
  const saved: number[] = []
  const asked: string[] = []
  await page.route("**/api/v1/fugu", (route) => {
    if (route.request().method() === "PUT") {
      eventDays = route.request().postDataJSON().eventDays
      saved.push(eventDays)
    }
    return route.fulfill({ json: { inUse: true, eventDays } })
  })
  await page.route("**/api/v1/fugu/pro", (route) =>
    route.fulfill({
      json: {
        available: false,
        installed: false,
        applying: false,
        error: "",
        installationId: "",
      },
    })
  )
  await page.route("**/api/v1/fugu/countries*", (route) =>
    route.fulfill({ json: [] })
  )
  await page.route("**/api/v1/fugu/hours*", (route) =>
    route.fulfill({ json: [] })
  )
  await page.route("**/api/v1/fugu/events*", (route) =>
    route.fulfill({ json: events })
  )
  await page.route("**/api/v1/fugu/events/forget", (route) => {
    asked.push(route.request().postDataJSON().address)
    events = []
    return route.fulfill({
      json: {
        events: 1,
        failed:
          asked.length === 1
            ? [{ node: "worker-1", error: "node is offline" }]
            : [],
      },
    })
  })
  await page.goto("/fugu")
  return { saved, asked }
}

// #548
test("a shorter retention asks first, as it deletes", async ({ page }) => {
  const { saved } = await openFugu(page)
  const choose = async (label: string) => {
    await page.getByRole("combobox", { name: "Keep requests for" }).click()
    await page.getByRole("option", { name: label, exact: true }).click()
  }
  await page.getByRole("button", { name: "Settings", exact: true }).click()
  await choose("30 days")
  await expect.poll(() => saved).toEqual([30])
  await choose("7 days")
  const dialog = page.getByRole("dialog", { name: "Keep caught requests" })
  await expect(dialog).toContainText("older than 7 days")
  await dialog.getByRole("button", { name: "Cancel" }).click()
  await expect(dialog).toBeHidden()
  expect(saved).toEqual([30])
  await choose("7 days")
  await dialog.getByRole("button", { name: "Delete older requests" }).click()
  await expect.poll(() => saved).toEqual([30, 7])
})

test("all from one address can be deleted, and a node that failed is named", async ({
  page,
}) => {
  const { asked } = await openFugu(page)
  await page.getByRole("button", { name: "Inspect" }).click()
  await page
    .getByRole("button", { name: "Delete all from this address" })
    .click()
  await page.getByRole("button", { name: "Delete", exact: true }).click()
  await expect(page.getByText("worker-1 (node is offline)")).toBeVisible()
  await expect(page.getByText("No attacks recorded")).toBeVisible()
  await page.getByRole("button", { name: "Try again" }).click()
  await expect.poll(() => asked).toEqual(["192.0.2.7", "192.0.2.7"])
  await expect(page.getByRole("dialog")).toHaveCount(0)
})

// #525
test("an address can be banned from an event, for a chosen time", async ({
  page,
}) => {
  await openFugu(page)
  const sent: unknown[] = []
  await page.route("**/api/v1/services/*/fugu/bans", (route) => {
    sent.push(route.request().postDataJSON())
    return sent.length === 1
      ? route.fulfill({
          status: 400,
          json: { error: "this service only refuses requests in Block mode" },
        })
      : route.fulfill({ json: { bans: [] } })
  })
  await page.getByRole("button", { name: "Inspect" }).click()
  const dialog = page.getByRole("dialog")
  await dialog.getByRole("button", { name: "Ban this address" }).click()
  await expect(dialog).toContainText("every visitor if it belongs to a CDN")
  await dialog.getByRole("combobox", { name: "Ban for" }).click()
  await page.getByRole("option", { name: "7 days", exact: true }).click()
  await dialog.getByRole("button", { name: "Ban", exact: true }).click()
  await expect(dialog.getByRole("alert")).toContainText("Block mode")
  await dialog.getByRole("button", { name: "Ban", exact: true }).click()
  await expect(page.getByText("Address banned")).toBeVisible()
  expect(sent).toEqual([
    { address: "192.0.2.7", minutes: 10080 },
    { address: "192.0.2.7", minutes: 10080 },
  ])
})
