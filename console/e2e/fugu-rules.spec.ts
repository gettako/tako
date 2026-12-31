import { expect, test, type Page } from "@playwright/test"

import {
  MOCK_PROJECT,
  MOCK_SERVICE,
  MOCK_USER,
  mockApi,
} from "./fixtures/mock-api"

const OWN =
  "this includes your own address, 203.0.113.50. Put a rule that allows it first"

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
  await expect(panel.getByRole("button")).toHaveCount(0)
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
  const panel = page.getByRole("region", { name: "Rules" })
  await expect(panel.locator("tbody tr")).toHaveCount(2)
  await expect(panel.getByText("Another service")).toHaveCount(0)
  await panel.getByRole("button", { name: "Add Rule" }).click()
  await expect(
    page.getByRole("dialog").getByLabel("Service", { exact: true })
  ).toContainText(MOCK_SERVICE.name)
  await page.keyboard.press("Escape")

  // It is the choice of the operator, so there is no rule to skip.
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
