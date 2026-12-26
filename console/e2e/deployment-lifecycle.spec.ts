import { expect, test } from "@playwright/test"

import {
  mockApi,
  MOCK_NODE,
  MOCK_PROJECT,
  MOCK_SERVICE,
} from "./fixtures/mock-api"

test.describe("Deployment lifecycle, superseded status, logs, and rollback", () => {
  test("create project -> create git service -> deploy -> superseded -> logs -> rollback", async ({
    page,
  }) => {
    await mockApi(page, { authenticated: true })

    const projects = [MOCK_PROJECT]
    const services = [MOCK_SERVICE]
    let deployments: Array<Record<string, unknown>> = []
    let deployCount = 0

    await page.route("**/api/v1/projects", async (route, request) => {
      if (request.method() === "POST") {
        const body = request.postDataJSON() as Record<string, string>
        const created = {
          id: "project-e2e",
          name: body.name,
          slug: body.slug,
          description: body.description || "",
          environment: body.environment || "production",
          status: "active",
          tags: [],
          createdAt: new Date().toISOString(),
          updatedAt: new Date().toISOString(),
          servicesCount: 0,
          healthyServicesCount: 0,
        }
        projects.push(created)
        return route.fulfill({
          status: 201,
          contentType: "application/json",
          body: JSON.stringify(created),
        })
      }
      return route.fulfill({
        status: 200,
        contentType: "application/json",
        body: JSON.stringify(projects),
      })
    })

    await page.route("**/api/v1/projects/project-e2e", async (route) => {
      const proj = projects.find((p) => p.id === "project-e2e")
      return route.fulfill({
        status: proj ? 200 : 404,
        contentType: "application/json",
        body: JSON.stringify(proj ?? { error: "not found" }),
      })
    })

    await page.route("**/api/v1/projects/**/services", async (route) => {
      const url = route.request().url()
      const projId = url.includes("project-e2e") ? "project-e2e" : "project-1"
      return route.fulfill({
        status: 200,
        contentType: "application/json",
        body: JSON.stringify(services.filter((s) => s.projectId === projId)),
      })
    })

    await page.route("**/api/v1/services", async (route, request) => {
      if (request.method() === "POST") {
        const body = request.postDataJSON() as Record<string, unknown>
        const created = {
          ...MOCK_SERVICE,
          id: "service-e2e",
          projectId: String(body.projectId || "project-e2e"),
          nodeId: String(body.nodeId || MOCK_NODE.id),
          name: String(body.name || "demo-verify"),
          slug: String(body.slug || "demo-verify"),
          type: "dockerfile",
          status: "stopped",
          repository: String(
            body.repository || "https://github.com/supianidz/tako-demo-verify"
          ),
          branch: String(body.branch || "main"),
          commitHash: "",
          lastDeployment: undefined,
        }
        services.push(created)
        return route.fulfill({
          status: 201,
          contentType: "application/json",
          body: JSON.stringify(created),
        })
      }
      return route.fulfill({
        status: 200,
        contentType: "application/json",
        body: JSON.stringify(services),
      })
    })

    await page.route("**/api/v1/services?*", async (route) => {
      return route.fulfill({
        status: 200,
        contentType: "application/json",
        body: JSON.stringify(services),
      })
    })

    await page.route("**/api/v1/services/service-e2e", async (route) => {
      const svc = services.find((s) => s.id === "service-e2e")
      return route.fulfill({
        status: svc ? 200 : 404,
        contentType: "application/json",
        body: JSON.stringify(svc ?? { error: "not found" }),
      })
    })

    await page.route("**/api/v1/services/service-e2e/deploy", async (route) => {
      deployCount += 1
      const depId = `dep-e2e-${deployCount}`
      const commitHash = deployCount === 1 ? "9c7028d1111" : "86436992222"
      const commitMessage =
        deployCount === 1 ? "Initial release v1.0.0" : "Release v1.1.0"

      if (deployCount === 1) {
        deployments = [
          {
            id: depId,
            serviceId: "service-e2e",
            commitHash,
            commitMessage,
            branch: "main",
            author: "admin",
            status: "live",
            url: "https://demo-verify.sslip.io",
            steps: [],
            logs: "[10:00:01] [Build] Built image v1.0.0\n[10:00:04] [Live] Service live",
            durationMs: 4000,
            startedAt: new Date().toISOString(),
            createdAt: new Date().toISOString(),
          },
        ]
      } else {
        deployments = [
          {
            id: depId,
            serviceId: "service-e2e",
            commitHash,
            commitMessage,
            branch: "main",
            author: "admin",
            status: "live",
            url: "https://demo-verify.sslip.io",
            steps: [],
            logs: "[10:05:01] [Build] Built image v1.1.0\n[10:05:04] [Live] Service live",
            durationMs: 3800,
            startedAt: new Date().toISOString(),
            createdAt: new Date().toISOString(),
          },
          ...deployments.map((d) =>
            d.status === "live" ? { ...d, status: "superseded" } : d
          ),
        ]
      }

      const svc = services.find((s) => s.id === "service-e2e")
      if (svc) {
        svc.status = "running"
        svc.commitHash = commitHash
      }

      return route.fulfill({
        status: 202,
        contentType: "application/json",
        body: JSON.stringify({ deploymentId: depId, status: "building" }),
      })
    })

    await page.route("**/api/v1/deployments/dep-*", (route) => {
      const id = route.request().url().split("/").pop()
      return route.fulfill({ json: deployments.find((d) => d.id === id) })
    })
    await page.route("**/api/v1/deployments/*/logs", async (route) => {
      const sseBody =
        [
          `event: log\ndata: ${JSON.stringify({ step: "Build", status: "building", message: "Building Docker image" })}`,
          `event: log\ndata: ${JSON.stringify({ step: "Deploy", status: "deploying", message: "Starting container" })}`,
          `event: log\ndata: ${JSON.stringify({ step: "Live", status: "live", done: true, message: "Deployment live" })}`,
        ].join("\n\n") + "\n\n"
      return route.fulfill({
        status: 200,
        contentType: "text/event-stream",
        body: sseBody,
      })
    })

    await page.route("**/api/v1/deployments?serviceId=*", async (route) => {
      return route.fulfill({
        status: 200,
        contentType: "application/json",
        body: JSON.stringify(deployments),
      })
    })

    let rollbackCalledId = ""
    await page.route("**/api/v1/deployments/*/rollback", async (route) => {
      const match = route
        .request()
        .url()
        .match(/\/deployments\/([^/]+)\/rollback/)
      rollbackCalledId = match?.[1] || ""
      deployments = [
        {
          id: "dep-e2e-rollback",
          serviceId: "service-e2e",
          commitHash: "9c7028d1111",
          commitMessage: "Rollback to 9c7028d",
          branch: "main",
          author: "admin",
          status: "live",
          url: "https://demo-verify.sslip.io",
          steps: [],
          durationMs: 1500,
          startedAt: new Date().toISOString(),
          createdAt: new Date().toISOString(),
        },
        ...deployments.map((d) =>
          d.status === "live" ? { ...d, status: "superseded" } : d
        ),
      ]
      return route.fulfill({
        status: 202,
        contentType: "application/json",
        body: JSON.stringify({
          deploymentId: "dep-e2e-rollback",
          status: "queued",
        }),
      })
    })

    // 1. Create Project
    await page.goto("/projects")
    await page.getByRole("button", { name: "Create Project" }).click()
    await page.getByPlaceholder("e.g. Identity Services").fill("Demo Verify")
    await page
      .getByPlaceholder("What this project is for")
      .fill("E2E lifecycle test project")
    await page
      .getByRole("dialog")
      .getByRole("button", { name: "Create Project" })
      .click()

    await expect(page.getByText("Demo Verify").first()).toBeVisible()

    // 2. Navigate into Project and Create Git Service
    await page.goto("/projects/project-e2e")
    await page.getByRole("button", { name: "Create Service" }).click()
    await page.getByRole("button", { name: "Public URL" }).click()
    await page
      .getByPlaceholder("https://github.com/owner/repository")
      .fill("https://github.com/supianidz/tako-demo-verify")
    await page.getByPlaceholder("e.g. auth-gateway").fill("demo-verify")
    await Promise.all([
      page.waitForResponse(
        (res) =>
          res.url().includes("/api/v1/services") &&
          res.request().method() === "POST"
      ),
      page.getByRole("dialog").locator('button[type="submit"]').click(),
    ])

    await expect(page.getByText("demo-verify").first()).toBeVisible()

    // 3. Open Service Detail -> Deploy twice so first becomes superseded
    await page.goto("/projects/project-e2e/services/service-e2e")
    await page.getByRole("button", { name: "Deploy Now" }).click()

    // Open Deployments tab and wait for first deployment
    await page.getByRole("button", { name: /Deployments/i }).click()
    await expect(page.getByText("Initial release v1.0.0").first()).toBeVisible()

    // Trigger second deploy -> old release transitions to superseded
    await page.getByRole("button", { name: "Deploy Now" }).click()
    await page.getByRole("button", { name: /Refresh/i }).click()

    await expect(page.getByText("Release v1.1.0").first()).toBeVisible()
    await expect(page.getByRole("row", { name: /Superseded/ })).toBeVisible()

    // Filter by Superseded and inspect logs
    await page
      .getByRole("combobox", { name: "Filter deployments by status" })
      .click()
    await page.getByRole("option", { name: "Superseded" }).click()
    await expect(page.getByText("Initial release v1.0.0").first()).toBeVisible()

    await page
      .getByRole("button", { name: /Inspect deployment commit 9c7028d/i })
      .click()
    await page.getByRole("button", { name: /View Output/i }).click()
    await expect(
      page.getByText("commit 9c7028d", { exact: true })
    ).toBeVisible()
    await expect(page.getByText("Built image v1.0.0")).toBeVisible()
    // Lines streamed by the newer deploy stay out of the older release's logs.
    await expect(page.getByText(/Building Docker image/i)).toHaveCount(0)

    // Rollback to the superseded deployment
    const rollbackBtn = page.getByRole("button", { name: "Rollback" }).first()
    await expect(rollbackBtn).toBeEnabled()
    await rollbackBtn.click()
    await page.getByRole("button", { name: "Execute Rollback" }).click()

    await expect.poll(() => rollbackCalledId).toBe("dep-e2e-1")
    await page
      .getByRole("combobox", { name: "Filter deployments by status" })
      .click()
    await page.getByRole("option", { name: "All statuses" }).click()
    await expect(page.getByText("Rollback to 9c7028d").first()).toBeVisible()
  })

  test("disables rollback for failed deployments and surfaces 400/404 rollback errors cleanly", async ({
    page,
  }) => {
    await mockApi(page, { authenticated: true })

    const seededDeployments = [
      {
        id: "dep-live",
        serviceId: MOCK_SERVICE.id,
        commitHash: "aaaa111",
        commitMessage: "Current live release",
        branch: "main",
        author: "admin",
        status: "live",
        url: "",
        steps: [],
        durationMs: 2500,
        startedAt: new Date().toISOString(),
        createdAt: new Date().toISOString(),
      },
      {
        id: "dep-superseded",
        serviceId: MOCK_SERVICE.id,
        commitHash: "bbbb222",
        commitMessage: "Previous superseded release",
        branch: "main",
        author: "admin",
        status: "superseded",
        url: "",
        steps: [],
        durationMs: 2100,
        startedAt: new Date().toISOString(),
        createdAt: new Date().toISOString(),
      },
      {
        id: "dep-failed",
        serviceId: MOCK_SERVICE.id,
        commitHash: "cccc333",
        commitMessage: "Broken build",
        branch: "main",
        author: "admin",
        status: "failed",
        url: "",
        steps: [],
        durationMs: 900,
        startedAt: new Date().toISOString(),
        createdAt: new Date().toISOString(),
      },
    ]

    await page.route("**/api/v1/deployments/dep-*", (route) => {
      const id = route.request().url().split("/").pop()
      return route.fulfill({
        json: seededDeployments.find((d) => d.id === id),
      })
    })
    await page.route("**/api/v1/deployments?serviceId=*", (route) =>
      route.fulfill({
        status: 200,
        contentType: "application/json",
        body: JSON.stringify(seededDeployments),
      })
    )

    let rollbackAttempt = 0
    await page.route(
      "**/api/v1/deployments/dep-superseded/rollback",
      (route) => {
        rollbackAttempt += 1
        if (rollbackAttempt === 1) {
          return route.fulfill({
            status: 400,
            contentType: "application/json",
            body: JSON.stringify({ error: "cannot rollback while locked" }),
          })
        }
        return route.fulfill({
          status: 404,
          contentType: "application/json",
          body: JSON.stringify({ error: "deployment not found" }),
        })
      }
    )

    await page.goto(`/projects/${MOCK_PROJECT.id}/services/${MOCK_SERVICE.id}`)
    await page.getByRole("button", { name: /Deployments/i }).click()

    // Failed row's Rollback button must be disabled
    const failedRow = page.locator("tr", { hasText: "Broken build" })
    await expect(
      failedRow.getByRole("button", { name: "Rollback" })
    ).toBeDisabled()

    // Superseded row's Rollback button is enabled; first attempt -> 400 error shown
    const supersededRow = page.locator("tr", {
      hasText: "Previous superseded release",
    })
    await supersededRow.getByRole("button", { name: "Rollback" }).click()
    await page.getByRole("button", { name: "Execute Rollback" }).click()
    await expect(page.getByRole("alert")).toContainText(
      "cannot rollback while locked"
    )

    // Second attempt -> 404 error shown cleanly without crash
    await page.getByRole("button", { name: "Execute Rollback" }).click()
    await expect(page.getByRole("alert")).toContainText(/not found/i)
  })
})
