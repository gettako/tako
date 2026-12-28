import { expect, test } from "@playwright/test"

import {
  mockApi,
  MOCK_METRICS,
  MOCK_NODE,
  MOCK_SERVICE,
} from "./fixtures/mock-api"

test.describe("Node detail page", () => {
  test("renders node status, hardware info, metrics, containers, and traefik config", async ({
    page,
  }) => {
    await mockApi(page, { authenticated: true })

    const containerName = `tako-app-${MOCK_SERVICE.slug}-abc1234`
    await page.route("**/api/v1/services", (route) =>
      route.fulfill({
        json: [
          {
            ...MOCK_SERVICE,
            containers: [
              {
                name: containerName,
                state: "running",
                restartCount: 0,
                exitCode: 0,
                oomKilled: false,
              },
            ],
          },
        ],
      })
    )

    const node = {
      ...MOCK_NODE,
      usage: { ...MOCK_NODE.usage, diskUsedGb: 42, diskTotalGb: 200 },
    }
    await page.route("**/api/v1/nodes", (route) =>
      route.fulfill({ json: [node] })
    )
    await page.route(`**/api/v1/nodes/${MOCK_NODE.id}`, (route) =>
      route.fulfill({ json: node })
    )

    await page.goto(`/nodes/${MOCK_NODE.id}`)
    await expect(page.getByText(MOCK_NODE.name).first()).toBeVisible()
    await expect(page.getByText(MOCK_NODE.dockerVersion).first()).toBeVisible()
    // Node detail shows the OS logo and the full OS text.
    await expect(
      page.getByRole("img", { name: MOCK_NODE.os }).first()
    ).toBeVisible()
    await expect(
      page.locator("span.font-mono").filter({ hasText: MOCK_NODE.os }).first()
    ).toBeVisible()

    // The latest point of GET /metrics, not the 12% in the node's own record.
    await expect(page.getByText(`${MOCK_METRICS.cpu}%`).first()).toBeVisible()

    await expect(page.getByText("158.0 GB")).toBeVisible()

    // Nothing on the page is invented or repeated.
    await expect(page.getByText("Agent Report")).toHaveCount(0)
    await expect(page.getByText(/Load Avg/)).toHaveCount(0)
    await expect(page.getByText("mTLS 1.3")).toHaveCount(0)
    await expect(page.getByText("Mount /var/lib/docker")).toHaveCount(0)

    // Switch to Containers tab and verify the reported container appears
    await page.getByRole("button", { name: /Containers/i }).click()
    await expect(page.getByText(containerName).first()).toBeVisible()

    // A restart asks first.
    let restarts = 0
    await page.route(`**/api/v1/services/${MOCK_SERVICE.id}`, (route) => {
      restarts++
      return route.fulfill({ json: MOCK_SERVICE })
    })
    await page.getByRole("button", { name: "Restart service" }).click()
    const restart = page.getByRole("dialog")
    await expect(
      restart.getByText(`Restart ${MOCK_SERVICE.name}?`)
    ).toBeVisible()
    await restart.getByRole("button", { name: "Cancel" }).click()
    await expect(restart).toHaveCount(0)
    expect(restarts).toBe(0)
    await page.getByRole("button", { name: "Restart service" }).click()
    await restart.getByRole("button", { name: "Restart" }).click()
    await expect.poll(() => restarts).toBe(1)

    // Switch to Traefik Config tab without crashing
    await page.getByRole("button", { name: /Traefik/i }).click()
    await expect(page.getByText(/Traefik/i).first()).toBeVisible()

    // The upgrade asks first and does not claim latest or zero-downtime.
    let upgrades = 0
    await page.route(
      `**/api/v1/nodes/${MOCK_NODE.id}/traefik/upgrade**`,
      (route) => {
        upgrades++
        return route.fulfill({
          status: 200,
          contentType: "application/json",
          body: "{}",
        })
      }
    )
    await page.getByRole("button", { name: "Upgrade Traefik" }).click()
    const dialog = page.getByRole("dialog")
    await expect(dialog.getByText(/briefly interrupted/)).toBeVisible()
    await expect(
      dialog.getByText(/Running v3\.1\.0, this release pins v3\.8\.3/)
    ).toBeVisible()
    await expect(dialog.getByText(/zero-downtime|latest/i)).toHaveCount(0)
    expect(upgrades).toBe(0)
    await dialog.getByRole("button", { name: "Cancel" }).click()
    expect(upgrades).toBe(0)
  })

  test("prune and update ask first, and each role gets the actions it can use", async ({
    page,
  }) => {
    await mockApi(page, { authenticated: true })
    const worker = {
      ...MOCK_NODE,
      id: "node-2",
      name: "worker-a",
      role: "agent",
    }
    await page.route("**/api/v1/nodes", (route) =>
      route.fulfill({ json: [MOCK_NODE, worker] })
    )
    await page.route("**/api/v1/nodes/node-2", (route) =>
      route.fulfill({ json: worker })
    )
    const posts: string[] = []
    page.on("request", (request) => {
      if (request.method() === "POST") posts.push(request.url())
    })

    // The master cannot be removed.
    await page.goto(`/nodes/${MOCK_NODE.id}`)
    await page.getByRole("button", { name: "Actions" }).click()
    await expect(page.getByRole("menuitem")).toHaveText([
      "Rename",
      "Deploy limits",
      "Diagnostics",
      "Drain node",
      "Update agent",
    ])
    await page.keyboard.press("Escape")
    await page.getByRole("button", { name: "Prune Docker Cache" }).click()
    await page
      .getByRole("dialog")
      .getByRole("button", { name: "Cancel" })
      .click()
    await expect(page.getByRole("dialog")).toHaveCount(0)
    expect(posts).toEqual([])

    await page.goto("/nodes/node-2")
    await page.getByRole("button", { name: "Actions" }).click()
    await expect(page.getByRole("menuitem")).toHaveText([
      "Rename",
      "Deploy limits",
      "Diagnostics",
      "Drain node",
      "Update agent",
      "Remove Node",
    ])
  })

  test("a node gets a name of its own and keeps showing its hostname (#400)", async ({
    page,
  }) => {
    await mockApi(page, { authenticated: true })
    let node = { ...MOCK_NODE, hostname: MOCK_NODE.name }
    const sent: unknown[] = []
    await page.route(`**/api/v1/nodes/${MOCK_NODE.id}`, async (route) => {
      if (route.request().method() === "PATCH") {
        const body = route.request().postDataJSON() as { name: string }
        sent.push(body)
        node = { ...node, name: body.name || node.hostname }
      }
      await route.fulfill({ json: node })
    })
    await page.route("**/api/v1/nodes", (route) =>
      route.fulfill({ json: [node] })
    )

    await page.goto(`/nodes/${MOCK_NODE.id}`)
    await page.getByRole("button", { name: "Actions" }).click()
    await page.getByRole("menuitem", { name: "Rename" }).click()
    const dialog = page.getByRole("dialog")
    await dialog.getByLabel("Name").fill("UKPBJ - SBY")
    await dialog.getByRole("button", { name: "Save" }).click()
    await expect(dialog).toHaveCount(0)
    expect(sent).toEqual([{ name: "UKPBJ - SBY" }])
    await expect(page.getByRole("heading", { level: 1 })).toHaveText(
      "UKPBJ - SBY"
    )
    await expect(page.getByTitle("Hostname")).toHaveText(MOCK_NODE.name)
  })

  for (const [what, agentBuild, updateAvailable, enabled] of [
    ["the newest build", "current", false, false],
    ["a build ahead of the master", "ahead", true, false],
    ["the build of the master, with a newer one out", "current", true, true],
    ["a build behind the master", "behind", false, true],
    ["a build it does not report", "unknown", false, true],
  ] as const) {
    test(`an agent on ${what} ${enabled ? "can" : "cannot"} be updated`, async ({
      page,
    }) => {
      await mockApi(page, { authenticated: true })
      const node = { ...MOCK_NODE, agentBuild }
      await page.route("**/api/v1/nodes", (route) =>
        route.fulfill({ json: [node] })
      )
      await page.route(`**/api/v1/nodes/${MOCK_NODE.id}`, (route) =>
        route.fulfill({ json: node })
      )
      await page.route("**/api/v1/events/nodes", (route) =>
        route.fulfill({
          contentType: "text/event-stream",
          body: `event: snapshot\ndata: ${JSON.stringify([node])}\n\n`,
        })
      )
      await page.route("**/api/v1/system/version", (route) =>
        route.fulfill({
          json: {
            currentVersion: "v0.6.0",
            latestVersion: "",
            updateAvailable,
          },
        })
      )
      await page.goto(`/nodes/${MOCK_NODE.id}`)
      await page.getByRole("button", { name: "Actions" }).click()
      const item = page.getByRole("menuitem", { name: "Update agent" })
      if (!enabled) return expect(item).toBeDisabled()
      await item.click()
      await expect(
        page.getByRole("dialog").getByRole("button", { name: "Update" })
      ).toBeVisible()
    })
  }
})
