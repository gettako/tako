import { expect, test } from "@playwright/test"

import { mockApi, MOCK_NODE } from "./fixtures/mock-api"

const request = (second: number, more: object) => ({
  timestamp: new Date(Date.now() - (60 - second) * 1000).toISOString(),
  clientIp: "203.0.113.7",
  method: "GET",
  path: "/",
  protocol: "HTTP/2.0",
  statusCode: 200,
  durationMs: 4,
  routerName: "shop@file",
  serviceName: "tako_fugu@file",
  userAgent: "",
  nodeId: MOCK_NODE.id,
  nodeName: MOCK_NODE.name,
  host: "shop.example.com",
  ...more,
})

const history = [
  request(1, { path: "/products" }),
  request(2, {
    path: "/?id=1%27%20OR%201=1",
    statusCode: 403,
    fugu: { id: "E1", result: "blocked" },
  }),
  request(3, { path: "/search", fugu: { id: "E2", result: "passed" } }),
  request(4, {
    path: "/cart",
    statusCode: 403,
    fugu: { id: "E3", result: "banned" },
  }),
  request(5, { path: "/login", fugu: { id: "E4", result: "unclear" } }),
  request(6, { path: "/private", statusCode: 403 }),
]

test("the live log marks attacks, and a click shows what Fugu found", async ({
  page,
}) => {
  await page.setViewportSize({ width: 1440, height: 900 })
  await mockApi(page, { authenticated: true })
  await page.route("**/events/access-logs*", (route) =>
    route.fulfill({
      contentType: "text/event-stream",
      body: `event: snapshot\ndata: ${JSON.stringify(history)}\n\nevent: requests\ndata: ${JSON.stringify(
        [
          request(50, {
            path: "/attack",
            fugu: { id: "E5", result: "passed" },
          }),
          request(51, { path: "/broken", statusCode: 500 }),
        ]
      )}\n\n`,
    })
  )
  let asked = 0
  await page.route("**/api/v1/fugu/events*", (route) => {
    expect(new URL(route.request().url()).searchParams.get("id")).toBe("E1")
    // The node has not reported the event at first.
    const known = ++asked > 2
    return route.fulfill({
      json: known
        ? [
            {
              seq: 1,
              id: "E1",
              serviceId: "s",
              serviceName: "Shop",
              projectId: "p",
              at: new Date().toISOString(),
              action: "blocked",
              clientIp: "203.0.113.7",
              method: "GET",
              host: "shop.example.com",
              path: "/",
              query: "id=1%27%20OR%201=1",
              rules: [{ name: "native_rule:942100", variables: ["ARGS.id"] }],
            },
          ]
        : [],
    })
  })
  await page.goto("/live")
  const log = page.getByRole("region", { name: "Access log" })
  const row = (path: string) =>
    log.getByRole("listitem").filter({ hasText: path })
  const shield = /attack|Banned/
  await expect(row("/products")).toBeVisible()
  await expect(
    row("/?id=1").getByRole("button", { name: "Attack, blocked by Fugu" })
  ).toBeVisible()
  await expect(
    row("/search").getByRole("button", {
      name: "Attack, passed in monitor mode",
    })
  ).toBeVisible()
  await expect(
    row("/cart").getByRole("button", {
      name: "Banned address, blocked by Fugu",
    })
  ).toBeVisible()
  await expect(
    row("/login").getByRole("button", { name: /^May be an attack/ })
  ).toBeVisible()
  // The service refused this one itself.
  await expect(
    row("/private").getByRole("button", { name: shield })
  ).toHaveCount(0)
  await expect(
    row("/products").getByRole("button", { name: shield })
  ).toHaveCount(0)

  await row("/?id=1")
    .getByRole("button", { name: "Attack, blocked by Fugu" })
    .click()
  const dialog = page.getByRole("dialog")
  await expect(dialog).toContainText("Loading...")
  await expect(dialog).toContainText("SQL injection")
})

test("only attacks pulse red on the map", async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 })
  await mockApi(page, { authenticated: true })
  const nodes = [
    { ...MOCK_NODE, locationCountry: "SG", locationSource: "auto" },
  ]
  await page.route("**/api/v1/nodes", (route) => route.fulfill({ json: nodes }))
  await page.route("**/api/v1/events/nodes", (route) =>
    route.fulfill({
      contentType: "text/event-stream",
      body: `event: snapshot\ndata: ${JSON.stringify(nodes)}\n\n`,
    })
  )
  // More than the map shows of one second, and the attack is the oldest.
  const rows = [
    request(40, {
      path: "/attack",
      country: "BR",
      fugu: { id: "E5", result: "passed" },
    }),
    ...[41, 42, 43, 44].map((second) =>
      request(second, { path: `/${second}`, country: "AU" })
    ),
    request(45, { path: "/broken", country: "ZA", statusCode: 500 }),
  ]
  let ready = false
  await page.route("**/events/access-logs*", (route) =>
    route.fulfill({
      contentType: "text/event-stream",
      body: `retry: 200\n\nevent: ${ready ? "requests" : "snapshot"}\ndata: ${JSON.stringify(ready ? rows : [])}\n\n`,
    })
  )
  // A pulse is gone after a second, so what appears is written down.
  await page.addInitScript(() => {
    const colors: string[] = []
    Object.assign(window, { colors })
    new MutationObserver((changes) => {
      for (const { addedNodes } of changes)
        for (const added of addedNodes)
          if (added instanceof SVGElement)
            for (const line of added.querySelectorAll("line"))
              colors.push(line.getAttribute("stroke") ?? "")
    }).observe(document, { childList: true, subtree: true })
  })
  await page.goto("/live")
  await expect(
    page.getByRole("button", { name: `Node ${MOCK_NODE.name} in` })
  ).toBeVisible()
  ready = true
  await expect
    .poll(() => page.evaluate(() => Reflect.get(window, "colors") as string[]))
    .toEqual([
      "var(--tk-ok)",
      "var(--tk-ok)",
      "var(--tk-warn)",
      "var(--tk-danger)",
    ])
})
