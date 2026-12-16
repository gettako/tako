import { expect, test } from "@playwright/test"

import { mockApi, MOCK_PROJECT, MOCK_SERVICE } from "./fixtures/mock-api"

test.describe("Service environment variables", () => {
  test("sends PUT /services/{id}/env as JSON array, shows redeploy notice, and prevents double-submit", async ({
    page,
  }) => {
    await mockApi(page, { authenticated: true })

    let putCalls = 0
    let lastBody: unknown = null

    await page.route(
      `**/api/v1/services/${MOCK_SERVICE.id}/env`,
      async (route, request) => {
        if (request.method() === "PUT") {
          putCalls += 1
          lastBody = request.postDataJSON()
          // Small delay so we can assert the disabled in-flight state
          await new Promise((r) => setTimeout(r, 250))
          return route.fulfill({
            status: 200,
            contentType: "application/json",
            body: JSON.stringify(
              Array.isArray(lastBody)
                ? lastBody.map((item, idx) => ({
                    id: `env-${idx}`,
                    ...item,
                  }))
                : []
            ),
          })
        }
        return route.fulfill({
          status: 200,
          contentType: "application/json",
          body: JSON.stringify([]),
        })
      }
    )

    await page.goto(
      `/projects/${MOCK_PROJECT.id}/services/${MOCK_SERVICE.id}`
    )
    await page.getByRole("button", { name: "Service Settings" }).click()
    await page
      .getByRole("button", { name: /Environment Variables/i })
      .first()
      .click()

    // Auto-redeploy notice must be visible
    await expect(
      page.getByText(/automatically triggers a redeploy/i)
    ).toBeVisible()

    // Add a variable and save
    await page.getByRole("button", { name: "Add Variable" }).click()
    await page.getByPlaceholder("KEY").last().fill("APP_ENV")
    await page.getByPlaceholder("VALUE").last().fill("production")

    const saveBtn = page.getByRole("button", { name: /Save Variables/i })
    await saveBtn.click()

    // Button disables immediately while request is in flight
    await expect(
      page.getByRole("button", { name: /Saving & Redeploying/i })
    ).toBeDisabled()

    await expect(
      page.getByRole("button", { name: /Variables Saved/i })
    ).toBeVisible()

    expect(putCalls).toBe(1)
    expect(Array.isArray(lastBody)).toBe(true)
    expect(lastBody).toEqual([
      { key: "APP_ENV", value: "production", isSecret: false },
    ])
  })
})
