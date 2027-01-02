import { expect, test } from "@playwright/test"

import { mockApi, MOCK_PROJECT, MOCK_SERVICE } from "./fixtures/mock-api"

const url = `/projects/${MOCK_PROJECT.id}/services/${MOCK_SERVICE.id}`
const domain = MOCK_SERVICE.domains[0]
const edge = "198.51.100.10"
const node = "203.0.113.10"
const visitor = "192.0.2.12"
const record = `A ${domain} ${node}`

test("shows the address Fugu recorded before an automatic ban is saved", async ({
  page,
}) => {
  await mockApi(page, { authenticated: true })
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
  await page.route("**/domains/dns-check", (route) =>
    route.fulfill({
      json: { status: "resolves_elsewhere", resolvedIps: [edge], record },
    })
  )
  await page.route("**/api/v1/fugu/events*", (route) =>
    route.fulfill({
      json: [
        {
          id: "event-1",
          seq: 1,
          serviceId: MOCK_SERVICE.id,
          serviceName: MOCK_SERVICE.name,
          projectId: MOCK_PROJECT.id,
          at: new Date(Date.now() - 5000).toISOString(),
          action: "blocked",
          clientIp: edge,
          method: "GET",
          host: domain,
          path: "/",
          rules: [],
        },
      ],
    })
  )
  await page.goto(`${url}?tab=fugu`)
  const address = page.getByText(`Fugu recorded ${edge} as a visitor address`, {
    exact: false,
  })
  await expect(address).toHaveCount(0)
  await page.getByRole("button", { name: "Settings", exact: true }).click()
  await page.getByRole("button", { name: /^30 min/ }).click()
  await expect(address).toBeVisible()
  await expect(
    page.getByRole("link", {
      name: "Configure trusted proxies in Traefik and Fugu.",
    })
  ).toBeVisible()
  await expect(
    page.getByRole("button", { name: "Save", exact: true })
  ).toBeEnabled()
})

test("distinguishes a DNS mismatch from a recorded proxy address in rate limit settings", async ({
  page,
}) => {
  await mockApi(page, { authenticated: true })
  await page.route("**/api/v1/services/*/rate-limit", (route) =>
    route.fulfill({ json: { average: 0, burst: 0 } })
  )
  let sameAddress = true
  let peer = visitor
  await page.route("**/domains/dns-check", (route) =>
    route.fulfill({
      json: {
        status: sameAddress ? "resolves_here" : "resolves_elsewhere",
        resolvedIps: [sameAddress ? node : edge],
        record,
      },
    })
  )
  await page.route("**/api/v1/services/*/access-logs*", (route) =>
    route.fulfill({
      json: [
        {
          nodeId: MOCK_SERVICE.nodeId,
          timestamp: new Date(Date.now() - 5000).toISOString(),
          host: domain,
          clientIp: visitor,
          peerIp: peer,
        },
      ],
    })
  )
  const openLimit = async () => {
    await page.goto(url)
    await page.getByRole("button", { name: "Service Settings" }).click()
    await page
      .getByRole("button", { name: /Domains & Ports/ })
      .first()
      .click()
    const panel = page.locator("form", {
      has: page.getByRole("heading", { name: "Rate Limit" }),
    })
    const checked = page.waitForResponse("**/domains/dns-check")
    await panel.getByRole("button", { name: "On", exact: true }).click()
    await checked
    return panel
  }
  const direct = await openLimit()
  await expect(
    direct.getByText(/visitors behind it share this limit/)
  ).toHaveCount(0)

  sameAddress = false
  const nat = await openLimit()
  await expect(nat.getByText(/does not match the node address/)).toBeVisible()
  await expect(nat.getByText(/Traefik received a connection/)).toHaveCount(0)

  peer = edge
  const proxy = await openLimit()
  await expect(
    proxy.getByText(`Traefik received a connection from ${edge}`, {
      exact: false,
    })
  ).toBeVisible()
  await expect(
    proxy.getByText(/Configure trusted proxies in Traefik/)
  ).toBeVisible()
  await expect(proxy.getByRole("button", { name: "Save" })).toBeEnabled()
})
