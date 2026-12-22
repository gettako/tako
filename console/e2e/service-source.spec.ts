import { readFileSync } from "node:fs"
import path from "node:path"

import { expect, test, type Page } from "@playwright/test"

import { mockApi, MOCK_PROJECT, MOCK_SERVICE } from "./fixtures/mock-api"

/** The fields PATCH /services/{id} reads, taken from the server's own request struct. */
function patchFields(): Set<string> {
  const source = readFileSync(
    path.join(process.cwd(), "../server/internal/api/services.go"),
    "utf8"
  )
  const handler = source.slice(source.indexOf('r.Patch("/{id}", func'))
  const struct = handler.slice(0, handler.indexOf("DecodeJSON"))
  return new Set([...struct.matchAll(/json:"(\w+)/g)].map((m) => m[1]))
}

/** A service that stores only what the server would store and refuses unknown fields. */
async function mockService(page: Page) {
  await mockApi(page, { authenticated: true })
  const known = patchFields()
  expect(known.has("triggerType")).toBe(true)
  const state = {
    reject: false,
    service: {
      ...MOCK_SERVICE,
      type: "compose",
      image: "",
      repository: "https://github.com/acme/shop.git",
      branch: "main",
    } as Record<string, unknown>,
  }
  await page.route("**/api/v1/services", (route) =>
    route.fulfill({ json: [state.service] })
  )
  await page.route(`**/api/v1/services/${MOCK_SERVICE.id}`, (route) => {
    if (route.request().method() === "PATCH") {
      const body = route.request().postDataJSON() as Record<string, unknown>
      const unknown = Object.keys(body).filter((key) => !known.has(key))
      if (state.reject || unknown.length > 0) {
        return route.fulfill({
          status: 400,
          json: { error: `refused: ${unknown.join(", ") || "by the test"}` },
        })
      }
      state.service = { ...state.service, ...body }
    }
    return route.fulfill({ json: state.service })
  })
  await page.goto(`/projects/${MOCK_PROJECT.id}/services/${MOCK_SERVICE.id}`)
  await page.getByRole("button", { name: "Service Settings" }).click()
  return state
}

const branchInput = (page: Page) =>
  page
    .locator('[data-slot="field"]')
    .filter({ hasText: "Git Tracking Branch" })
    .getByRole("textbox")

// #303
test("saves the branch and repository and shows them after a reload", async ({
  page,
}) => {
  const state = await mockService(page)
  await page.getByPlaceholder("owner/repo").fill("example/web")
  await branchInput(page).fill("release")
  await page.getByRole("button", { name: "Save Changes" }).click()
  await expect(page.getByRole("button", { name: "Saved" })).toBeVisible()
  expect(state.service.branch).toBe("release")
  expect(state.service.repository).toBe("https://github.com/example/web.git")

  await page.reload()
  await page.getByRole("button", { name: "Service Settings" }).click()
  await expect(branchInput(page)).toHaveValue("release")
  await expect(page.getByPlaceholder("owner/repo")).toHaveValue(
    "https://github.com/example/web.git"
  )
})

test("a refused save shows the reason and never says Saved", async ({
  page,
}) => {
  const state = await mockService(page)
  state.reject = true
  await branchInput(page).fill("release")
  await page.getByRole("button", { name: "Save Changes" }).click()
  await expect(page.getByText("refused: by the test")).toBeVisible()
  await expect(page.getByRole("button", { name: "Saved" })).toHaveCount(0)
})
