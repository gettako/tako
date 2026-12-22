import { expect, test, type Page } from "@playwright/test"

import {
  mockApi,
  MOCK_NODE,
  MOCK_PROJECT,
  MOCK_SERVICE,
} from "./fixtures/mock-api"

test("shows which services hang off which node, and a broken agent link", async ({
  page,
}) => {
  await mockApi(page, { authenticated: true })
  const worker = (id: string, extra: object = {}) => ({
    ...MOCK_NODE,
    id,
    name: id,
    role: "worker",
    ...extra,
  })
  await page.route("**/api/v1/nodes", (route) =>
    route.fulfill({
      json: [
        MOCK_NODE,
        worker("worker-c"),
        worker("worker-b", {
          status: "offline",
          agentConnected: false,
          lastHeartbeat: new Date(Date.now() - 7_200_000).toISOString(),
        }),
        worker("worker-a", { ingressStatus: "disabled" }),
      ],
    })
  )
  const service = (name: string, nodeId: string, extra: object = {}) => ({
    ...MOCK_SERVICE,
    id: name,
    name,
    slug: name,
    nodeId,
    ...extra,
  })
  await page.route("**/api/v1/services", (route) =>
    route.fulfill({
      json: [
        service("web", MOCK_NODE.id),
        service("api", "worker-b"),
        service("cache", "worker-b", { status: "stopped" }),
        service("queue", "worker-c"),
        service("lost", "gone"),
      ],
    })
  )

  await page.goto("/nodes")
  await page.getByRole("button", { name: "Topology" }).click()

  const broken = page.getByRole("region", { name: "worker-b" })
  await expect(broken.getByRole("listitem")).toHaveText([
    /api/,
    /cache.*stopped/,
  ])
  await expect(page.getByText("Offline, seen 2h ago")).toBeVisible()
  await expect(page.getByRole("region", { name: "worker-a" })).toContainText(
    "No ingress"
  )
  await expect(
    page.getByRole("region", { name: "Services without a node" })
  ).toContainText("lost")

  await broken.getByRole("link", { name: /api/ }).click()
  await expect(page).toHaveURL(
    new RegExp(`/projects/${MOCK_PROJECT.id}/services/api$`)
  )

  // The choice is remembered.
  await page.goto("/nodes")
  await expect(page.getByRole("region", { name: "worker-c" })).toBeVisible()
})

async function openCanvas(page: Page) {
  await mockApi(page, { authenticated: true })
  const worker = (id: string, agentConnected = true) => ({
    ...MOCK_NODE,
    id,
    name: id,
    role: "worker",
    agentConnected,
  })
  await page.route("**/api/v1/nodes", (route) =>
    route.fulfill({
      json: [MOCK_NODE, worker("worker-a"), worker("worker-b", false)],
    })
  )
  await page.route("**/api/v1/services", (route) =>
    route.fulfill({
      json: [{ ...MOCK_SERVICE, id: "api", name: "api", nodeId: "worker-a" }],
    })
  )
  await page.goto("/nodes")
  await page.getByRole("button", { name: "Topology" }).click()
  await expect(page.getByRole("region", { name: "worker-a" })).toBeVisible()
}

const place = async (page: Page, name: string) =>
  (await page.getByRole("region", { name }).boundingBox())!

test("cards can be rearranged and stay where they were put", async ({
  page,
}) => {
  await openCanvas(page)
  const line = page.getByTestId("topology-canvas").locator("svg path").first()
  const master = await place(page, MOCK_NODE.name)
  const before = await place(page, "worker-a")
  const pathBefore = await line.getAttribute("d")
  expect(before.x).toBeGreaterThan(master.x + master.width)

  // Starting on a link drags the card and does not follow the link.
  const link = (await page
    .getByRole("region", { name: "worker-a" })
    .getByRole("link", { name: /api/ })
    .boundingBox())!
  await page.mouse.move(link.x + 5, link.y + 5)
  await page.mouse.down()
  await page.mouse.move(link.x + 45, link.y + 65, { steps: 4 })
  await page.mouse.up()
  const after = await place(page, "worker-a")
  expect(after.x - before.x).toBeCloseTo(40, 0)
  expect(after.y - before.y).toBeCloseTo(60, 0)
  expect(await line.getAttribute("d")).not.toBe(pathBefore)
  await expect(page).toHaveURL(/\/nodes$/)
  expect((await place(page, MOCK_NODE.name)).x).toBeCloseTo(master.x, 0)

  const offset = async () => {
    const [m, w] = [
      await place(page, MOCK_NODE.name),
      await place(page, "worker-a"),
    ]
    return Math.round((w.y - m.y) / (m.width / 320))
  }
  const arranged = await offset()
  await page.reload()
  await expect(page.getByRole("region", { name: "worker-a" })).toBeVisible()
  expect(Math.abs((await offset()) - arranged)).toBeLessThanOrEqual(1)

  await page.getByRole("button", { name: "Reset layout" }).click()
  await expect.poll(offset).toBe(0)
  await expect(
    page.getByRole("button", { name: "Reset layout" })
  ).toBeDisabled()
})

test("the canvas pans, zooms and fits", async ({ page }) => {
  await openCanvas(page)
  const canvas = (await page.getByTestId("topology-canvas").boundingBox())!
  const before = await place(page, "worker-a")

  const empty = { x: canvas.x + 20, y: canvas.y + canvas.height - 20 }
  await page.mouse.move(empty.x, empty.y)
  await page.mouse.down()
  await page.mouse.move(empty.x + 50, empty.y - 30, { steps: 3 })
  await page.mouse.up()
  const panned = await place(page, "worker-a")
  expect(panned.x - before.x).toBeCloseTo(50, 0)
  expect(panned.y - before.y).toBeCloseTo(-30, 0)

  const scroll = await page.evaluate(() => window.scrollY)
  await page.mouse.wheel(0, -200)
  await expect
    .poll(async () => (await place(page, "worker-a")).width)
    .toBeGreaterThan(panned.width * 1.2)
  expect(await page.evaluate(() => window.scrollY)).toBe(scroll)

  await page.getByRole("button", { name: "Fit to screen" }).click()
  for (const name of [MOCK_NODE.name, "worker-a", "worker-b"]) {
    const card = await place(page, name)
    expect(card.x).toBeGreaterThanOrEqual(canvas.x)
    expect(card.x + card.width).toBeLessThanOrEqual(canvas.x + canvas.width)
  }
})

test("only a live link has a pulse, and none with reduced motion", async ({
  page,
}) => {
  await openCanvas(page)
  const pulse = page.getByTestId("topology-canvas").locator(".tk-heartbeat")
  await expect(pulse).toHaveCount(1)
  await expect(pulse).toHaveCSS("animation-name", "tk-heartbeat")
  await page.emulateMedia({ reducedMotion: "reduce" })
  await expect(pulse).toHaveCSS("display", "none")
})

test("a phone pinches to zoom, with the workers below the master", async ({
  page,
}) => {
  await page.setViewportSize({ width: 375, height: 812 })
  await openCanvas(page)
  const master = await place(page, MOCK_NODE.name)
  const before = await place(page, "worker-a")
  expect(before.y).toBeGreaterThan(master.y + master.height)
  expect(before.x + before.width).toBeLessThanOrEqual(375)

  const touch = await page.context().newCDPSession(page)
  const canvas = (await page.getByTestId("topology-canvas").boundingBox())!
  const y = canvas.y + 150
  const fingers = (gap: number) => [
    { x: 187 - gap, y, id: 0 },
    { x: 187 + gap, y, id: 1 },
  ]
  await touch.send("Input.dispatchTouchEvent", {
    type: "touchStart",
    touchPoints: fingers(40),
  })
  for (const gap of [50, 60]) {
    await touch.send("Input.dispatchTouchEvent", {
      type: "touchMove",
      touchPoints: fingers(gap),
    })
  }
  await touch.send("Input.dispatchTouchEvent", {
    type: "touchEnd",
    touchPoints: [],
  })
  await expect
    .poll(async () => (await place(page, "worker-a")).width / before.width)
    .toBeCloseTo(1.5, 1)
})
