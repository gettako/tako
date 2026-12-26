import { expect, test, type Page } from "@playwright/test"

import { mockApi, MOCK_NODE } from "./fixtures/mock-api"

const NEW = "v3.8.3"
const OLD = "v3.8.1"

const worker = (id: string, more: object = {}) => ({
  ...MOCK_NODE,
  id,
  name: id,
  role: "worker",
  ...more,
})

/** Opens the Traefik tab on a cluster whose nodes run the given versions. */
async function openTraefikTab(
  page: Page,
  versions: Record<string, string>,
  upgrade: (id: string) => string | undefined
) {
  await mockApi(page)
  const nodes = [
    MOCK_NODE,
    worker("worker-a"),
    worker("worker-b"),
    worker("worker-gone", { status: "offline", agentConnected: false }),
    worker("worker-plain", { ingressStatus: "disabled" }),
  ]
  await page.route("**/api/v1/nodes", (route) => route.fulfill({ json: nodes }))
  await page.route("**/api/v1/events/nodes", (route) =>
    route.fulfill({
      contentType: "text/event-stream",
      body: `event: snapshot\ndata: ${JSON.stringify(nodes)}\n\n`,
    })
  )
  const nodeOf = (url: string) => new URL(url).pathname.split("/")[4]
  await page.route("**/api/v1/nodes/*/traefik/version", (route) =>
    route.fulfill({
      json: { current: versions[nodeOf(route.request().url())], pinned: NEW },
    })
  )
  const upgraded: string[] = []
  await page.route("**/api/v1/nodes/*/traefik/upgrade", (route) => {
    const id = nodeOf(route.request().url())
    upgraded.push(id)
    const error = upgrade(id)
    return error
      ? route.fulfill({ status: 502, json: { error, status: 502 } })
      : route.fulfill({ json: { success: true, message: "" } })
  })
  await page.goto("/settings")
  await page.getByRole("button", { name: "Update Tako" }).click()
  const dialog = page.getByRole("dialog")
  await dialog.getByRole("button", { name: "Traefik", exact: true }).click()
  const row = (name: string) =>
    dialog.getByRole("listitem").filter({ hasText: name })
  return { dialog, row, upgraded }
}

test("a Traefik update moves only the nodes behind, the master last", async ({
  page,
}) => {
  const versions: Record<string, string> = {
    "node-1": OLD,
    "worker-a": NEW,
    "worker-b": OLD,
  }
  const { dialog, row, upgraded } = await openTraefikTab(
    page,
    versions,
    (id) => {
      versions[id] = NEW
      return undefined
    }
  )
  await expect(row("worker-b")).toContainText(OLD)
  await expect(row("worker-b")).toContainText(NEW)
  await expect(row("worker-a")).not.toContainText(OLD)
  await expect(row("worker-gone")).toContainText("Not connected")
  await expect(row("worker-plain")).toContainText("No Traefik")
  await page.screenshot({ path: "test-results/traefik-before.png" })

  await dialog.getByRole("button", { name: "Update 2 nodes" }).click()
  await expect(row("worker-b").getByLabel("Updating")).toBeVisible()
  await expect(
    dialog.getByRole("button", { name: "Updating..." })
  ).toBeDisabled()
  await expect(row("tako-master").getByLabel("Updated")).toBeVisible()
  await expect(row("worker-b").getByLabel("Updated")).toBeVisible()
  expect(upgraded).toEqual(["worker-b", "node-1"])
  await expect(
    dialog.getByRole("button", { name: "Nothing to update" })
  ).toBeDisabled()
})

// #327: a refused update looked started.
test("a node that refuses the Traefik update says why and stops the rest", async ({
  page,
}) => {
  const versions = { "node-1": OLD, "worker-a": OLD, "worker-b": NEW }
  const { dialog, row, upgraded } = await openTraefikTab(
    page,
    versions,
    () => "The agent did not accept the upgrade"
  )
  await dialog.getByRole("button", { name: "Update 2 nodes" }).click()
  await expect(row("worker-a").getByRole("alert")).toHaveText(
    "The agent did not accept the upgrade"
  )
  await expect(row("tako-master")).toContainText(OLD)
  await expect(dialog.getByLabel("Updated")).toHaveCount(0)
  expect(upgraded).toEqual(["worker-a"])
  await page.screenshot({ path: "test-results/traefik-failed.png" })
})

test("a node that never reports the new Traefik is not shown as updated", async ({
  page,
}) => {
  await page.clock.install()
  const versions = { "node-1": OLD, "worker-a": NEW, "worker-b": NEW }
  const { dialog, row } = await openTraefikTab(page, versions, () => undefined)
  await dialog.getByRole("button", { name: "Update 1 node" }).click()
  await expect(row("tako-master").getByLabel("Updating")).toBeVisible()
  await expect(async () => {
    await page.clock.runFor(10_000)
    await expect(row("tako-master").getByRole("alert")).toContainText(
      "did not report the new version",
      { timeout: 100 }
    )
  }).toPass()
})
