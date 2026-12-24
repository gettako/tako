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
  const server = { current: run(state), down: false }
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
  await page.getByRole("button", { name: "Actions for" }).click()
  await expect(
    page.getByRole("menuitem", { name: "Update node" })
  ).toHaveAttribute("aria-disabled", "true")
  await page.keyboard.press("Escape")

  // It ends while the page is open: the result stays until it is dismissed.
  server.current = run("succeeded")
  await page.getByRole("button", { name: "Dismiss" }).click({ timeout: 10_000 })
  await expect(page.getByText("Update to 0123456")).toBeHidden()

  await page.reload()
  await page.getByRole("button", { name: "Actions for" }).click()
  await expect(
    page.getByRole("menuitem", { name: "Update node" })
  ).not.toHaveAttribute("aria-disabled", "true")
  await expect(page.getByText("Update to 0123456")).toBeHidden()
})
