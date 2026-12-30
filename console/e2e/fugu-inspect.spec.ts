import { expect, test } from "@playwright/test"

import { mockApi } from "./fixtures/mock-api"

const hourNow = () =>
  new Date(Math.floor(Date.now() / 3_600_000) * 3_600_000).toISOString()

test("a caught request can be inspected, with its repeats", async ({
  page,
}) => {
  await mockApi(page, { authenticated: true })
  await page.route("**/api/v1/fugu", (route) =>
    route.fulfill({ json: { inUse: true } })
  )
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
  const asked: URLSearchParams[] = []
  const event = (seq: number) => ({
    seq,
    id: `01TEST${seq}`,
    serviceId: "s",
    serviceName: "Shop",
    projectId: "p",
    at: new Date(Date.now() - (60 - seq) * 60_000).toISOString(),
    action: "blocked",
    clientIp: "192.0.2.7",
    country: "ID",
    asn: 64500,
    asOwner: "Example Hosting",
    method: "GET",
    host: "shop.example.com",
    path: "/login",
    query: `id=${seq}%27%20OR%201=1&token=***`,
    userAgent: "sqlmap/1.9",
    engineMs: seq,
    groupId: "01TEST1",
    rules: [
      { name: "crowdsecurity/vpatch-CVE-2025-55182", variables: [] },
      { name: "native_rule:942100", variables: ["ARGS.id"] },
      { name: "native_rule:942190", variables: ["ARGS.id"] },
      { name: "native_rule:932100", variables: ["ARGS.id"] },
      { name: "native_rule:941100", variables: ["ARGS.id"] },
      { name: "crowdsecurity/vpatch-env-access", variables: [] },
    ],
  })
  await page.route("**/api/v1/fugu/hours*", (route) =>
    route.fulfill({
      json: [{ at: hourNow(), stopped: 60, banned: 1, passed: 2 }],
    })
  )
  await page.route("**/api/v1/fugu/countries*", (route) =>
    route.fulfill({
      json: [
        { country: "ID", events: 60, addresses: 1 },
        { country: "SG", events: 2, addresses: 2 },
      ],
    })
  )
  // 60 repeats, on two pages.
  await page.route("**/api/v1/fugu/events*", (route) => {
    const params = new URL(route.request().url()).searchParams
    asked.push(params)
    if (params.get("grouped")) {
      const newest = event(60)
      return route.fulfill({
        json: [{ ...newest, count: 60, since: event(1).at }],
      })
    }
    const before = Number(params.get("before") ?? 61)
    return route.fulfill({
      json: Array.from({ length: Math.min(50, before - 1) }, (_, i) =>
        event(before - 1 - i)
      ),
    })
  })
  await page.goto("/fugu")
  await expect(
    page.getByRole("heading", { name: "Fugu WAF", exact: true })
  ).toBeVisible()
  for (const cell of [
    "Blocked",
    "CVE-2025-55182 +4 more",
    "60×",
    "GET /login?id=60%27%20OR%201=1&token=***",
    "192.0.2.7",
    "Shop",
  ]) {
    await expect(
      page.getByRole("cell", { name: cell, exact: true })
    ).toBeVisible()
  }
  const cveLink = page.getByRole("link", {
    name: "CVE-2025-55182",
    exact: true,
  })
  await expect(cveLink).toHaveAttribute(
    "href",
    "https://www.cve.org/CVERecord?id=CVE-2025-55182"
  )
  // The number of the rule and the full address are one step away.
  await expect(page.getByText("native_rule:942100")).toHaveCount(0)
  await expect(
    page.getByRole("region", { name: "Caught requests per hour" })
  ).toContainText("Banned1Blocked59Passed2")

  // A country is a filter, and choosing it again takes it away.
  const singapore = page.getByRole("button", {
    name: "Singapore 2 events, 2 IPs",
  })
  await singapore.click()
  await expect(singapore).toHaveAttribute("aria-pressed", "true")
  await expect.poll(() => asked.at(-1)?.get("country")).toBe("SG")
  const chosen = page.getByRole("combobox", { name: "Filter by country" })
  await expect(chosen).toContainText("Singapore")
  await chosen.click()
  await page.getByRole("option", { name: "Indonesia", exact: true }).click()
  await expect(singapore).toHaveAttribute("aria-pressed", "false")
  await expect.poll(() => asked.at(-1)?.get("country")).toBe("ID")
  await page.getByRole("button", { name: /^Indonesia/ }).click()
  await expect(chosen).toContainText("All countries")

  await page.getByRole("button", { name: "Inspect" }).click()

  const dialog = page.getByRole("dialog")
  for (const text of [
    "blocked",
    "192.0.2.7",
    "Indonesia",
    "AS64500 Example Hosting",
    "shop.example.com",
    "/login",
    "Strict",
    "native_rule:942100, ARGS.id",
    "RCE",
    "XSS",
    "sqlmap/1.9",
    "60 ms",
    "01TEST60",
    "1 of 60",
  ]) {
    await expect(dialog.getByText(text, { exact: true })).toBeVisible()
  }
  // What the rules matched in is marked, and nothing else.
  await expect(dialog.locator("mark")).toHaveText(["60' OR 1=1"])
  // Two of its rules look for SQL injection.
  await expect(dialog.getByText("SQLi", { exact: true })).toHaveCount(2)
  await expect(
    dialog.getByRole("link", { name: "CVE-2025-55182" })
  ).toHaveAttribute("href", "https://www.cve.org/CVERecord?id=CVE-2025-55182")
  await dialog.getByRole("button", { name: "Virtual patch" }).hover()
  await expect(page.locator("[data-slot=tooltip-content]")).toHaveText(
    "A rule for a known vulnerability in a specific application."
  )
  await expect(
    dialog.getByRole("heading", { name: "CVE-2025-55182" })
  ).toBeVisible()
  // One credit is enough for the page and its dialogs.
  await expect(page.getByText("IP geolocation by DB-IP")).toHaveCount(1)
  // The repeats are there one by one, also those on the next page.
  for (let i = 0; i < 50; i++) {
    await dialog.getByRole("button", { name: "Older" }).click()
    await expect(dialog.getByText(`${i + 2} of 60`)).toBeVisible()
  }
  await expect(dialog.getByText("01TEST10", { exact: true })).toBeVisible()
  await dialog.getByRole("button", { name: "Newer" }).click()
  await expect(dialog.getByText("01TEST11", { exact: true })).toBeVisible()
  expect(asked.some((q) => q.get("group") === "01TEST1")).toBe(true)

  await dialog.getByRole("button", { name: "Show all from" }).click()
  await expect(dialog).toBeHidden()
  await expect.poll(() => asked.at(-1)?.get("search")).toBe("192.0.2.7")
})

test("the list has pages, and follows the server on its own", async ({
  page,
}) => {
  await mockApi(page, { authenticated: true })
  await page.addInitScript(() => {
    class FakeEventSource extends EventTarget {
      static CLOSED = 2
      readyState = 1
      constructor(url: string) {
        super()
        if (url.includes("/events/nodes")) {
          Object.assign(window, { stream: this })
        }
      }
      close() {}
    }
    Object.assign(window, { EventSource: FakeEventSource })
  })
  await page.route("**/api/v1/fugu", (route) =>
    route.fulfill({ json: { inUse: true, eventDays: 14 } })
  )
  await page.route("**/api/v1/fugu/pro", (route) =>
    route.fulfill({ json: { available: false, installed: false } })
  )
  for (const list of ["hours", "countries"]) {
    await page.route(`**/api/v1/fugu/${list}*`, (route) =>
      route.fulfill({ json: [] })
    )
  }
  let newest = 70
  await page.route("**/api/v1/fugu/events*", (route) => {
    const params = new URL(route.request().url()).searchParams
    const before = Number(params.get("before") ?? newest + 1)
    return route.fulfill({
      json: Array.from({ length: Math.min(50, before - 1) }, (_, i) => ({
        seq: before - 1 - i,
        id: `01TEST${before - 1 - i}`,
        serviceId: "s",
        serviceName: "Shop",
        projectId: "p",
        at: new Date().toISOString(),
        action: "blocked",
        clientIp: "192.0.2.7",
        method: "GET",
        host: "shop.example.com",
        path: `/request-${before - 1 - i}`,
        rules: [],
      })),
    })
  })
  await page.goto("/fugu")
  const rows = page.locator("tbody tr").filter({ hasText: "/request-" })
  const older = page.getByRole("button", { name: "Older", exact: true })
  const newer = page.getByRole("button", { name: "Newer", exact: true })
  await expect(rows).toHaveCount(50)
  await expect(newer).toBeDisabled()
  await expect(page.getByRole("button", { name: "Refresh" })).toHaveCount(0)

  await older.click()
  await expect(rows).toHaveCount(20)
  await expect(page.getByText("Page 2")).toBeVisible()
  await expect(older).toBeDisabled()
  await newer.click()
  await expect(page.getByText("Page 1")).toBeVisible()

  newest = 71
  await page.evaluate(() => {
    const { stream } = window as unknown as { stream: EventTarget }
    stream.dispatchEvent(new MessageEvent("fugu", { data: "{}" }))
  })
  await expect(rows.first()).toContainText("/request-71")

  // Another filter starts at the first page.
  await older.click()
  await expect(page.getByText("Page 2")).toBeVisible()
  await page.getByRole("combobox", { name: "Filter by result" }).click()
  await page.getByRole("option", { name: "Blocked", exact: true }).click()
  await expect(page.getByText("Page 1")).toBeVisible()
})
