import { expect, test, type Page } from "@playwright/test"

import { mockApi, MOCK_NODE } from "./fixtures/mock-api"

const run = (state: "running" | "succeeded") => ({
  id: "ota-1",
  target: "0123456789abcdef",
  state,
  nodes: [
    {
      nodeId: MOCK_NODE.id,
      name: MOCK_NODE.name,
      master: true,
      state: state === "running" ? "updating" : "succeeded",
    },
  ],
})

/** The server's latest run; assign `current` to move it on. */
async function serveRun(page: Page, state: "running" | "succeeded") {
  const server: {
    current: ReturnType<typeof run> & { tag?: string }
    down: boolean
  } = { current: run(state), down: false }
  await mockApi(page)
  await page.route("**/api/v1/system/ota", (route) =>
    server.down
      ? route.abort()
      : route.fulfill({ json: { run: server.current } })
  )
  return server
}

// An update runs on the server, so a page that did not start it must hold its button too.
test("a running update holds the update button after a reload", async ({
  page,
}) => {
  const server = await serveRun(page, "running")
  await page.goto("/settings")
  const button = page.getByRole("button", { name: "Updating..." })
  await expect(button).toBeVisible()
  await page.reload()
  await button.click()

  const dialog = page.getByRole("dialog")
  await expect(dialog.getByText("Update to 0123456")).toBeVisible()
  await expect(
    dialog.getByRole("button", { name: "Updating..." })
  ).toBeDisabled()

  // The master restarts during its own step: the update still counts as running.
  server.down = true
  await expect(dialog.getByText("The master is restarting")).toBeVisible({
    timeout: 10_000,
  })
  await expect(
    dialog.getByRole("button", { name: "Updating..." })
  ).toBeDisabled()

  server.down = false
  server.current = run("succeeded")
  await expect(
    dialog.getByRole("button", { name: "Start Update" })
  ).toBeEnabled({ timeout: 10_000 })
})

test("an update to a release names it, not its commit", async ({ page }) => {
  const server = await serveRun(page, "succeeded")
  server.current = { ...run("succeeded"), tag: "v0.10.0" }
  await page.route("**/api/v1/system/version", (route) =>
    route.fulfill({
      json: {
        currentVersion: "v0.10.0",
        commit: "0123456789abcdef",
        channel: "stable",
        latestVersion: "v0.10.0",
        updateAvailable: false,
        updateStatus: "up_to_date",
      },
    })
  )
  await page.goto("/settings")
  await expect(page.getByTitle("Commit 0123456")).toHaveText("Tako v0.10.0")
  await page.getByRole("button", { name: "Update Tako" }).click()
  const dialog = page.getByRole("dialog")
  await expect(dialog.getByText("Update to v0.10.0")).toBeVisible()
  await expect(dialog.getByText("v0.10.0", { exact: true })).toBeVisible()
  await expect(dialog.getByText("0123456")).toBeHidden()
})

test("an update cannot start before the server said whether one runs", async ({
  page,
}) => {
  await mockApi(page)
  let answer = () => {}
  const held = new Promise<void>((resolve) => (answer = resolve))
  await page.route("**/api/v1/system/ota", async (route) => {
    await held
    await route.fulfill({ json: { run: null } })
  })
  await page.goto("/settings")
  await page.getByRole("button", { name: "Update Tako" }).click()
  const start = page.getByRole("button", { name: "Start Update" })
  await expect(start).toBeDisabled()
  answer()
  await expect(start).toBeEnabled()
})

test("the nodes page shows a running update after a reload, not an old one", async ({
  page,
}) => {
  const server = await serveRun(page, "running")
  await page.goto("/nodes")
  await expect(page.getByText("Update to 0123456")).toBeVisible()
  await expect(page.getByText("Updating...")).toBeVisible()

  // It ends while the page is open: the result stays until it is dismissed.
  server.current = run("succeeded")
  await page.getByRole("button", { name: "Dismiss" }).click({ timeout: 10_000 })
  await expect(page.getByText("Update to 0123456")).toBeHidden()

  await page.reload()
  await expect(page.getByRole("button", { name: "Actions for" })).toBeVisible()
  await expect(page.getByText("Updating...")).toBeHidden()
  await expect(page.getByText("Update to 0123456")).toBeHidden()
})

test("the update dialog stays short with many nodes, and picks some of them", async ({
  page,
}) => {
  await mockApi(page)
  const nodes = Array.from({ length: 12 }, (_, i) => ({
    ...MOCK_NODE,
    id: `node-${i + 1}`,
    name: i ? `worker-${i}` : MOCK_NODE.name,
  }))
  await page.route("**/api/v1/nodes", (route) => route.fulfill({ json: nodes }))
  await page.route("**/api/v1/events/nodes", (route) =>
    route.fulfill({
      contentType: "text/event-stream",
      body: `event: snapshot\ndata: ${JSON.stringify(nodes)}\n\n`,
    })
  )
  const started: unknown[] = []
  await page.route("**/api/v1/system/ota", (route) => {
    if (route.request().method() !== "POST")
      return route.fulfill({ json: { run: null } })
    started.push(route.request().postDataJSON())
    return route.fulfill({ status: 500, json: { error: "stopped here" } })
  })
  await page.goto("/settings")
  await page.getByRole("button", { name: "Update Tako" }).click()
  const dialog = page.getByRole("dialog")
  await expect(dialog.getByText("all nodes")).toBeVisible()
  await expect(dialog.getByText("worker-3", { exact: true })).toBeHidden()

  await dialog.getByText("Options").click()
  await dialog.getByLabel("worker-3", { exact: true }).check()
  await expect(dialog.getByText("1 of 12 nodes")).toBeVisible()
  await dialog.getByRole("button", { name: "Update 1 node" }).click()
  await expect(dialog.getByRole("alert")).toHaveText("stopped here")
  expect(JSON.stringify(started)).toContain("node-4")
  expect(JSON.stringify(started)).not.toContain("node-5")
})
