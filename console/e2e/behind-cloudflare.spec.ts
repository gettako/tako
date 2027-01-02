import { expect, test } from "@playwright/test"

import { mockApi, MOCK_PROJECT, MOCK_SERVICE } from "./fixtures/mock-api"

// #716
test("turning it on warns of the restart and follows the nodes", async ({
  page,
}) => {
  await mockApi(page, { authenticated: true })
  let sent: unknown
  const node = (id: string, name: string, result: string, error?: string) => ({
    id,
    name,
    result,
    error,
  })
  let state = {
    enabled: false,
    outdated: false,
    applying: false,
    nodes: [] as ReturnType<typeof node>[],
  }
  await page.route("**/api/v1/traefik/cloudflare", (route) => {
    if (route.request().method() === "PUT") {
      sent = route.request().postDataJSON()
      state = {
        enabled: true,
        outdated: false,
        applying: true,
        nodes: [
          node("n1", "master", "done"),
          node("n2", "worker-a", "waiting"),
          node("n3", "worker-b", "offline"),
        ],
      }
    }
    return route.fulfill({ json: state })
  })
  await page.goto("/settings#cloudflare")
  const section = page.locator("#cloudflare")
  await expect(section).toBeInViewport()

  await section.getByRole("button", { name: "Turn On" }).click()
  const dialog = page.getByRole("dialog")
  await expect(dialog).toContainText("unreachable for a few seconds")
  expect(sent).toBeUndefined()
  await dialog.getByRole("button", { name: "Turn On and Restart" }).click()

  const nodes = section.getByRole("list")
  await expect(nodes).toContainText("worker-aWaiting")
  await expect(nodes).toContainText("worker-bOffline: it gets the change")
  expect(sent).toEqual({ enabled: true })
  await expect(
    section.getByRole("button", { name: "Restarting Traefik..." })
  ).toBeDisabled()

  state = {
    ...state,
    applying: false,
    nodes: [
      node("n1", "master", "done"),
      node("n2", "worker-a", "failed", "traefik.yml has no entry point web"),
    ],
  }
  await expect(nodes).toContainText(
    "worker-aFailed: traefik.yml has no entry point web"
  )
  await expect(section.getByRole("button", { name: "Turn Off" })).toBeEnabled()
})

test("another list of networks waits for an admin", async ({ page }) => {
  await mockApi(page, { authenticated: true })
  await page.route("**/api/v1/traefik/cloudflare", (route) =>
    route.fulfill({
      json: { enabled: true, outdated: true, applying: false, nodes: [] },
    })
  )
  await page.goto("/settings")
  await page.getByRole("button", { name: "Update Networks" }).click()
  await expect(page.getByRole("dialog")).toContainText("Traefik restarts")
})

test("the warning of a domain leads to the switch until its node has it", async ({
  page,
}) => {
  await mockApi(page, { authenticated: true })
  await page.route("**/api/v1/services/*/rate-limit", (route) =>
    route.fulfill({ json: { average: 50, burst: 100 } })
  )
  await page.route("**/domains/dns-check", (route) =>
    route.fulfill({
      json: {
        status: "resolves_elsewhere",
        resolvedIps: ["104.16.1.1"],
        record: "A app.example.com 203.0.113.10",
        cloudflare: true,
      },
    })
  )
  await page.route("**/api/v1/services/*/access-logs*", (route) =>
    route.fulfill({ json: [] })
  )
  let result = "offline"
  await page.route("**/api/v1/traefik/cloudflare", (route) =>
    route.fulfill({
      json: {
        enabled: true,
        outdated: false,
        applying: false,
        nodes: [{ id: MOCK_SERVICE.nodeId, name: "master", result }],
      },
    })
  )
  const open = async () => {
    await page.goto(`/projects/${MOCK_PROJECT.id}/services/${MOCK_SERVICE.id}`)
    await page.getByRole("button", { name: "Service Settings" }).click()
    const checked = page.waitForResponse("**/domains/dns-check")
    await page
      .getByRole("button", { name: /Domains & Ports/ })
      .first()
      .click()
    await expect(
      page.getByText("Counted for each visitor address")
    ).toBeVisible()
    await checked
  }
  const link = page.getByRole("link", {
    name: "Turn on Behind Cloudflare in Settings.",
  })
  await open()
  await expect(link).toHaveAttribute("href", "/settings#cloudflare")
  result = "done"
  await open()
  await expect(link).toHaveCount(0)
})
