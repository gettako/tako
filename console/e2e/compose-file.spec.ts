import { expect, test } from "@playwright/test"

import { mockApi, MOCK_PROJECT, MOCK_SERVICE } from "./fixtures/mock-api"

const INITIAL_COMPOSE = `services:
  web:
    image: nginx:alpine
`

test.describe("Compose file integration and YAML validation (#4)", () => {
  test("loads composeFile from API, sends composeFile on PATCH, and surfaces backend YAML validation error", async ({
    page,
  }) => {
    await mockApi(page, { authenticated: true })

    const composeService = {
      ...MOCK_SERVICE,
      id: "service-compose-1",
      name: "compose-stack",
      slug: "compose-stack",
      type: "docker-compose",
      composeFile: INITIAL_COMPOSE,
    }

    let patchCalls = 0
    let lastPatchedBody: Record<string, unknown> = {}

    await page.route("**/api/v1/services", (route) =>
      route.fulfill({
        status: 200,
        contentType: "application/json",
        body: JSON.stringify([composeService]),
      })
    )

    await page.route(
      `**/api/v1/services/${composeService.id}`,
      async (route, request) => {
        if (request.method() === "PATCH") {
          patchCalls += 1
          lastPatchedBody = request.postDataJSON() as Record<string, unknown>
          if (patchCalls === 1) {
            return route.fulfill({
              status: 400,
              contentType: "application/json",
              body: JSON.stringify({
                error: "composeFile must define a non-empty services block",
              }),
            })
          }
          return route.fulfill({
            status: 200,
            contentType: "application/json",
            body: JSON.stringify({
              ...composeService,
              composeFile: String(lastPatchedBody.composeFile || ""),
            }),
          })
        }
        return route.fulfill({
          status: 200,
          contentType: "application/json",
          body: JSON.stringify(composeService),
        })
      }
    )

    await page.goto(
      `/projects/${MOCK_PROJECT.id}/services/${composeService.id}`
    )

    // Switch to Docker Compose tab
    await page.getByRole("button", { name: "Docker Compose" }).click()
    await expect(
      page.getByText("Deploys use this file, not the one in the repository")
    ).toBeVisible()

    // First Save triggers 400 YAML validation error -> displayed cleanly
    await page.getByRole("button", { name: /Save/i }).first().click()
    await expect(
      page.getByRole("alert").filter({
        hasText: /composeFile must define a non-empty services block/i,
      })
    ).toBeVisible()
    expect(lastPatchedBody.composeFile).toBe(INITIAL_COMPOSE)
    expect(lastPatchedBody.composeContent).toBeUndefined()

    // Second Save succeeds -> Saved badge appears
    await page.getByRole("button", { name: /Save/i }).first().click()
    await expect(page.getByText(/Saved/i).first()).toBeVisible()
  })
})
