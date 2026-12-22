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

    await page.goto(`/projects/${MOCK_PROJECT.id}/services/${MOCK_SERVICE.id}`)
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

  test("pasting a .env shows the diff and deletes missing keys only on request", async ({
    page,
  }) => {
    await mockApi(page, { authenticated: true })
    await page.goto(`/projects/${MOCK_PROJECT.id}/services/${MOCK_SERVICE.id}`)
    await page.getByRole("button", { name: "Service Settings" }).click()
    await page
      .getByRole("button", { name: /Environment Variables/i })
      .first()
      .click()

    const keys = page.getByPlaceholder("KEY", { exact: true })
    for (const [key, value] of [
      ["PORT", "80"],
      ["OLD_FLAG", "1"],
    ]) {
      await page.getByRole("button", { name: "Add Variable" }).click()
      await keys.last().fill(key)
      await page.getByPlaceholder("VALUE").last().fill(value)
    }
    const before = await keys.count()

    const paste = async (text: string) => {
      await page.getByRole("button", { name: "Paste .env" }).click()
      await page.getByLabel("Pasted .env").fill(text)
    }
    const dialog = page.getByRole("dialog")

    await paste("PORT=81\nAPI_TOKEN=hunter2\nbad name=1")
    await expect(dialog.getByRole("alert")).toContainText("Line 3")
    await expect(dialog.getByRole("button", { name: /Apply/ })).toBeDisabled()

    await page.getByLabel("Pasted .env").fill("PORT=81\nAPI_TOKEN=hunter2")
    await expect(dialog.getByLabel("Changed")).toContainText("PORT")
    await expect(dialog.getByLabel("Not in the paste, kept")).toContainText(
      "OLD_FLAG"
    )
    await expect(dialog.getByLabel("Added")).not.toContainText("hunter2")
    await dialog.getByLabel("Show secret values").check()
    await expect(dialog.getByLabel("Added")).toContainText("hunter2")
    await dialog.getByRole("button", { name: "Apply 2 changes" }).click()
    await expect(dialog).toBeHidden()
    await expect(keys).toHaveCount(before + 1)

    await paste("PORT=81")
    await dialog.getByLabel("Delete variables not in the paste").check()
    await dialog.getByRole("button", { name: /Apply/ }).click()
    await expect(keys).toHaveCount(1)
  })
})
