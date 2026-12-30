import { expect, test } from "@playwright/test"

import {
  mockApi,
  MOCK_NODE,
  MOCK_PROJECT,
  MOCK_SERVICE,
} from "./fixtures/mock-api"

test.describe("Deployment cancellation & global queue (#31)", () => {
  test("lists active queue on /deployments and cancels a queued deployment", async ({
    page,
  }) => {
    await mockApi(page, { authenticated: true })

    let queue = [
      {
        id: "dep-build-1",
        serviceId: MOCK_SERVICE.id,
        serviceName: MOCK_SERVICE.name,
        serviceSlug: MOCK_SERVICE.slug,
        projectId: MOCK_PROJECT.id,
        projectName: MOCK_PROJECT.name,
        nodeId: MOCK_NODE.id,
        nodeName: MOCK_NODE.name,
        status: "building",
        commitHash: "111aaaa",
        commitMessage: "feat: build image",
        branch: "main",
        author: "admin@gettako.dev",
        url: "",
        steps: [],
        durationMs: 0,
        startedAt: new Date().toISOString(),
        createdAt: new Date().toISOString(),
      },
      {
        id: "dep-queue-2",
        serviceId: MOCK_SERVICE.id,
        serviceName: MOCK_SERVICE.name,
        serviceSlug: MOCK_SERVICE.slug,
        projectId: MOCK_PROJECT.id,
        projectName: MOCK_PROJECT.name,
        nodeId: MOCK_NODE.id,
        nodeName: MOCK_NODE.name,
        status: "queued",
        commitHash: "222bbbb",
        commitMessage: "chore: queued release",
        branch: "main",
        author: "admin@gettako.dev",
        url: "",
        steps: [],
        durationMs: 0,
        startedAt: new Date().toISOString(),
        createdAt: new Date().toISOString(),
      },
    ]

    let cancelledDepId = ""

    await page.route("**/api/v1/deployments/queue", (route) =>
      route.fulfill({
        status: 200,
        contentType: "application/json",
        body: JSON.stringify(queue),
      })
    )

    await page.route("**/api/v1/deployments?*", (route) =>
      route.fulfill({
        status: 200,
        contentType: "application/json",
        body: JSON.stringify(queue),
      })
    )

    await page.route("**/api/v1/deployments/*/cancel", async (route, req) => {
      const match = req.url().match(/\/deployments\/([^/]+)\/cancel/)
      cancelledDepId = match?.[1] || ""
      const target = queue.find((d) => d.id === cancelledDepId)
      queue = queue.filter((d) => d.id !== cancelledDepId)
      return route.fulfill({
        status: 200,
        contentType: "application/json",
        body: JSON.stringify({
          ...target,
          id: cancelledDepId,
          status: "cancelled",
        }),
      })
    })

    await page.goto("/deployments")

    await expect(
      page.getByRole("heading", { name: "Deployments", exact: true })
    ).toBeVisible()
    await expect(page.getByText("111aaaa").first()).toBeVisible()
    await expect(page.getByText("222bbbb").first()).toBeVisible()

    await page.getByRole("button", { name: /^Cancel Queue$/i }).click()
    expect(cancelledDepId).toBe("")
    await Promise.all([
      page.waitForResponse(
        (res) =>
          res.url().includes("/api/v1/deployments/dep-queue-2/cancel") &&
          res.request().method() === "POST"
      ),
      page.getByRole("button", { name: "Stop Deploy" }).click(),
    ])

    expect(cancelledDepId).toBe("dep-queue-2")
    await expect(page.getByText("222bbbb")).toHaveCount(0)
  })
})

test("older deployments of all services are on the next page", async ({
  page,
}) => {
  await mockApi(page, { authenticated: true })
  const all = Array.from({ length: 70 }, (_, i) => ({
    id: `d${i}`,
    serviceId: MOCK_SERVICE.id,
    serviceName: `service-${i}`,
    projectId: MOCK_PROJECT.id,
    projectName: MOCK_PROJECT.name,
    nodeId: MOCK_NODE.id,
    nodeName: MOCK_NODE.name,
    status: "success",
    commitHash: "111aaaa",
    commitMessage: "feat: change",
    branch: "main",
    author: "",
    url: "",
    steps: [],
    durationMs: 1000,
    startedAt: new Date().toISOString(),
    createdAt: new Date().toISOString(),
  }))
  await page.route("**/api/v1/deployments/queue", (route) =>
    route.fulfill({ json: [] })
  )
  await page.route("**/api/v1/deployments?*", (route) => {
    const params = new URL(route.request().url()).searchParams
    // One deployment started in between, so the last of the first page comes again.
    const offset = Math.max(0, Number(params.get("offset") ?? 0) - 1)
    return route.fulfill({
      json: all.slice(offset, offset + Number(params.get("limit"))),
    })
  })
  await page.goto("/deployments")
  const rows = page.getByRole("link", { name: /^service-\d+$/ })
  await expect(rows).toHaveCount(50)
  await page.getByRole("button", { name: "Older" }).click()
  await expect(page.getByText("service-69")).toBeVisible()
  await expect(rows).toHaveCount(21)
  await expect(page.getByRole("button", { name: "Older" })).toBeDisabled()
  await page.getByRole("button", { name: "Newer" }).click()
  await expect(rows).toHaveCount(50)
})
