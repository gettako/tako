import { expect, test, type Browser, type Page } from "@playwright/test"

import {
  MOCK_PROJECT,
  MOCK_SERVICE,
  MOCK_USER,
  mockApi,
} from "./fixtures/mock-api"

const OWN =
  "this includes your own address, 203.0.113.50. Put a rule that allows it first"

const CHANGED =
  "the rules changed in the meantime. Look at the list and try again"

/** A small copy of what the server keeps. */
async function mockRules(page: Page, isPro = false) {
  let rules: Record<string, unknown>[] = [
    {
      id: "R1",
      name: "Office",
      action: "watch",
      enabled: true,
      any: [[{ field: "ip", is: "in", value: "203.0.113.0/24" }]],
      since: new Date().toISOString(),
    },
    {
      id: "R2",
      name: "Admin pages",
      action: "deny",
      enabled: true,
      serviceId: MOCK_SERVICE.id,
      any: [
        [
          { field: "path", is: "below", value: "/admin" },
          { field: "ip", is: "in", not: true, value: "203.0.113.0/24" },
        ],
        [{ field: "user_agent", is: "contains", value: "sqlmap" }],
      ],
      since: new Date().toISOString(),
      until: new Date(Date.now() + 90.5 * 60_000).toISOString(),
      idle: "this service is in Monitor mode.",
      matches: 1234,
      lastMatch: new Date(Date.now() - 180_000).toISOString(),
    },
    {
      id: "R3",
      name: "Another service",
      action: "deny",
      enabled: true,
      serviceId: "other",
      any: [[{ field: "method", is: "equal", value: "TRACE" }]],
      since: new Date().toISOString(),
    },
  ]
  const sent: Record<string, unknown>[] = []
  await page.route(/\/api\/v1\/fugu\/rules(\/\w+)?$/, (route) => {
    const request = route.request()
    const id = /rules\/(\w+)$/.exec(request.url())?.[1]
    if (id === "order") {
      const { from, to } = request.postDataJSON()
      sent.push({ from, to })
      if (from.join() !== rules.map((r) => r.id).join()) {
        return route.fulfill({ status: 409, json: { error: CHANGED } })
      }
      rules = to.map((x: string) => rules.find((r) => r.id === x))
      return route.fulfill({ json: rules })
    }
    if (request.method() === "DELETE") rules = rules.filter((r) => r.id !== id)
    if (request.method() === "PUT" || request.method() === "POST") {
      const { position, minutes: _, ...rule } = request.postDataJSON()
      sent.push(request.postDataJSON())
      if (rule.name === "Everyone") {
        return route.fulfill({ status: 400, json: { error: OWN } })
      }
      const at = rules.findIndex((r) => r.id === id)
      const old = at < 0 ? { id: "N1", since: "" } : rules.splice(at, 1)[0]
      rules.splice(position ?? (at < 0 ? rules.length : at), 0, {
        ...old,
        ...rule,
      })
    }
    return route.fulfill({ json: rules })
  })
  await page.route("**/api/v1/fugu/pro", (route) =>
    route.fulfill({
      json: isPro
        ? { installed: true, status: { pro: true } }
        : { installed: false },
    })
  )
  return sent
}

// #586
test("a rule is written with AND and OR, and placed in the list", async ({
  page,
}) => {
  await mockApi(page, { authenticated: true })
  const sent = await mockRules(page)
  await page.goto("/fugu?tab=rules")
  const panel = page.getByRole("region", { name: "Rules" })
  const rows = panel.locator("tbody tr")
  await expect(rows).toHaveCount(3)
  await expect(rows.nth(0)).toContainText("Source IP in CIDR 203.0.113.0/24")
  await expect(rows.nth(0)).toContainText("Allow, log attacks")
  await expect(rows.nth(1)).toContainText(
    "Path at or below /admin and Source IP not in CIDR 203.0.113.0/24"
  )
  await expect(rows.nth(1)).toContainText("or User agent contains sqlmap")
  await expect(rows.nth(1)).toContainText("In 1h 30m")
  await expect(rows.nth(1)).toContainText(
    "Denies nothing: this service is in Monitor mode."
  )
  await expect(panel.getByText("Denies nothing")).toHaveCount(1)
  await expect(rows.nth(1)).toContainText("Matched 1,234 times, last 3m ago")
  await expect(panel.getByText("Matched")).toHaveCount(1)

  await panel.getByRole("button", { name: "Add Rule" }).click()
  const dialog = page.getByRole("dialog")
  const add = dialog.getByRole("button", { name: "Add Rule" })
  await expect(add).toBeDisabled()
  await dialog.getByLabel("Name").fill("Everyone")
  await dialog.getByLabel("Value").fill("0.0.0.0/0")
  await add.click()
  await expect(dialog.getByRole("alert")).toContainText("your own address")

  await dialog.getByLabel("Name").fill("Only the office")
  // These need Tako Pro.
  await dialog.getByLabel("Operator").click()
  for (const name of ["In IP group", "In country", "In ASN"]) {
    await expect(page.getByRole("option", { name }).first()).toBeDisabled()
  }
  await page.getByRole("option", { name: "Not in CIDR" }).click()
  await dialog.getByLabel("Value").fill("203.0.113.0/24")
  await dialog.getByRole("button", { name: "Add AND Condition" }).click()
  await dialog.getByLabel("Match").nth(1).click()
  await page.getByRole("option", { name: "Path" }).click()
  await expect(page.getByRole("option")).toHaveCount(0)
  await dialog.getByLabel("Value").nth(1).fill("/a")
  await dialog.getByRole("button", { name: "Add OR Condition" }).click()
  await dialog.getByLabel("Match").nth(2).click()
  await page.getByRole("option", { name: "User agent" }).click()
  await dialog.getByLabel("Value").nth(2).fill("nikto")
  await dialog.getByLabel("Position").click()
  await page.getByRole("option", { name: "First" }).click()
  await dialog.getByLabel("Service", { exact: true }).click()
  await page.getByRole("option", { name: MOCK_SERVICE.name }).click()
  await dialog.getByLabel("Lasts").click()
  await page.getByRole("option", { name: "7 days", exact: true }).click()
  await add.click()
  await expect(dialog).toHaveCount(0)
  expect(sent[1]).toEqual({
    name: "Only the office",
    action: "deny",
    enabled: true,
    serviceId: MOCK_SERVICE.id,
    any: [
      [
        { field: "ip", is: "in", not: true, value: "203.0.113.0/24" },
        { field: "path", is: "equal", value: "/a" },
      ],
      [{ field: "user_agent", is: "contains", value: "nikto" }],
    ],
    minutes: 10080,
    position: 0,
  })
  await expect(rows.first()).toContainText("Only the office")
})

test("with Tako Pro a rule can deny countries and networks", async ({
  page,
}) => {
  await mockApi(page, { authenticated: true })
  const sent = await mockRules(page, true)
  await page.goto("/fugu?tab=rules")
  await page.getByRole("button", { name: "Add Rule" }).click()
  const dialog = page.getByRole("dialog")
  await dialog.getByLabel("Name").fill("Only at home")
  await dialog.getByLabel("Value").fill("192.0.2.7")
  await dialog.getByLabel("Operator").click()
  await page.getByRole("option", { name: "Not in country" }).click()
  await expect(page.getByRole("option")).toHaveCount(0)
  const add = dialog.getByRole("button", { name: "Add Rule" })
  await expect(add).toBeDisabled()
  for (const name of ["Singapore", "Indonesia", "Malaysia"]) {
    await dialog.getByLabel("Value").click()
    await page.getByPlaceholder("Search...").fill(name)
    await page.getByRole("option", { name }).click()
    await expect(page.getByRole("option")).toHaveCount(0)
  }
  await dialog.getByRole("button", { name: "Remove Malaysia" }).click()
  await expect(dialog.getByRole("listitem")).toHaveText([
    "Indonesia",
    "Singapore",
  ])
  await expect(dialog.getByText("A VPN gets around")).toBeVisible()
  await dialog.getByRole("button", { name: "Add OR Condition" }).click()
  await dialog.getByLabel("Operator").nth(1).click()
  await page.getByRole("option", { name: "In ASN", exact: true }).click()
  await dialog.getByLabel("Value").nth(1).fill("AS15169")
  await dialog.getByLabel("Service", { exact: true }).click()
  await page.getByRole("option", { name: MOCK_SERVICE.name }).click()
  await add.click()
  await expect(dialog).toHaveCount(0)
  expect(sent[0]).toMatchObject({
    any: [
      [{ field: "ip", is: "country", not: true, value: "SG,ID" }],
      [{ field: "ip", is: "asn", value: "AS15169" }],
    ],
  })
  await expect(page.getByRole("region", { name: "Rules" })).toContainText(
    "Source IP not in country Singapore, Indonesia"
  )
})

test("a rule is changed, switched off and deleted", async ({ page }) => {
  await mockApi(page, { authenticated: true })
  const sent = await mockRules(page)
  await page.goto("/fugu?tab=rules")
  const panel = page.getByRole("region", { name: "Rules" })
  await panel.getByRole("button", { name: "Edit Admin pages" }).click()
  const dialog = page.getByRole("dialog")
  await expect(dialog.getByLabel("Value").first()).toHaveValue("/admin")
  await expect(dialog.getByLabel("Lasts")).toContainText("Until")
  await expect(dialog.getByLabel("Position")).toHaveCount(0)
  await dialog.getByRole("button", { name: "Remove Group" }).last().click()
  await dialog.getByRole("button", { name: "Remove Condition" }).last().click()
  await dialog.getByLabel("Allow", { exact: true }).check()
  await dialog.getByLabel("Keep checking, and log attacks").check()
  await dialog.getByRole("button", { name: "Save Rule" }).click()
  await expect(dialog).toHaveCount(0)
  // Its end and its place stay.
  expect(sent[0]).toEqual({
    name: "Admin pages",
    action: "watch",
    enabled: true,
    serviceId: MOCK_SERVICE.id,
    any: [[{ field: "path", is: "below", value: "/admin" }]],
  })

  await panel.getByRole("button", { name: "Delete Office" }).click()
  await expect(page.getByRole("dialog")).toContainText(
    "All services no longer make an exception for requests where Source IP in CIDR 203.0.113.0/24."
  )
  await page.getByRole("button", { name: "Cancel" }).click()
  await panel.getByRole("button", { name: "Switch Off Office" }).click()
  await expect(panel.getByText("Office (off)")).toBeVisible()
  await panel.getByRole("button", { name: "Delete Office" }).click()
  await expect(page.getByRole("dialog")).toContainText(
    "It has no effect now, so nothing changes for visitors."
  )
  await page
    .getByRole("alertdialog")
    .or(page.getByRole("dialog"))
    .getByRole("button", { name: "Delete Rule" })
    .click()
  await expect(panel.locator("tbody tr")).toHaveCount(2)
})

test("a member sees the rules and cannot change them", async ({ page }) => {
  await mockApi(page, { authenticated: true })
  await mockRules(page)
  await page.route("**/api/v1/auth/me", (route) =>
    route.fulfill({
      json: { authenticated: true, user: { ...MOCK_USER, role: "member" } },
    })
  )
  await page.goto("/fugu?tab=rules")
  const panel = page.getByRole("region", { name: "Rules" })
  await expect(panel.locator("tbody tr").first()).toBeVisible()
  // Only the filter is left.
  await expect(panel.getByRole("button")).toHaveText(["All", "Allow", "Deny"])
})

test("a service lists the rules that count for it", async ({ page }) => {
  await mockApi(page, { authenticated: true })
  await mockRules(page)
  await page.route("**/api/v1/services/*/fugu", (route) =>
    route.fulfill({
      json: {
        mode: "block",
        profile: "standard",
        failClosed: false,
        ban: "",
        exclusions: [],
        bans: [],
        node: {
          installed: true,
          applying: false,
          queued: false,
          removing: false,
          error: "",
          usage: {},
          rules: {},
        },
      },
    })
  )
  await page.route("**/api/v1/fugu/events*", (route) =>
    route.fulfill({
      json: [
        {
          seq: 1,
          id: "E1",
          serviceId: MOCK_SERVICE.id,
          serviceName: MOCK_SERVICE.name,
          projectId: MOCK_PROJECT.id,
          at: new Date().toISOString(),
          action: "blocked",
          clientIp: "192.0.2.7",
          method: "GET",
          host: "shop.test",
          path: "/admin",
          rules: [{ name: "fugu:R2", variables: [] }],
        },
      ],
    })
  )
  await page.goto(
    `/projects/${MOCK_PROJECT.id}/services/${MOCK_SERVICE.id}?tab=fugu`
  )
  await page.getByRole("button", { name: "Rules", exact: true }).click()
  const panel = page.getByRole("region", { name: "Rules" })
  await expect(panel.locator("tbody tr")).toHaveCount(2)
  await expect(panel.getByText("Another service")).toHaveCount(0)
  // Other services have rules in between, so the order changes on the Fugu page.
  await expect(panel.getByRole("button", { name: /^Move/ })).toHaveCount(0)
  await expect(
    panel.getByRole("button", { name: "Change Order" })
  ).toHaveAttribute("href", "/fugu?tab=rules")
  await panel.getByRole("button", { name: "Add Rule" }).click()
  await expect(
    page.getByRole("dialog").getByLabel("Service", { exact: true })
  ).toContainText(MOCK_SERVICE.name)
  await page.keyboard.press("Escape")

  // It is the choice of the operator, so there is no rule to skip.
  await page.getByRole("button", { name: "Requests", exact: true }).click()
  await expect(page.getByText("Your rule")).toBeVisible()
  await expect(page.getByRole("button", { name: "Not an Attack" })).toHaveCount(
    0
  )
})

test("without rules the panel offers the first one", async ({ page }) => {
  await mockApi(page, { authenticated: true })
  await mockRules(page)
  await page.route("**/api/v1/fugu/rules", (route) =>
    route.fulfill({ json: [] })
  )
  for (const list of ["hours", "countries", "events"]) {
    await page.route(`**/api/v1/fugu/${list}*`, (route) =>
      route.fulfill({ json: [] })
    )
  }
  await page.goto("/fugu")
  const about = page.getByText(
    "Checks requests before they reach your services."
  )
  await expect(about).toBeVisible()
  await page
    .getByRole("navigation", { name: "Fugu" })
    .getByRole("button", { name: "Rules" })
    .click()
  await expect(about).toBeVisible()
  await expect(page.getByRole("button", { name: "Settings" })).toBeVisible()
  await page.getByRole("button", { name: "Add First Rule" }).click()
  // The choice is the whole box, and the arrow keys change it.
  const dialog = page.getByRole("dialog")
  const deny = dialog.getByRole("radio", { name: "Deny" })
  await expect(deny).toBeChecked()
  await deny.press("ArrowLeft")
  await expect(dialog.getByRole("radio", { name: "Allow" })).toBeChecked()
  await dialog.getByText("Deny", { exact: true }).click()
  await expect(deny).toBeChecked()
})

// #642
const names = (page: Page) =>
  page.getByRole("region", { name: "Rules" }).locator("tbody tr")
const START = ["Office", "Admin pages", "Another service"]

test("a rule is dragged, and the whole order is saved once", async ({
  page,
}) => {
  // The rows would still slide when the second drag begins.
  await page.emulateMedia({ reducedMotion: "reduce" })
  await mockApi(page, { authenticated: true })
  const sent = await mockRules(page)
  await page.goto("/fugu?tab=rules")
  await expect(names(page)).toContainText(START)
  const handle = page.getByRole("button", { name: "Move Another service" })
  // It waits until the page stands still.
  await handle.hover()
  const from = (await handle.boundingBox())!
  const to = (await names(page).first().boundingBox())!
  await page.mouse.move(from.x + 10, from.y + 10)
  await page.mouse.down()
  await page.mouse.move(from.x + 10, to.y + 5, { steps: 25 })
  await expect(names(page)).toContainText([
    "Another service",
    "Office",
    "Admin pages",
  ])
  expect(sent).toEqual([])
  // Escape puts it back.
  await page.keyboard.press("Escape")
  await expect(names(page)).toContainText(START)
  await page.mouse.up()
  // A fast one lands where the pointer is too.
  await handle.hover()
  await page.mouse.down()
  await page.mouse.move(from.x + 10, to.y + 5)
  await page.mouse.up()
  await expect
    .poll(() => sent)
    .toEqual([{ from: ["R1", "R2", "R3"], to: ["R3", "R1", "R2"] }])
  await expect(names(page).first()).toContainText("1Another service")
})

/** The rules on a phone, with one finger. */
async function phone(browser: Browser, height = 812) {
  const context = await browser.newContext({
    viewport: { width: 375, height },
    hasTouch: true,
    isMobile: true,
  })
  const page = await context.newPage()
  await page.emulateMedia({ reducedMotion: "reduce" })
  await mockApi(page, { authenticated: true })
  const sent = await mockRules(page)
  await page.goto("/fugu?tab=rules")
  await expect(names(page)).toContainText(START)
  const touch = await context.newCDPSession(page)
  const finger = (type: "touchStart" | "touchMove" | "touchEnd", y?: number) =>
    touch.send("Input.dispatchTouchEvent", {
      type,
      touchPoints: y === undefined ? [] : [{ x, y }],
    })
  let x = 0
  /** Scrolls until the handle is at `y`, and gives its middle. */
  const handleAt = async (name: string, y: number) => {
    const handle = page.getByRole("button", { name: `Move ${name}` })
    // Not hover(), which scrolls as well.
    await expect(async () => {
      await handle.evaluate((element, y) => {
        element.closest("main")!.scrollTop +=
          element.getBoundingClientRect().top - y
      }, y)
      await page.waitForTimeout(200)
      const { y: now } = (await handle.boundingBox())!
      expect(Math.abs(now - y)).toBeLessThan(2)
    }).toPass()
    const box = (await handle.boundingBox())!
    x = box.x + box.width / 2
    return box.y + box.height / 2
  }
  const scrolled = () =>
    page.locator("main").evaluate((element) => element.scrollTop)
  return { context, page, sent, finger, handleAt, scrolled }
}

test("a finger drags a rule on a phone", async ({ browser }) => {
  const { context, page, sent, finger, handleAt, scrolled } =
    await phone(browser)
  // The rows end far above the edge that scrolls.
  const from = await handleAt("Office", 120)
  // The actions stay in sight.
  for (const action of ["Edit", "Switch Off", "Delete"]) {
    await expect(
      page.getByRole("button", { name: `${action} Office` })
    ).toBeInViewport({ ratio: 1 })
  }
  const before = await scrolled()
  const row = (await names(page).nth(1).boundingBox())!
  await finger("touchStart", from)
  await finger("touchMove", from + 25)
  // Past the middle of the tall row, which moves up, and before that of the last one.
  await finger("touchMove", row.y + row.height * 0.5)
  await expect(names(page).nth(1)).toContainText("Office")
  // It stays there, however long the finger rests.
  await page.waitForTimeout(600)
  await expect(names(page).nth(1)).toContainText("Office")
  expect(await scrolled()).toBe(before)
  await finger("touchEnd")
  await expect
    .poll(() => sent)
    .toEqual([{ from: ["R1", "R2", "R3"], to: ["R2", "R1", "R3"] }])
  expect(
    await page.evaluate(
      () => document.documentElement.scrollWidth - window.innerWidth
    )
  ).toBeLessThanOrEqual(0)
  await context.close()
})

test("a finger at the edge scrolls only the way it goes", async ({
  browser,
}) => {
  const { context, page, sent, finger, handleAt, scrolled } = await phone(
    browser,
    500
  )
  // The handle is so close to the bottom that a drag there scrolls.
  const from = await handleAt("Office", 400)
  const before = await scrolled()
  await finger("touchStart", from)
  await finger("touchMove", from - 8)
  await page.waitForTimeout(600)
  expect(await scrolled()).toBe(before)
  await finger("touchMove", from + 16)
  await expect.poll(scrolled).toBeGreaterThan(before + 100)
  await expect(names(page).nth(2)).toContainText("Office")
  await finger("touchEnd")
  await expect
    .poll(() => sent)
    .toEqual([{ from: ["R1", "R2", "R3"], to: ["R2", "R3", "R1"] }])
  await context.close()
})

test("the arrow keys move a rule", async ({ page }) => {
  await mockApi(page, { authenticated: true })
  const sent = await mockRules(page)
  await page.goto("/fugu?tab=rules")
  const handle = page.getByRole("button", { name: "Move Office" })
  await handle.press("ArrowDown")
  await handle.press("ArrowDown")
  await expect(page.getByText("Position 3 of 3")).toBeAttached()
  await expect(handle).toBeFocused()
  await expect.poll(() => sent.length).toBe(1)
  expect(sent[0]).toEqual({ from: ["R1", "R2", "R3"], to: ["R2", "R3", "R1"] })
  await expect(handle).toBeFocused()

  // Escape puts it back, and nothing is saved.
  await handle.press("Home")
  await expect(names(page).first()).toContainText("Office")
  await handle.press("Escape")
  await expect(names(page).first()).toContainText("Admin pages")
  await handle.blur()
  expect(sent).toHaveLength(1)
})

test("an order made from an older list is not saved", async ({ page }) => {
  await mockApi(page, { authenticated: true })
  await mockRules(page)
  await page.goto("/fugu?tab=rules")
  await expect(names(page)).toContainText(START)
  // Another admin is faster.
  await page.evaluate(() =>
    fetch("/api/v1/fugu/rules/order", {
      method: "PUT",
      body: JSON.stringify({
        from: ["R1", "R2", "R3"],
        to: ["R3", "R2", "R1"],
      }),
    })
  )
  await page.getByRole("button", { name: "Move Office" }).press("ArrowDown")
  await expect(
    page.getByRole("alert").filter({ hasText: CHANGED })
  ).toBeVisible()
  await expect(names(page)).toContainText([...START].reverse())
})

test("the filter shows one action, and keeps the order still", async ({
  page,
}) => {
  await mockApi(page, { authenticated: true })
  const sent = await mockRules(page)
  await page.goto("/fugu?tab=rules")
  const filter = page.getByRole("group", { name: "Filter by action" })
  await filter.getByRole("button", { name: "Deny" }).click()
  await expect(names(page)).toHaveCount(2)
  await expect(names(page).first()).toContainText("2Admin pages")
  const handle = page.getByRole("button", { name: "Move Admin pages" })
  await expect(handle).toHaveAttribute("aria-disabled", "true")
  await handle.press("ArrowDown")
  await handle.blur()
  await expect(names(page).first()).toContainText("Admin pages")
  await filter.getByRole("button", { name: "Allow" }).click()
  await expect(names(page)).toContainText(["Office"])
  expect(sent).toEqual([])
})

test("a long condition opens in the table", async ({ page }) => {
  await mockApi(page, { authenticated: true })
  await mockRules(page)
  await page.route("**/api/v1/fugu/rules", (route) =>
    route.fulfill({
      json: [
        {
          id: "R1",
          name: "Scanners",
          action: "deny",
          enabled: true,
          any: ["sqlmap", "nikto", "nuclei", "masscan"].map((value) => [
            { field: "user_agent", is: "contains", value },
          ]),
          since: new Date().toISOString(),
          matches: 0,
        },
      ],
    })
  )
  await page.goto("/fugu?tab=rules")
  const row = names(page).first()
  await expect(row.getByText("nuclei").last()).toBeVisible()
  await expect(row).not.toContainText("masscan")
  await row.getByRole("button", { name: "Show All" }).click()
  await expect(row.getByText("masscan").last()).toBeVisible()
})
