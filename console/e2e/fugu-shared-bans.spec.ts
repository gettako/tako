import { expect, test, type Page } from "@playwright/test"

import {
  MOCK_PROJECT,
  MOCK_SERVICE,
  MOCK_USER,
  mockApi,
} from "./fixtures/mock-api"

const inMs = (ms: number) => new Date(Date.now() + ms).toISOString()

const FROM = [
  { id: "shop", name: "shop", projectId: MOCK_PROJECT.id },
  { id: "blog", name: "blog", projectId: MOCK_PROJECT.id },
]

const SHARED = {
  id: "B2",
  address: "203.0.113.7",
  since: inMs(-60_000),
  until: inMs(90.5 * 60_000),
  from: FROM,
}

/** A small copy of what the server keeps. */
async function mockSharing(page: Page, isPro = true) {
  await page.route("**/api/v1/fugu/pro", (route) =>
    route.fulfill({
      json: isPro
        ? { installed: true, status: { pro: true } }
        : { installed: false },
    })
  )
  const sent: unknown[] = []
  let state = {
    enabled: false,
    except: [] as string[],
    yourAddress: "198.51.100.7",
    bans: [] as (typeof SHARED)[],
  }
  await page.route("**/api/v1/fugu/shared-bans**", (route) => {
    const request = route.request()
    if (request.method() === "DELETE") {
      sent.push(new URL(request.url()).pathname.split("/").at(-1))
      state = { ...state, bans: [] }
    }
    if (request.method() === "PUT") {
      const next = request.postDataJSON()
      sent.push(next)
      if (next.except.includes("office")) {
        return route.fulfill({
          status: 400,
          json: { error: '"office" is not an address or network' },
        })
      }
      state = {
        ...state,
        enabled: next.enabled,
        except: next.except.map((x: string) =>
          x.includes("/") ? x : `${x}/32`
        ),
        bans: next.enabled ? [SHARED] : [],
      }
    }
    return route.fulfill({ json: state })
  })
  return sent
}

// #723
test("an admin turns shared bans on, lifts one and turns them off", async ({
  page,
}) => {
  await mockApi(page, { authenticated: true })
  const sent = await mockSharing(page)
  await page.goto("/fugu?tab=rules")
  const panel = page.getByRole("region", { name: "Shared Bans" })
  await panel.getByRole("button", { name: "Turn On" }).click()
  const dialog = page.getByRole("dialog")
  const never = dialog.getByRole("list", { name: "Never shared" })
  const input = dialog.getByLabel("Address or network")
  // The own address is there before anybody can lock themselves out.
  await expect(never.getByRole("listitem")).toHaveText([
    "198.51.100.7Your address",
  ])
  await input.fill("office")
  await dialog.getByRole("button", { name: "Turn On" }).click()
  await expect(dialog.getByRole("alert")).toContainText("not an address")
  await input.fill("192.0.2.0/24")
  await input.press("Enter")
  await expect(never.getByRole("listitem")).toHaveCount(2)
  await dialog.getByRole("button", { name: "Remove 198.51.100.7" }).click()
  await dialog.getByRole("button", { name: "Add My Address" }).click()
  await dialog.getByRole("button", { name: "Turn On" }).click()
  await expect(dialog).toBeHidden()

  await expect(
    panel.getByRole("row", { name: "203.0.113.7" }).getByRole("cell")
  ).toHaveText([
    /^203\.0\.113\.7/,
    "shop and blog",
    "1m ago",
    /^In 1h (30|29)m$/,
    "Lift Everywhere",
  ])
  await panel.getByRole("button", { name: "Never Shared 2" }).click()
  await expect(never.getByRole("listitem")).toHaveText([
    "192.0.2.0/24",
    "198.51.100.7Your address",
  ])
  await dialog.getByRole("button", { name: "Cancel" }).click()
  await panel
    .getByRole("button", { name: "Lift the ban of 203.0.113.7 everywhere" })
    .click()
  await expect(
    panel.getByText("No address is banned everywhere now.")
  ).toBeVisible()

  await panel.getByRole("button", { name: "Turn Off" }).click()
  await page
    .getByRole("alertdialog")
    .or(page.getByRole("dialog"))
    .getByRole("button", { name: "Turn Off" })
    .click()
  await expect(panel.getByRole("button", { name: "Turn On" })).toBeVisible()
  expect(sent.slice(1)).toEqual([
    { enabled: true, except: ["192.0.2.0/24", "198.51.100.7"] },
    "B2",
    { enabled: false, except: ["192.0.2.0/24", "198.51.100.7/32"] },
  ])
})

test("nobody is offered shared bans without Tako Pro", async ({ page }) => {
  await mockApi(page, { authenticated: true })
  await mockSharing(page, false)
  await page.goto("/fugu?tab=rules")
  await expect(page.getByRole("region", { name: "Rules" })).toBeVisible()
  await expect(page.getByRole("region", { name: "Shared Bans" })).toBeHidden()
})

test("a member sees the shared bans and changes nothing", async ({ page }) => {
  await mockApi(page, { authenticated: true })
  await page.route("**/api/v1/auth/me", (route) =>
    route.fulfill({
      json: { authenticated: true, user: { ...MOCK_USER, role: "member" } },
    })
  )
  await mockSharing(page)
  await page.route("**/api/v1/fugu/shared-bans", (route) =>
    route.fulfill({ json: { enabled: true, except: [], bans: [SHARED] } })
  )
  await page.goto("/fugu?tab=rules")
  const panel = page.getByRole("region", { name: "Shared Bans" })
  await expect(panel.getByRole("table")).toContainText("203.0.113.7")
  await expect(panel.getByRole("button")).toHaveCount(0)
  await expect(panel.getByRole("textbox")).toHaveCount(0)
})

test("a service says where a shared ban came from", async ({ page }) => {
  await mockApi(page, { authenticated: true })
  const { from: sharedFrom, ...ban } = SHARED
  await page.route("**/api/v1/services/*/fugu", (route) =>
    route.fulfill({
      json: {
        mode: "block",
        profile: "standard",
        failClosed: false,
        ban: "4h",
        exclusions: [],
        node: {
          installed: true,
          applying: false,
          queued: false,
          removing: false,
          error: "",
          usage: {},
          rules: {},
        },
        bans: [{ ...ban, manual: false, sharedFrom }],
      },
    })
  )
  await page.route("**/api/v1/fugu/events*", (route) =>
    route.fulfill({ json: [] })
  )
  await page.goto(
    `/projects/${MOCK_PROJECT.id}/services/${MOCK_SERVICE.id}?tab=fugu`
  )
  const list = page.getByRole("region", { name: "Banned Addresses" })
  await expect(list.getByRole("listitem")).toContainText(
    "203.0.113.7 shared from shop and blog"
  )
  await expect(list.getByRole("link", { name: "blog" })).toHaveAttribute(
    "href",
    `/projects/${MOCK_PROJECT.id}/services/blog?tab=fugu`
  )
  await expect(list.getByRole("button", { name: "everywhere" })).toHaveText(
    "Lift Everywhere"
  )
})
