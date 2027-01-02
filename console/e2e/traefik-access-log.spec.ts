import { expect, test } from "@playwright/test"

import { mockApi, MOCK_NODE } from "./fixtures/mock-api"

// #393: the access log of Traefik can be turned off, and the Live page says so.
test("turning the access log off warns of the restart and shows what each node did", async ({
  page,
}) => {
  await mockApi(page, { authenticated: true })
  let sent: unknown
  let enabled = true
  await page.route("**/api/v1/traefik/access-log", (route) => {
    if (route.request().method() !== "PUT") {
      return route.fulfill({ json: { enabled } })
    }
    sent = route.request().postDataJSON()
    enabled = false
    return route.fulfill({
      json: {
        enabled: false,
        nodes: [
          { id: "node-1", name: "master", result: "changed" },
          {
            id: "node-2",
            name: "worker-a",
            result: "offline",
            error: "it gets the change when it connects again",
          },
        ],
      },
    })
  })
  await page.goto("/settings")

  await page.getByRole("button", { name: "Turn Off" }).click()
  const dialog = page.getByRole("dialog")
  await expect(dialog).toContainText("unreachable for a few seconds")
  await dialog.getByRole("button", { name: "Turn Off and Restart" }).click()

  const nodes = page.getByRole("list", { name: "Nodes" })
  await expect(nodes).toContainText("master")
  expect(sent).toEqual({ enabled: false })
  await expect(nodes).toContainText("Restarted")
  await expect(nodes).toContainText(
    "Offline: it gets the change when it connects again"
  )
  await expect(
    page.locator("#access-log").getByRole("button", { name: "Turn On" })
  ).toBeVisible()
})

test("the live page says the access log is off and links to the setting", async ({
  page,
}) => {
  await mockApi(page, { authenticated: true })
  await page.route("**/api/v1/traefik/access-log", (route) =>
    route.fulfill({ json: { enabled: false } })
  )
  await page.goto("/live")

  await expect(
    page.getByText(
      "The Traefik access log is off, so this page shows no traffic."
    )
  ).toBeVisible()
  await expect(
    page.getByRole("link", { name: "Turn it on in Settings" })
  ).toHaveAttribute("href", "/settings")
})

test("the node shows Traefik restarting and recovers after an ingress event", async ({
  page,
}) => {
  await mockApi(page, { authenticated: true })
  let node = { ...MOCK_NODE, ingressStatus: "restarting" }
  const recovery = Promise.withResolvers<void>()
  let connected = false
  await page.route("**/api/v1/nodes", (route) =>
    route.fulfill({ json: [node] })
  )
  await page.route(`**/api/v1/nodes/${node.id}`, (route) =>
    route.fulfill({ json: node })
  )
  await page.route("**/api/v1/events/nodes", async (route) => {
    let body = `event: snapshot\ndata: ${JSON.stringify([node])}\n\n`
    if (connected) {
      await recovery.promise
      body = `event: node.ingress_changed\ndata: ${JSON.stringify({ node_id: node.id })}\n\n`
    }
    connected = true
    await route.fulfill({
      status: 200,
      contentType: "text/event-stream",
      body,
    })
  })
  try {
    await page.goto(`/nodes/${node.id}`)
    await expect(page.getByText("Traefik restarting")).toBeVisible()
    await expect(page.getByText("Ingress down")).toHaveCount(0)
    node = { ...node, ingressStatus: "active" }
  } finally {
    recovery.resolve()
  }
  await expect(page.getByText("Traefik restarting")).toHaveCount(0)
  await expect(page.getByText("Ingress down")).toHaveCount(0)
})
