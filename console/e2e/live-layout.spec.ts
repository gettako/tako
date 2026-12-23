import { expect, test } from "@playwright/test"

import { mockApi } from "./fixtures/mock-api"

test.describe("Live layout", () => {
  test("the access log is a side panel on wide screens that can be hidden and stays hidden", async ({
    page,
  }) => {
    await page.setViewportSize({ width: 1440, height: 900 })
    await mockApi(page, { authenticated: true })
    await page.goto("/live")

    const log = page.getByText("Traefik access log")
    await expect(log).toBeVisible()
    const map = page.getByRole("button", { name: "Zoom In" })
    const logBox = (await log.boundingBox())!
    const mapBox = (await map.boundingBox())!
    // Beside the map, not under it.
    expect(logBox.x).toBeGreaterThan(mapBox.x)

    await page.getByRole("button", { name: "Hide the access log" }).click()
    await expect(log).toBeHidden()

    await page.reload()
    await expect(
      page.getByRole("button", { name: "Show the access log" })
    ).toBeVisible()
    await expect(page.getByText("Traefik access log")).toBeHidden()

    await page.getByRole("button", { name: "Show the access log" }).click()
    await expect(page.getByText("Traefik access log")).toBeVisible()
  })

  test("the figures keep updating while the log is hidden", async ({
    page,
  }) => {
    await page.setViewportSize({ width: 1440, height: 900 })
    await mockApi(page, { authenticated: true })
    let polls = 0
    await page.route("**/access-logs*", (route) => {
      polls++
      return route.fallback()
    })
    await page.goto("/live")
    await page.getByRole("button", { name: "Hide the access log" }).click()
    await expect(page.getByText("Traefik access log")).toBeHidden()
    const before = polls
    await expect.poll(() => polls, { timeout: 10_000 }).toBeGreaterThan(before)

    await page.getByRole("button", { name: "Pause" }).click()
    await expect(page.getByText("Paused", { exact: true })).toBeVisible()
  })

  test("a node without a position is one collapsed chip that opens on click", async ({
    page,
  }) => {
    await page.setViewportSize({ width: 1440, height: 900 })
    await mockApi(page, { authenticated: true })
    await page.goto("/live")

    const chip = page.getByRole("button", { name: /1 node not on the map/ })
    await expect(chip).toHaveAttribute("aria-expanded", "false")
    await expect(page.getByRole("button", { name: /Place/ })).toHaveCount(0)
    await chip.click()
    await expect(page.getByRole("button", { name: /Place/ })).toBeVisible()
  })

  test("a phone opens on the map", async ({ page }) => {
    await page.setViewportSize({ width: 375, height: 812 })
    await mockApi(page, { authenticated: true })
    await page.goto("/live")
    await expect(page.getByText("Traefik access log")).toBeHidden()
    await page.getByRole("button", { name: "log", exact: true }).click()
    await expect(page.getByText("Traefik access log")).toBeVisible()
  })
})

test("the side panel can be dragged wider, keeps the width, and resets on double click", async ({
  page,
}) => {
  await page.setViewportSize({ width: 1440, height: 900 })
  await mockApi(page, { authenticated: true })
  await page.goto("/live")

  const log = page.getByText("Traefik access log")
  const panel = log.locator(
    "xpath=ancestor::div[contains(@style,'--log-w')][1]"
  )
  const handle = page.getByRole("button", { name: "Resize the access log" })
  const width = async () => Math.round((await panel.boundingBox())!.width)

  expect(await width()).toBe(384)
  const box = (await handle.boundingBox())!
  const y = box.y + box.height / 2
  await page.mouse.move(box.x + box.width / 2, y)
  await page.mouse.down()
  await page.mouse.move(box.x + box.width / 2 - 150, y, { steps: 6 })
  await page.mouse.up()
  expect(await width()).toBeGreaterThan(500)

  await page.reload()
  expect(await width()).toBeGreaterThan(500)

  await handle.dblclick()
  expect(await width()).toBe(384)
})
