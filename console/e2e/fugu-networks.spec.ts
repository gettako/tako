import { expect, test, type Page } from "@playwright/test"

import {
  MOCK_PROJECT,
  MOCK_SERVICE,
  MOCK_USER,
  mockApi,
} from "./fixtures/mock-api"

const OWN = "this includes your own address, 203.0.113.50. Allow that one first"

/** A small copy of what the server keeps. */
async function openAddresses(page: Page) {
  let list: Record<string, unknown>[] = [
    {
      id: "B1",
      kind: "ban",
      network: "198.51.100.0/24",
      since: new Date().toISOString(),
      until: new Date(Date.now() + 90 * 60_000).toISOString(),
    },
    {
      id: "B2",
      kind: "ban",
      network: "192.0.2.1/32",
      since: new Date().toISOString(),
    },
  ]
  const sent: unknown[] = []
  await page.route("**/api/v1/fugu/networks", (route) => {
    if (route.request().method() === "POST") {
      const entry = route.request().postDataJSON()
      sent.push(entry)
      if (
        entry.kind === "ban" &&
        entry.network.startsWith("203.") &&
        !list.some((n) => n.kind === "allow")
      ) {
        return route.fulfill({ status: 400, json: { error: OWN } })
      }
      list = [
        { ...entry, id: `N${sent.length}`, since: new Date().toISOString() },
        ...list,
      ]
    }
    return route.fulfill({ json: list })
  })
  await page.route("**/api/v1/fugu/networks/*", (route) => {
    const id = route.request().url().split("/").at(-1)
    list = list.filter((n) => n.id !== id)
    return route.fulfill({ json: list })
  })
  await page.route("**/api/v1/fugu/pro", (route) =>
    route.fulfill({ json: { installed: false } })
  )
  await page.goto("/fugu?tab=addresses")
  return sent
}

// #586
test("networks are banned and allowed for all services", async ({ page }) => {
  await mockApi(page, { authenticated: true })
  const sent = await openAddresses(page)
  const banned = page.getByRole("region", { name: "Banned" })
  const allowed = page.getByRole("region", { name: "Always allowed" })
  await expect(banned.getByRole("listitem")).toHaveText([
    /^198\.51\.100\.0\/241h (30|29)m leftLift$/,
    /^192\.0\.2\.1PermanentLift$/,
  ])
  await expect(allowed).toContainText("Add your own address")

  // The size is there before anything is saved.
  const network = banned.getByLabel("Address or network")
  await network.fill("203.0.113.0/24")
  await expect(banned.getByText("256 addresses")).toBeVisible()
  expect(sent).toEqual([])
  await banned.getByRole("combobox", { name: "Ban for" }).click()
  await page.getByRole("option", { name: "Permanent" }).click()
  await banned.getByRole("button", { name: "Ban", exact: true }).click()
  await expect(banned.getByRole("alert")).toContainText("your own address")

  await allowed.getByLabel("Address or network").fill("203.0.113.50")
  await allowed.getByRole("button", { name: "Allow" }).click()
  await expect(allowed.getByRole("listitem")).toHaveCount(1)
  await banned.getByRole("button", { name: "Ban", exact: true }).click()
  await expect(banned.getByRole("listitem")).toHaveCount(3)
  await expect(network).toHaveValue("")
  expect(sent.slice(1)).toEqual([
    { kind: "allow", network: "203.0.113.50" },
    { kind: "ban", network: "203.0.113.0/24", minutes: 0 },
  ])

  await banned
    .getByRole("button", { name: "Lift the ban of 192.0.2.1", exact: true })
    .click()
  await expect(banned.getByRole("listitem")).toHaveCount(2)
})

test("a member sees the addresses and cannot change them", async ({ page }) => {
  await mockApi(page, { authenticated: true })
  await page.route("**/api/v1/auth/me", (route) =>
    route.fulfill({
      json: { authenticated: true, user: { ...MOCK_USER, role: "member" } },
    })
  )
  await openAddresses(page)
  const banned = page.getByRole("region", { name: "Banned" })
  await expect(banned.getByRole("listitem")).toHaveCount(2)
  await expect(page.getByLabel("Address or network")).toHaveCount(0)
  await expect(banned.getByRole("button")).toHaveCount(0)
})

test("a service refuses paths and user agents of its own", async ({ page }) => {
  await mockApi(page, { authenticated: true })
  const saved = {
    mode: "block",
    profile: "standard",
    failClosed: false,
    ban: "",
    allow: [],
    exclusions: [],
    blockPaths: ["/.env"],
    blockAgents: [],
  }
  const rest = {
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
  }
  let sent: object | undefined
  await page.route("**/api/v1/services/*/fugu", (route) => {
    if (route.request().method() === "PUT")
      sent = route.request().postDataJSON()
    return route.fulfill({ json: { ...saved, ...rest, ...sent } })
  })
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
          path: "/.env",
          rules: [{ name: "fugu:path", variables: [] }],
        },
      ],
    })
  )
  await page.goto(
    `/projects/${MOCK_PROJECT.id}/services/${MOCK_SERVICE.id}?tab=fugu`
  )
  const paths = page.getByLabel("Paths to refuse, with everything below them")
  await expect(paths).toHaveValue("/.env")
  // It is the choice of the operator, so there is no rule to skip.
  await expect(page.getByText("Blocked path")).toBeVisible()
  await expect(page.getByRole("button", { name: "Not an Attack" })).toHaveCount(
    0
  )
  await expect(page.getByText("Rule skipped")).toHaveCount(0)

  await paths.fill("/.env\n/wp-admin\n")
  await page
    .getByLabel("User agents to refuse, by a part of their name")
    .fill("sqlmap")
  await page.getByRole("button", { name: "Save", exact: true }).click()
  await expect
    .poll(() => sent)
    .toEqual({
      ...saved,
      blockPaths: ["/.env", "/wp-admin"],
      blockAgents: ["sqlmap"],
    })
})
