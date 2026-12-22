import { expect, test } from "@playwright/test"

import { mockApi, MOCK_PROJECT } from "./fixtures/mock-api"

test.describe("Create Service dialog", () => {
  test.beforeEach(async ({ page }) => {
    await mockApi(page, { authenticated: true })
    await page.route(`**/api/v1/projects/${MOCK_PROJECT.id}`, (route) =>
      route.fulfill({
        status: 200,
        contentType: "application/json",
        body: JSON.stringify(MOCK_PROJECT),
      })
    )
    await page.goto(`/projects/${MOCK_PROJECT.id}`)
    await page
      .getByRole("button", { name: "Select service deployment type" })
      .click()
    await page.getByRole("menuitem", { name: /Container Image/i }).click()
  })

  test("one scrolling form with the three deploy types as tabs", async ({
    page,
  }) => {
    const dialog = page.getByRole("dialog")
    await expect(
      dialog.getByRole("tab", { name: "Container Image" })
    ).toHaveAttribute("aria-selected", "true")
    await expect(dialog.getByRole("button", { name: /^Next/ })).toHaveCount(0)

    await dialog.getByRole("tab", { name: "Compose" }).click()
    await expect(dialog.getByText("Create Docker Compose Stack")).toBeVisible()
    await dialog
      .getByRole("button", { name: "Deploy from Stack Template" })
      .click()
    await expect(dialog.getByText("Compose Stack Template")).toBeVisible()

    // Stack templates only exist for Compose.
    await dialog.getByRole("tab", { name: "Application" }).click()
    await expect(
      dialog.getByRole("button", { name: "Deploy from Stack Template" })
    ).toHaveCount(0)
    await expect(
      dialog.getByRole("button", { name: "Deploy from GitHub Account" })
    ).toBeVisible()
  })

  test("Advanced starts folded and opens itself on an error inside it", async ({
    page,
  }) => {
    const dialog = page.getByRole("dialog")
    await dialog
      .getByPlaceholder("vaultwarden/server:latest")
      .fill("nginx:alpine")
    await dialog.getByPlaceholder("e.g. auth-gateway").fill("web")

    const advanced = dialog.getByRole("button", { name: /^Advanced/ })
    await expect(advanced).toHaveAttribute("aria-expanded", "false")
    await expect(dialog.getByLabel("Custom CPU limit")).toHaveCount(0)

    await advanced.click()
    await dialog.getByLabel("Custom CPU limit").fill("64")
    await advanced.click()
    await expect(advanced).toHaveAttribute("aria-expanded", "false")

    await dialog.locator('button[type="submit"]').click()
    await expect(advanced).toHaveAttribute("aria-expanded", "true")
    await expect(
      dialog.getByText("CPU limit must be 32 vCPU or fewer.")
    ).toBeVisible()
  })

  test("a name already taken on the node keeps the form open with the reason", async ({
    page,
  }) => {
    const error = 'The name "web" is already used on this node by project Shop.'
    await page.route("**/api/v1/services", (route) =>
      route.request().method() === "POST"
        ? route.fulfill({ status: 409, json: { error } })
        : route.fulfill({ json: [] })
    )
    const dialog = page.getByRole("dialog")
    await dialog
      .getByPlaceholder("vaultwarden/server:latest")
      .fill("nginx:alpine")
    await dialog.getByPlaceholder("e.g. auth-gateway").fill("web")
    await dialog.locator('button[type="submit"]').click()
    await expect(dialog.getByRole("alert")).toHaveText(error)
    await expect(dialog.getByPlaceholder("e.g. auth-gateway")).toHaveValue(
      "web"
    )
  })

  test("an image deploys without a connected GitHub account", async ({
    page,
  }) => {
    const dialog = page.getByRole("dialog")
    await dialog
      .getByPlaceholder("vaultwarden/server:latest")
      .fill("nginx:alpine")
    const create = page.waitForRequest(
      (req) => req.url().includes("/api/v1/services") && req.method() === "POST"
    )
    await dialog.locator('button[type="submit"]').click()
    const body = (await create).postDataJSON() as Record<string, unknown>
    expect(body.image).toBe("nginx:alpine")
    expect(body.name).toBe("nginx")
  })
})
