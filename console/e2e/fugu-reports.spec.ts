import { expect, test, type Page } from "@playwright/test"

import { mockApi } from "./fixtures/mock-api"

const SHOTS = process.env.SHOTS

const WEEK = { id: "2027-W10", first: "2027-03-08", end: "2027-03-15" }

const REPORT = {
  period: WEEK,
  project: "",
  stopped: 1200,
  passed: 40,
  banned: 6,
  before: { stopped: 800, passed: 30, banned: 2 },
  hasBefore: true,
  days: [100, 150, 300, 250, 200, 120, 80].map((stopped) => ({
    stopped,
    passed: 5,
    banned: 1,
  })),
  services: [{ name: "shop", stopped: 1200, passed: 40, banned: 6 }],
  rules: [
    { name: "native_rule:942100", n: 700, label: "SQL injection" },
    { name: "fugu:r1", n: 90, label: "Your rule" },
  ],
}

async function mockReport(
  page: Page,
  report: object,
  sources: object,
  mailings?: object,
  features?: string[]
) {
  await mockApi(page, { authenticated: true })
  await page.route("**/api/v1/fugu/pro", (route) =>
    route.fulfill({
      json: {
        available: true,
        installed: true,
        applying: false,
        error: "",
        installationId: "i",
        status: {
          phase: "active",
          pro: true,
          licenseId: "l1",
          nodesInUse: 1,
          features,
        },
      },
    })
  )
  await page.route("**/api/v1/fugu/pro/api/reports", (route) =>
    route.fulfill({ json: { weeks: [WEEK], months: [], projects: ["shop"] } })
  )
  await page.route("**/api/v1/fugu/pro/api/report?*", (route) =>
    route.fulfill({ json: { ...REPORT, ...report } })
  )
  await page.route("**/api/v1/fugu/pro/api/mailings", (route) =>
    mailings
      ? route.fulfill({ json: mailings })
      : route.fulfill({
          status: 404,
          json: { error: "there is nothing here" },
        })
  )
  await page.route("**/api/v1/fugu/rules", (route) =>
    route.fulfill({
      json: [
        {
          id: "r1",
          name: "No old scanners",
          action: "deny",
          enabled: true,
          any: [],
          since: "2027-01-01T00:00:00Z",
          matches: 90,
        },
      ],
    })
  )
  const asked: string[] = []
  await page.route("**/api/v1/fugu/sources?*", (route) => {
    asked.push(new URL(route.request().url()).search)
    return route.fulfill({ json: sources })
  })
  await page.goto("/reports")
  await expect(page.getByRole("link", { name: "Download PDF" })).toBeVisible()
  return asked
}

test("a report says what happened and where it came from", async ({ page }) => {
  const summary =
    "Fugu stopped 1,200 requests, 50% more than the week before. Most of them went to shop."
  const asked = await mockReport(
    page,
    {
      summary,
      countries: [
        { country: "NL", n: 800 },
        { country: "ID", n: 300 },
      ],
      located: 1100,
    },
    {
      requests: 620,
      addresses: [
        { address: "203.0.113.7", asOwner: "Example Hosting", events: 410 },
      ],
    }
  )
  await expect(page.getByText(summary)).toBeVisible()
  await expect(page.getByText("SQL injection")).toBeVisible()
  await expect(page.getByText("No old scanners")).toBeVisible()
  await expect(page.getByRole("row", { name: "Netherlands 800" })).toBeVisible()
  await expect(
    page.getByText("Known for 1,100 of 1,240 requests.")
  ).toBeVisible()
  await expect(page.getByRole("button", { name: "203.0.113.7" })).toBeVisible()
  await expect(
    page.getByText("From the 620 of 1,240 requests that are still kept.")
  ).toBeVisible()
  const query = new URLSearchParams(asked[0])
  expect(query.get("from")).toBe("2027-03-08T00:00:00.000Z")
  expect(query.get("until")).toBe("2027-03-15T00:00:00.000Z")
  if (SHOTS) {
    await page.setViewportSize({ width: 1280, height: 1250 })
    await page.waitForTimeout(600)
    await page.screenshot({ path: `${SHOTS}/reports.png`, fullPage: true })
    await page.setViewportSize({ width: 375, height: 2000 })
    await page.screenshot({
      path: `${SHOTS}/reports-phone.png`,
      fullPage: true,
    })
  }
})

test("an older Tako Pro and an old period leave out what is unknown", async ({
  page,
}) => {
  await mockReport(
    page,
    { rules: [{ name: "native_rule:942100", n: 700 }] },
    { requests: 0, addresses: [] }
  )
  await expect(page.getByText("SQLi")).toBeVisible()
  await expect(
    page.getByText("The addresses of this time are no longer kept.")
  ).toBeVisible()
  await expect(page.getByText("Country", { exact: true })).toHaveCount(0)
  await expect(page.getByText("Downtime")).toHaveCount(0)
  await expect(page.getByText("no uptime data")).toHaveCount(0)
  await expect(page.getByRole("button", { name: "Year" })).toHaveCount(0)
  await expect(page.getByRole("button", { name: "Email Reports" })).toHaveCount(
    0
  )
})

test("reports go out by email", async ({ page }) => {
  const none = { requests: 0, addresses: [] }
  await mockReport(page, {}, none, {
    hasMailServer: false,
    mailings: [
      {
        project: "",
        every: "week",
        to: ["ann@client.example"],
        error: "ann@client.example: The mail server did not take the mail.",
      },
    ],
  })
  const saved: unknown[] = []
  await page.route("**/api/v1/fugu/pro/api/mailings", (route) => {
    if (route.request().method() === "PUT") {
      saved.push(route.request().postDataJSON())
    }
    return route.fulfill({ json: { hasMailServer: true, mailings: [] } })
  })
  await expect(
    page.getByText("A report by email did not go out.")
  ).toBeVisible()
  await page.getByRole("button", { name: "Email Reports" }).click()
  await expect(page.getByText("Nothing goes out without a mail")).toBeVisible()
  await page.getByRole("button", { name: "Add Report" }).click()
  await page.getByRole("combobox", { name: "Project of report 2" }).click()
  await page.getByRole("option", { name: "shop" }).click()
  await page
    .getByRole("group", { name: "How often report 2 goes out" })
    .getByRole("button", { name: "Month" })
    .click()
  await page
    .getByLabel("Email addresses of report 2")
    .fill("bob@client.example, cid@client.example")
  if (SHOTS) {
    await page.waitForTimeout(500)
    await page.screenshot({ path: `${SHOTS}/mail.png` })
    await page.setViewportSize({ width: 375, height: 812 })
    await page.waitForTimeout(300)
    await page.screenshot({ path: `${SHOTS}/mail-phone.png` })
  }
  await page.getByRole("button", { name: "Save" }).click()
  await expect(page.getByRole("dialog")).toHaveCount(0)
  expect(saved).toEqual([
    {
      mailings: [
        { project: "", every: "week", to: ["ann@client.example"] },
        {
          project: "shop",
          every: "month",
          to: ["bob@client.example", "cid@client.example"],
        },
      ],
    },
  ])
})

const UPTIME = [
  { name: "blog", percent: 100, down: 0, since: null },
  { name: "forum", percent: null, down: 0, since: null },
  { name: "shop", percent: 99.9, down: 1320, since: "2027-03-10" },
]

test("a report shows the uptime, also without any request", async ({
  page,
}) => {
  const none = { stopped: 0, passed: 0, banned: 0 }
  let report: object = { uptime: UPTIME }
  await mockReport(page, {}, { requests: 0, addresses: [] })
  await page.route("**/api/v1/fugu/pro/api/report?*", (route) =>
    route.fulfill({ json: { ...REPORT, ...report } })
  )
  await page.reload()
  await expect(
    page.getByRole("row", { name: "shop Since 10 March 99.90% 22 minutes" })
  ).toBeVisible()
  await expect(
    page.getByRole("row", { name: "blog 100.00% None" })
  ).toBeVisible()
  await expect(page.getByRole("row", { name: "forum No data" })).toBeVisible()
  await expect(page.getByText("Requests Stopped")).toBeVisible()
  if (SHOTS) {
    await page.setViewportSize({ width: 1280, height: 1250 })
    await page.waitForTimeout(600)
    await page.screenshot({ path: `${SHOTS}/uptime.png` })
    await page.setViewportSize({ width: 375, height: 1900 })
    await page.screenshot({ path: `${SHOTS}/uptime-phone.png` })
  }

  report = {
    ...none,
    uptime: UPTIME,
    hasRequests: false,
    days: REPORT.days.map(() => none),
    services: [],
    rules: [],
  }
  await page.reload()
  await expect(page.getByRole("row", { name: "blog 100.00%" })).toBeVisible()
  await expect(page.getByText("Requests Stopped")).toHaveCount(0)
  await expect(page.getByText("Fugu caught no requests")).toHaveCount(0)

  report = { ...report, uptime: [] }
  await page.reload()
  await expect(
    page.getByText("There is no uptime data for this week.")
  ).toBeVisible()
})

test("the reports have their own place, with and without Fugu", async ({
  page,
}) => {
  await mockReport(
    page,
    { uptime: UPTIME, hasRequests: false },
    { requests: 0, addresses: [] },
    undefined,
    ["reports"]
  )
  const link = page.getByRole("link", { name: "Reports" })
  let inUse = false
  await page.route("**/api/v1/fugu", (route) =>
    route.fulfill({ json: { inUse } })
  )
  await page.goto("/dashboard")
  await link.click()
  await expect(page).toHaveURL(/\/reports$/)
  await expect(page.getByRole("heading", { name: "Reports" })).toBeVisible()
  await expect(page.getByRole("row", { name: "blog 100.00%" })).toBeVisible()
  if (SHOTS) await page.screenshot({ path: `${SHOTS}/own-place.png` })

  inUse = true
  await page.goto("/fugu?tab=reports")
  await expect(page).toHaveURL(/\/reports$/)
  await expect(page.getByRole("link", { name: "Fugu WAF" })).toBeVisible()
  await expect(link).toBeVisible()
})

test("a year has the totals, each service and a CSV file", async ({ page }) => {
  await mockReport(page, {}, { requests: 0, addresses: [] }, undefined, [
    "reports",
    "report-year",
  ])
  const asked: string[] = []
  let services: object = {
    hasRequests: true,
    uptime: UPTIME,
    services: [{ name: "shop", stopped: 7110, passed: 2520, banned: 9 }],
  }
  await page.route(/\/api\/v1\/fugu\/pro\/api\/year(\?.*)?$/, (route) => {
    asked.push(new URL(route.request().url()).search)
    const months = Array.from({ length: 12 }, (_, i) => ({
      period: {
        id: "",
        first: new Date(Date.UTC(2026, 3 + i, 1)).toISOString(),
        end: new Date(Date.UTC(2026, 4 + i, 1)).toISOString(),
      },
      stopped: i < 3 ? 0 : 400 + ((i * 370) % 900),
      passed: i < 3 ? 0 : 40 * i,
      banned: i < 3 ? 0 : 1,
      counted: i >= 3,
    }))
    return route.fulfill({ json: { project: "", months, ...services } })
  })
  await page.getByRole("button", { name: "Year" }).click()
  await expect(page.getByText("Most in One Month: 1,470")).toBeVisible()
  await expect(page.getByTitle("April 2026: not counted yet")).toBeAttached()
  await expect(
    page.getByTitle("March 2027: 870 stopped, 440 passed")
  ).toBeAttached()
  await expect(
    page.getByRole("row", { name: "shop Since 10 March 99.90% 22 minutes" })
  ).toBeVisible()
  await expect(
    page.getByRole("row", { name: "shop 7,110 2,520 9" })
  ).toBeVisible()
  await expect(page.getByText("Requests Stopped")).toBeVisible()
  await expect(page.getByRole("combobox", { name: "Period" })).toHaveCount(0)
  const csv = page.getByRole("link", { name: "Download CSV" })
  await expect(csv).toHaveAttribute("href", /\/api\/year\.csv$/)
  if (SHOTS) {
    await page.setViewportSize({ width: 1280, height: 720 })
    await page.waitForTimeout(600)
    await page.screenshot({ path: `${SHOTS}/year.png` })
    await page.emulateMedia({ colorScheme: "dark" })
    await page.setViewportSize({ width: 375, height: 1400 })
    await page.screenshot({ path: `${SHOTS}/year-phone.png` })
  }
  await page.getByRole("combobox", { name: "Project" }).click()
  await page.getByRole("option", { name: "shop" }).click()
  await expect(csv).toHaveAttribute("href", /\?project=shop$/)
  expect(asked).toEqual(["", "?project=shop"])

  // A Tako Pro older than this console sends the months only.
  services = {}
  await page.reload()
  await page.getByRole("button", { name: "Year" }).click()
  await expect(page.getByText("Most in One Month: 1,470")).toBeVisible()
  await expect(page.getByText("Requests Stopped")).toBeVisible()
  await expect(page.getByRole("table")).toHaveCount(0)

  services = { hasRequests: false, uptime: UPTIME, services: [] }
  await page.reload()
  await page.getByRole("button", { name: "Year" }).click()
  await expect(page.getByRole("row", { name: "blog 100.00%" })).toBeVisible()
  await expect(page.getByText("Requests Stopped")).toHaveCount(0)
})
