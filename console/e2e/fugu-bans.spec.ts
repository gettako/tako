import { expect, test } from "@playwright/test"

import {
  MOCK_NODE,
  MOCK_PROJECT,
  MOCK_SERVICE,
  mockApi,
} from "./fixtures/mock-api"

test("a service shows who is banned, for how long, and that a change waits", async ({
  page,
}) => {
  await mockApi(page, { authenticated: true })
  const node = {
    installed: true,
    applying: true,
    queued: true,
    removing: false,
    error: "",
    usage: {},
    rules: {},
  }
  const settings = {
    mode: "block",
    profile: "strict",
    failClosed: false,
    ban: "30m",
    exclusions: [],
  }
  const inMs = (ms: number) => new Date(Date.now() + ms).toISOString()
  let bans = [
    {
      id: "B1",
      address: "2001:db8::/64",
      since: inMs(-60_000),
      until: inMs(90 * 60_000),
      manual: true,
    },
    {
      id: "B2",
      address: "203.0.113.7",
      since: inMs(-60_000),
      until: inMs(3_000),
      manual: false,
    },
  ]
  await page.route("**/api/v1/services/*/fugu", (route) =>
    route.fulfill({
      json: {
        ...settings,
        node,
        bans,
        checks: { count: 1234, p50Ms: 5, p95Ms: 250 },
      },
    })
  )
  await page.route("**/api/v1/fugu/events*", (route) =>
    route.fulfill({ json: [] })
  )
  await page.goto(
    `/projects/${MOCK_PROJECT.id}/services/${MOCK_SERVICE.id}?tab=fugu`
  )

  await expect(
    page.getByText("Applying changes, the next ones wait...")
  ).toBeVisible()
  await page.getByRole("button", { name: "Settings", exact: true }).click()
  await expect(
    page.getByText(
      "1,234 checks in the last hour: half took up to 5 ms, 95% up to 250 ms or more."
    )
  ).toBeVisible()
  await page.getByRole("button", { name: "Rules", exact: true }).click()
  const list = page.getByRole("region", { name: "Banned Addresses" })
  await expect(list.getByRole("listitem")).toHaveText([
    /^2001:db8::\/64 by hand1h (30|29)m leftLift$/,
    /^203\.0\.113\.7\ds leftLift$/,
  ])
  // It goes when its time is over, before the server is asked again.
  await expect(list.getByText("203.0.113.7")).toBeHidden()

  node.applying = node.queued = false
  await page.route("**/api/v1/services/*/fugu/bans/B1", (route) => {
    expect(route.request().method()).toBe("DELETE")
    bans = []
    return route.fulfill({ json: { ...settings, node, bans } })
  })
  await list
    .getByRole("button", { name: "Lift the ban of 2001:db8::/64" })
    .click()
  await expect(list).toBeHidden()
  await expect(page.getByText(/Applying changes/)).toBeHidden()
})

test("an uninstall that still runs shows after a reload", async ({ page }) => {
  await mockApi(page, { authenticated: true })
  let removing = true
  await page.route("**/api/v1/nodes/*/fugu", (route) =>
    route.fulfill({
      json: {
        installed: removing,
        applying: removing,
        queued: false,
        removing,
        error: "",
        usage: {},
        rules: {},
      },
    })
  )
  await page.goto(`/nodes/${MOCK_NODE.id}?tab=fugu`)
  await expect(
    page.getByText("Uninstalling, requests are checked until then...")
  ).toBeVisible()
  await expect(
    page.getByRole("button", { name: "Uninstall Fugu" })
  ).toBeDisabled()
  removing = false
  await expect(page.getByText("Not installed", { exact: true })).toBeVisible()
})
