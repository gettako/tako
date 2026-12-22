import { expect, test } from "@playwright/test"

import {
  mockApi,
  MOCK_NODE,
  MOCK_PROJECT,
  MOCK_SERVICE,
} from "./fixtures/mock-api"

const node = (id: string, name: string) => ({ ...MOCK_NODE, id, name })
const NODES = [MOCK_NODE, node("node-2", "worker-a"), node("node-3", "edge")]

test("explains what blocks a move and what a move changes", async ({
  page,
}) => {
  await mockApi(page, { authenticated: true })
  await page.route("**/api/v1/nodes", (route) => route.fulfill({ json: NODES }))
  await page.route("**/api/v1/events/nodes**", (route) =>
    route.fulfill({
      contentType: "text/event-stream",
      body: `event: snapshot\ndata: ${JSON.stringify(NODES)}\n\n`,
    })
  )
  await page.route(`**/move-node/preview?nodeId=node-2`, (route) =>
    route.fulfill({
      json: {
        blockers: [
          "the data in its volume uploads (/data) would stay behind",
          "node worker-a is offline",
        ],
        domains: [],
      },
    })
  )
  await page.route(`**/move-node/preview?nodeId=node-3`, (route) =>
    route.fulfill({
      json: {
        blockers: [],
        domains: [
          {
            domain: "shop.test",
            dns: {
              status: "resolves_elsewhere",
              resolvedIps: ["203.0.113.10"],
              record: "A shop.test 203.0.113.30",
            },
          },
          {
            domain: "ready.test",
            dns: { status: "resolves_here", resolvedIps: ["203.0.113.30"] },
          },
        ],
      },
    })
  )
  let sent: unknown
  await page.route("**/move-node", (route) => {
    sent = route.request().postDataJSON()
    return route.fulfill({ status: 202, json: { id: "dep-1" } })
  })

  await page.goto(`/projects/${MOCK_PROJECT.id}/services/${MOCK_SERVICE.id}`)
  await page.getByRole("button", { name: "Service Settings" }).click()
  await page
    .getByRole("button", { name: /Danger Zone/i })
    .first()
    .click()
  await page.getByRole("button", { name: "Move to node" }).click()

  const dialog = page.getByRole("dialog")
  const move = dialog.getByRole("button", { name: "Move", exact: true })
  const choose = async (name: RegExp) => {
    await dialog.getByLabel("Target node").click()
    await page.getByRole("option", { name }).click()
  }
  await expect(move).toBeDisabled()
  await choose(/worker-a/)
  await expect(dialog.getByText(/volume uploads/)).toBeVisible()
  await expect(move).toBeDisabled()

  await choose(/edge/)
  await expect(
    dialog.getByText(/Create A shop.test 203.0.113.30/)
  ).toBeVisible()
  await expect(dialog.getByText(/ready.test/)).toHaveCount(0)
  await move.click()
  await expect(dialog.getByText(/move to edge has started/)).toBeVisible()
  expect(sent).toEqual({ nodeId: "node-3" })
})
