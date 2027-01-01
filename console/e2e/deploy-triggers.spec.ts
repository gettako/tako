import { expect, test } from "@playwright/test"

import {
  mockApi,
  MOCK_NODE,
  MOCK_PROJECT,
  MOCK_SERVICE,
} from "./fixtures/mock-api"

test.describe("Watch paths, tag triggers, and skipped deployments (#30)", () => {
  test("saves watchPaths and tag trigger settings via PATCH /api/v1/services/{id}", async ({
    page,
  }) => {
    await mockApi(page, { authenticated: true })

    let capturedPatch: Record<string, unknown> = {}

    await page.route(
      `**/api/v1/services/${MOCK_SERVICE.id}`,
      async (route, req) => {
        if (req.method() === "PATCH") {
          capturedPatch = req.postDataJSON() as Record<string, unknown>
          return route.fulfill({
            status: 200,
            contentType: "application/json",
            body: JSON.stringify({
              ...MOCK_SERVICE,
              ...capturedPatch,
            }),
          })
        }
        return route.fulfill({
          status: 200,
          contentType: "application/json",
          body: JSON.stringify(MOCK_SERVICE),
        })
      }
    )
    await page.route(`**/api/v1/nodes/${MOCK_NODE.id}`, (route) =>
      route.fulfill({
        status: 200,
        contentType: "application/json",
        body: JSON.stringify(MOCK_NODE),
      })
    )

    await page.goto(`/projects/${MOCK_PROJECT.id}/services/${MOCK_SERVICE.id}`)
    await page.getByRole("button", { name: /^Service Settings$/i }).click()

    // #494: the example must not read like saved paths.
    await expect(page.getByLabel(/Watch paths/i)).toHaveValue("")
    await expect(page.getByLabel(/Watch paths/i)).toHaveAttribute(
      "placeholder",
      /^e\.g\. /
    )
    await page.getByLabel(/Watch paths/i).fill("apps/web/**, packages/ui/**")

    await Promise.all([
      page.waitForResponse(
        (res) =>
          res.url().includes(`/api/v1/services/${MOCK_SERVICE.id}`) &&
          res.request().method() === "PATCH"
      ),
      page.getByRole("button", { name: /Save Changes|Saved/i }).click(),
    ])

    expect(capturedPatch.triggerType).toBe("push")
    expect(capturedPatch.watchPaths).toEqual(["apps/web/**", "packages/ui/**"])

    // Switch to tag trigger mode and save
    await page.getByRole("button", { name: "On tag" }).click()
    await page.getByLabel(/Tag pattern/i).fill("v*")

    await Promise.all([
      page.waitForResponse(
        (res) =>
          res.url().includes(`/api/v1/services/${MOCK_SERVICE.id}`) &&
          res.request().method() === "PATCH"
      ),
      page.getByRole("button", { name: /Save Changes|Saved/i }).click(),
    ])

    expect(capturedPatch.triggerType).toBe("tag")
    expect(capturedPatch.tagPattern).toBe("v*")

    await page.getByRole("button", { name: "None" }).click()
    await expect(page.getByLabel(/Watch paths|Tag pattern/i)).toHaveCount(0)
    await page.getByRole("button", { name: /Save Changes|Saved/i }).click()
    await expect.poll(() => capturedPatch.triggerType).toBe("none")
  })

  test("says that a service is deployed by hand (#625)", async ({ page }) => {
    await mockApi(page, { authenticated: true })
    const service = {
      ...MOCK_SERVICE,
      type: "app",
      image: "",
      repository: "https://github.com/acme/web.git",
      branch: "main",
      triggerType: "none",
    }
    await page.route("**/api/v1/projects/**/services", (route) =>
      route.fulfill({ json: [service] })
    )
    await page.route("**/api/v1/services", (route) =>
      route.fulfill({ json: [service] })
    )
    await page.route(`**/api/v1/services/${MOCK_SERVICE.id}`, (route) =>
      route.fulfill({ json: service })
    )
    await page.goto(`/projects/${MOCK_PROJECT.id}/services/${MOCK_SERVICE.id}`)
    await expect(page.getByText("auto-deploy off")).toBeVisible()
  })

  test("renders skipped deployment with Skipped badge instead of Failed", async ({
    page,
  }) => {
    await mockApi(page, { authenticated: true })

    const skipped = {
      id: "dep-skipped-1",
      serviceId: MOCK_SERVICE.id,
      status: "skipped",
      commitHash: "abc1234",
      commitMessage: "docs: update README only",
      branch: "main",
      author: "dev@gettako.dev",
      durationMs: 0,
      startedAt: new Date().toISOString(),
      steps: [],
    }
    await page.route(
      `**/api/v1/deployments?serviceId=${MOCK_SERVICE.id}**`,
      (route) => route.fulfill({ json: [skipped] })
    )
    await page.route("**/api/v1/deployments/dep-skipped-1", (route) =>
      route.fulfill({ json: skipped })
    )

    await page.goto(`/projects/${MOCK_PROJECT.id}/services/${MOCK_SERVICE.id}`)
    await page.getByRole("button", { name: /^Deployments$/i }).click()

    await expect(
      page.getByText("docs: update README only").first()
    ).toBeVisible()
    await expect(page.getByRole("row", { name: /Skipped/ })).toBeVisible()
  })
})
