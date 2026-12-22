import { expect, test } from "@playwright/test"

import { mockApi, MOCK_NODE } from "./fixtures/mock-api"

test("drains a node, says what stays, and follows it until it is empty", async ({
  page,
}) => {
  await mockApi(page, { authenticated: true })
  const worker = {
    ...MOCK_NODE,
    id: "node-2",
    name: "worker-a",
    role: "worker",
    servicesCount: 2,
    draining: false,
    drained: false,
  }
  const busy = { ...MOCK_NODE, id: "node-3", name: "worker-b", draining: true }
  await page.route("**/api/v1/nodes", (route) =>
    route.fulfill({ json: [MOCK_NODE, worker, busy] })
  )
  await page.route("**/api/v1/events/nodes**", (route) =>
    route.fulfill({
      contentType: "text/event-stream",
      body: `event: snapshot\ndata: ${JSON.stringify([MOCK_NODE, worker, busy])}\n\n`,
    })
  )
  await page.route("**/api/v1/nodes/node-2", (route) =>
    route.fulfill({ json: worker })
  )
  const web = { id: "web", name: "web", projectId: "p", blockers: [] }
  const db = {
    id: "db",
    name: "main-db",
    projectId: "p",
    blockers: ["it is a database, and its data would stay behind"],
  }
  await page.route("**/nodes/node-2/drain/preview?targetNodeId=node-1", (r) =>
    r.fulfill({
      json: {
        services: [web, db],
        domains: [
          {
            domain: "shop.test",
            dns: { status: "resolves_elsewhere", resolvedIps: ["203.0.113.9"] },
          },
        ],
      },
    })
  )
  let sent: unknown
  await page.route("**/nodes/node-2/drain", (route) => {
    if (route.request().method() === "DELETE") {
      worker.draining = worker.drained = false
      return route.fulfill({ status: 204 })
    }
    sent = route.request().postDataJSON()
    worker.draining = true
    worker.servicesCount = 1
    return route.fulfill({
      status: 202,
      json: { services: [{ ...web, deploymentId: "dep-1" }, db] },
    })
  })

  await page.goto("/nodes/node-2")
  await page.getByRole("button", { name: "Actions" }).click()
  await page.getByRole("menuitem", { name: "Drain node" }).click()
  const dialog = page.getByRole("dialog")
  await dialog.getByLabel("Target node").click()
  await expect(page.getByRole("option", { name: /worker-b/ })).toHaveCount(0)
  await page.getByRole("option", { name: /tako-master/ }).click()
  await expect(dialog.getByText(/main-db: it is a database/)).toBeVisible()
  await expect(dialog.getByText(/shop.test/)).toBeVisible()
  await dialog.getByRole("button", { name: "Drain and move services" }).click()
  await expect(dialog.getByText("Moving web to tako-master.")).toBeVisible()
  await expect(dialog.getByText(/main-db: it is a database/)).toBeVisible()
  expect(sent).toEqual({ targetNodeId: "node-1" })
  await dialog.getByRole("button", { name: "Close" }).first().click()

  await expect(page.getByText("1 service is still here.")).toBeVisible()
  worker.servicesCount = 0
  worker.drained = true
  await expect(page.getByText(/This node is empty/)).toBeVisible({
    timeout: 8000,
  })
  await expect(page.getByText("Drained", { exact: true })).toBeVisible()
  await page.screenshot({ path: process.env.SHOT ?? "test-results/drain.png" })

  await page.getByRole("button", { name: "Stop draining" }).click()
  await expect(page.getByText(/This node is empty/)).toHaveCount(0)
})
