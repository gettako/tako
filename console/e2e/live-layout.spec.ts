import { expect, test } from "@playwright/test"

import { mockApi, MOCK_NODE } from "./fixtures/mock-api"

test.describe("Live layout", () => {
  test("the access log is under the map, can be hidden and stays hidden", async ({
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
    expect(logBox.y).toBeGreaterThan(mapBox.y)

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
    let streams = 0
    await page.route("**/events/access-logs*", (route) => {
      streams++
      return route.fallback()
    })
    await page.goto("/live")
    await page.getByRole("button", { name: "Hide the access log" }).click()
    await expect(page.getByText("Traefik access log")).toBeHidden()
    // The mocked stream ends at once, so one that is still read opens again.
    const before = streams
    await expect
      .poll(() => streams, { timeout: 10_000 })
      .toBeGreaterThan(before)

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
    await page.getByRole("button", { name: "Log", exact: true }).click()
    await expect(page.getByText("Traefik access log")).toBeVisible()
  })
})

test("the log can be dragged taller, keeps the height, and resets on double click", async ({
  page,
}) => {
  await page.setViewportSize({ width: 1440, height: 900 })
  await mockApi(page, { authenticated: true })
  await page.goto("/live")

  const log = page.getByRole("region", { name: "Access log" })
  const handle = page.getByRole("button", { name: "Resize the access log" })
  const height = async () => Math.round((await log.boundingBox())!.height)

  expect(await height()).toBe(208)
  const box = (await handle.boundingBox())!
  const x = box.x + box.width / 2
  const y = box.y + box.height / 2
  await page.mouse.move(x, y)
  await page.mouse.down()
  await page.mouse.move(x, y - 150, { steps: 6 })
  await page.mouse.up()
  expect(await height()).toBe(358)

  await page.reload()
  await expect.poll(height).toBe(358)
  await handle.press("ArrowDown")
  await expect.poll(height).toBe(334)

  await handle.dblclick()
  await expect.poll(height).toBe(208)
})

test.describe("Access log", () => {
  const second = {
    ...MOCK_NODE,
    id: "node-2",
    name: "worker-1",
    role: "worker",
    ipAddress: "198.51.100.7",
  }
  const request = (n: number, more = {}) => ({
    id: `r${n}`,
    timestamp: new Date(Date.now() - (60 - n) * 1000).toISOString(),
    clientIp: "203.0.113.50",
    method: "GET",
    path: `/page-${n}`,
    statusCode: 200,
    durationMs: 12,
    nodeId: MOCK_NODE.id,
    nodeName: MOCK_NODE.name,
    ...more,
  })
  let rows: ReturnType<typeof request>[]

  test.beforeEach(async ({ page }) => {
    rows = Array.from({ length: 30 }, (_, n) => request(n))
    rows[28] = request(28, { statusCode: 502, method: "POST" })
    rows[29] = request(29, { nodeId: "node-2", nodeName: "worker-1" })
    const nodes = [MOCK_NODE, second]
    await mockApi(page, { authenticated: true })
    await page.route("**/api/v1/nodes", (r) => r.fulfill({ json: nodes }))
    await page.route("**/api/v1/events/nodes", (r) =>
      r.fulfill({
        contentType: "text/event-stream",
        body: `event: snapshot\ndata: ${JSON.stringify(nodes)}\n\n`,
      })
    )
    await page.route("**/events/access-logs*", (r) =>
      r.fulfill({
        contentType: "text/event-stream",
        body: `event: snapshot\ndata: ${JSON.stringify(rows)}\n\n`,
      })
    )
  })

  test("filters by status and by node, and searching keeps the node", async ({
    page,
  }) => {
    await page.setViewportSize({ width: 1440, height: 900 })
    await page.goto("/live")
    const log = page.getByRole("region", { name: "Access log" })
    const items = log.getByRole("listitem")
    await expect(items).toHaveCount(30)

    await log.getByRole("button", { name: /^Filter/ }).click()
    await page.getByRole("button", { name: "5xx" }).click()
    await expect(items).toHaveCount(1)
    await expect(items).toContainText("/page-28")
    await page
      .getByRole("group", { name: "Status" })
      .getByRole("button", { name: "All" })
      .click()
    await page.keyboard.press("Escape")

    await log.getByRole("button", { name: "worker-1" }).click()
    await expect(items).toHaveCount(1)
    await log.getByRole("textbox", { name: "Search requests" }).click()
    await expect(items).toHaveCount(1)
    await log.getByRole("button", { name: /Show all nodes/ }).click()
    await expect(items).toHaveCount(30)
  })

  test("follows new requests until someone scrolls up", async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 900 })
    await page.goto("/live")
    const log = page.getByRole("region", { name: "Access log" })
    await expect(log.getByText("/page-29")).toBeInViewport()

    rows = [...rows, request(30)]
    await expect(log.getByText("/page-30")).toBeInViewport({ timeout: 8000 })

    await log.getByRole("list").hover()
    await page.mouse.wheel(0, -2000)
    await expect(log.getByText("/page-0", { exact: true })).toBeInViewport()
    rows = [...rows, request(31)]
    await expect(log.getByText("/page-31")).toBeAttached({ timeout: 8000 })
    await expect(log.getByText("/page-0", { exact: true })).toBeInViewport()
  })

  test("the node list has the address on the left and the role on the right", async ({
    page,
  }) => {
    await page.setViewportSize({ width: 1440, height: 900 })
    await page.goto("/live")
    await page.getByRole("combobox").click()
    const edges = async (name: string, ip: string, role: string) => {
      const option = page.getByRole("option", { name: new RegExp(name) })
      const address = (await option.getByText(ip).boundingBox())!
      const badge = (await option
        .getByText(role, { exact: true })
        .boundingBox())!
      return [Math.round(address.x), Math.round(badge.x + badge.width)]
    }
    const master = await edges(MOCK_NODE.name, MOCK_NODE.ipAddress, "master")
    const worker = await edges("worker-1", "198.51.100.7", "worker")
    expect(worker).toEqual(master)
  })
})
