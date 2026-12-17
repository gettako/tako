import { expect, test } from "@playwright/test"

import {
  mockApi,
  MOCK_NODE,
  MOCK_PROJECT,
  MOCK_SERVICE,
} from "./fixtures/mock-api"

test.describe("Container Image service creation (#5)", () => {
  test("creates a pre-built Docker image service without git repo or dockerfile", async ({
    page,
  }) => {
    await mockApi(page, { authenticated: true })

    const services = [MOCK_SERVICE]
    let capturedPayload: Record<string, unknown> = {}

    await page.route(`**/api/v1/projects/${MOCK_PROJECT.id}`, (route) =>
      route.fulfill({
        status: 200,
        contentType: "application/json",
        body: JSON.stringify(MOCK_PROJECT),
      })
    )

    await page.route("**/api/v1/services", async (route, request) => {
      if (request.method() === "POST") {
        const body = request.postDataJSON() as Record<string, unknown>
        capturedPayload = body
        const created = {
          ...MOCK_SERVICE,
          id: "service-img-e2e",
          projectId: MOCK_PROJECT.id,
          nodeId: MOCK_NODE.id,
          name: String(body.name || "vaultwarden"),
          slug: String(body.slug || "vaultwarden"),
          type: String(body.type || "image"),
          image: String(body.image || ""),
          repository: String(body.repository || ""),
          domains: Array.isArray(body.domains) ? body.domains : [],
          publishToHost: Boolean(body.publishToHost),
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

    await page.goto(`/projects/${MOCK_PROJECT.id}`)
    await page
      .getByRole("button", { name: "Select service deployment type" })
      .click()
    await page.getByRole("menuitem", { name: /Container Image/i }).click()

    const dialog = page.getByRole("dialog")
    await dialog
      .getByPlaceholder("vaultwarden/server:latest")
      .fill("vaultwarden/server:latest")
    await dialog.getByPlaceholder("e.g. auth-gateway").fill("vaultwarden")
    await dialog.getByRole("button", { name: /Next: Node & Specs/i }).click()

    await dialog
      .getByPlaceholder("app.example.com, vault.example.com")
      .fill("vault.example.com")
    await dialog.getByRole("button", { name: /Next: Environment/i }).click()

    await Promise.all([
      page.waitForResponse(
        (res) =>
          res.url().includes("/api/v1/services") &&
          res.request().method() === "POST"
      ),
      dialog.locator('button[type="submit"]').click(),
    ])

    expect(capturedPayload).not.toBeNull()
    expect(capturedPayload?.type).toBe("image")
    expect(capturedPayload?.image).toBe("vaultwarden/server:latest")
    expect(capturedPayload?.repository).toBe("")
    expect(capturedPayload?.dockerfile).toBe("")
    expect(capturedPayload?.domains).toEqual(["vault.example.com"])

    await expect(page.getByText("vaultwarden").first()).toBeVisible()
  })
})
