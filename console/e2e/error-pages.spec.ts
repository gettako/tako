import { expect, test } from "@playwright/test"

const PAGES: Array<[path: string, title: string]> = [
  ["/401", "Authentication Required"],
  ["/403", "Access Forbidden"],
  ["/404", "Page or Resource Not Found"],
  ["/500", "Internal Server Error"],
  ["/503", "Cluster Node Unavailable"],
]

test.describe("Static error pages", () => {
  for (const [path, title] of PAGES) {
    test(`${path} renders its status content`, async ({ page }) => {
      await page.goto(path)
      await expect(page.getByRole("heading", { name: title })).toBeVisible()
    })
  }

  test("an unknown route falls back to the 404 page", async ({ page }) => {
    await page.goto("/this-route-does-not-exist")
    await expect(page.getByText("Page or Resource Not Found")).toBeVisible()
  })
})
