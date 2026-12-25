import { expect, test, type Page } from "@playwright/test"

import { mockApi, MOCK_SERVICE } from "./fixtures/mock-api"

const deployment = (id: string, status: string) => ({
  id,
  serviceId: MOCK_SERVICE.id,
  serviceName: `service of ${id}`,
  commitHash: "c0ffee1",
  commitMessage: "release",
  branch: "main",
  author: "budi",
  status,
  url: "",
  steps: [],
  durationMs: 0,
  startedAt: "2026-01-01T00:00:00Z",
  createdAt: "2026-01-01T00:00:00Z",
})

/** A stream that stays open, and that the test sends events on. */
async function openStream(page: Page) {
  await page.addInitScript(() => {
    class FakeEventSource extends EventTarget {
      static CLOSED = 2
      readyState = 1
      constructor(url: string) {
        super()
        const name = url.includes("/events/nodes") ? "stream" : "accessLog"
        Object.assign(window, { [name]: this })
      }
      close() {}
    }
    Object.assign(window, { EventSource: FakeEventSource })
  })
  return (name: string) =>
    page.evaluate((type) => {
      const { stream } = window as unknown as { stream: EventTarget }
      stream.dispatchEvent(new MessageEvent(type, { data: "{}" }))
    }, name)
}

function setVisibility(page: Page, state: string) {
  return page.evaluate((value) => {
    Object.defineProperty(document, "visibilityState", {
      value,
      configurable: true,
    })
    document.dispatchEvent(new Event("visibilitychange"))
  }, state)
}

// #428: about ten requests a minute from every idle tab, some for data that nothing showed.
test("an idle tab asks for nothing until the server announces a change", async ({
  page,
}) => {
  await page.clock.install()
  await mockApi(page)
  const send = await openStream(page)
  let asked: string[] = []
  page.on("request", (request) => {
    const { pathname } = new URL(request.url())
    if (pathname.startsWith("/api/v1/")) asked.push(pathname.slice(7))
  })
  await page.goto("/projects")
  await expect(page.getByText("Projects").first()).toBeVisible()
  await page.waitForLoadState("networkidle")
  expect(asked).not.toContain("/audit-logs")

  asked = []
  await page.clock.runFor(120_000)
  expect(asked).toEqual([])

  await send("changed")
  await page.clock.runFor(1000)
  await expect
    .poll(() => asked.toSorted())
    .toEqual(["/deployments/queue", "/services"])

  asked = []
  await setVisibility(page, "hidden")
  await send("services")
  await page.clock.runFor(60_000)
  expect(asked).toEqual([])
  await setVisibility(page, "visible")
  await page.clock.runFor(1000)
  await expect.poll(() => asked).toContain("/services")
})

// #427: a finished deployment left the queue and showed up nowhere.
test("a deployment that ends moves from the queue to the recent ones", async ({
  page,
}) => {
  await mockApi(page)
  const send = await openStream(page)
  let queue = [deployment("dep-1", "building")]
  let recent: unknown[] = []
  await page.route("**/api/v1/deployments/queue", (route) =>
    route.fulfill({ json: queue })
  )
  await page.route("**/api/v1/deployments?*", (route) =>
    route.fulfill({ json: recent })
  )
  await page.goto("/deployments")
  await expect(page.getByText("No deployments yet.")).toBeVisible()
  await expect(page.getByText("service of dep-1")).toBeVisible()

  queue = []
  recent = [deployment("dep-1", "live")]
  await send("services")
  await expect(
    page.getByText("No active or queued deployments right now.")
  ).toBeVisible()
  await expect(page.getByText("No deployments yet.")).toHaveCount(0)
  await expect(page.getByText("service of dep-1")).toBeVisible()
})

// #427
test("deployments that cannot be read are not shown as none", async ({
  page,
}) => {
  await mockApi(page)
  const broken = { status: 500, json: { error: "database is locked" } }
  await page.route("**/api/v1/deployments/queue", (r) => r.fulfill(broken))
  await page.route("**/api/v1/deployments?*", (r) => r.fulfill(broken))
  await page.goto("/deployments")
  await expect(page.getByText(/database is locked/)).toHaveCount(2)
  await expect(page.getByText("No deployments yet.")).toHaveCount(0)
  await expect(
    page.getByText("No active or queued deployments right now.")
  ).toHaveCount(0)
})

// #414: the log filled with the requests of the console that showed it.
test("the access log shows visitors, and the console only when asked", async ({
  page,
}) => {
  await page.setViewportSize({ width: 1440, height: 900 })
  await mockApi(page)
  await openStream(page)
  const asked: string[] = []
  page.on("request", (request) => asked.push(request.url()))
  await page.goto("/live")
  await expect(page.getByText("Loading access log...")).toBeVisible()

  const own = new URL(page.url()).host
  const send = (name: string, rows: { host: string; path: string }[]) =>
    page.evaluate(
      ([type, data]) => {
        const { accessLog } = window as unknown as { accessLog: EventTarget }
        accessLog.dispatchEvent(new MessageEvent(type, { data }))
      },
      [
        name,
        JSON.stringify(
          rows.map((row, n) => ({
            timestamp: new Date(Date.now() - n).toISOString(),
            clientIp: "203.0.113.7",
            method: "GET",
            statusCode: 200,
            durationMs: 3,
            nodeId: "node-1",
            ...row,
          }))
        ),
      ]
    )
  const items = page
    .getByRole("region", { name: "Access log" })
    .getByRole("listitem")

  await send("snapshot", [{ host: own, path: "/api/v1/services" }])
  await expect(items).toHaveCount(0)
  await send("requests", [
    { host: "shop.example.com", path: "/api/v1/orders" },
    { host: own, path: "/api/v1/services" },
  ])
  await expect(items).toHaveCount(1)
  await expect(items).toContainText("/api/v1/orders")

  await page.getByRole("button", { name: /^Filter/ }).click()
  await page.getByText("Hide health checks and internal requests").click()
  await expect(items).toHaveCount(3)
  expect(asked.filter((url) => url.includes("/ingress/access-logs"))).toEqual(
    []
  )
})
