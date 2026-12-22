import { expect, test } from "@playwright/test"

import {
  mockApi,
  MOCK_NODE,
  MOCK_PROJECT,
  MOCK_SERVICE,
} from "./fixtures/mock-api"

test("shows which services hang off which node, and a broken agent link", async ({
  page,
}) => {
  await mockApi(page, { authenticated: true })
  const worker = (id: string, extra: object = {}) => ({
    ...MOCK_NODE,
    id,
    name: id,
    role: "worker",
    ...extra,
  })
  await page.route("**/api/v1/nodes", (route) =>
    route.fulfill({
      json: [
        MOCK_NODE,
        worker("worker-c"),
        worker("worker-b", {
          status: "offline",
          agentConnected: false,
          lastHeartbeat: new Date(Date.now() - 7_200_000).toISOString(),
        }),
        worker("worker-a", { ingressStatus: "disabled" }),
      ],
    })
  )
  const service = (name: string, nodeId: string, extra: object = {}) => ({
    ...MOCK_SERVICE,
    id: name,
    name,
    slug: name,
    nodeId,
    ...extra,
  })
  await page.route("**/api/v1/services", (route) =>
    route.fulfill({
      json: [
        service("web", MOCK_NODE.id),
        service("api", "worker-b"),
        service("cache", "worker-b", { status: "stopped" }),
        service("queue", "worker-c"),
        service("lost", "gone"),
      ],
    })
  )

  await page.goto("/nodes")
  await page.getByRole("button", { name: "Topology" }).click()

  const broken = page.getByRole("region", { name: "worker-b" })
  await expect(broken.getByRole("listitem")).toHaveText([
    /api/,
    /cache.*stopped/,
  ])
  await expect(page.getByText("Offline, seen 2h ago")).toBeVisible()
  await expect(page.getByRole("region", { name: "worker-a" })).toContainText(
    "No ingress"
  )
  await expect(
    page.getByRole("region", { name: "Services without a node" })
  ).toContainText("lost")

  await broken.getByRole("link", { name: /api/ }).click()
  await expect(page).toHaveURL(
    new RegExp(`/projects/${MOCK_PROJECT.id}/services/api$`)
  )

  // The choice is remembered.
  await page.goto("/nodes")
  await expect(page.getByRole("region", { name: "worker-c" })).toBeVisible()
})
