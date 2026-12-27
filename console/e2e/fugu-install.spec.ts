import { expect, test } from "@playwright/test"

import { mockApi, MOCK_NODE } from "./fixtures/mock-api"

for (const { memoryUsedMb, warns } of [
  { memoryUsedMb: 16000, warns: true },
  { memoryUsedMb: 4096, warns: false },
]) {
  test(`installing Fugu ${warns ? "warns" : "does not warn"} with ${memoryUsedMb} of 16384 MB in use`, async ({
    page,
  }) => {
    await mockApi(page, { authenticated: true })
    const node = {
      ...MOCK_NODE,
      usage: { ...MOCK_NODE.usage, memoryUsedMb },
    }
    let installed = false
    await page.route("**/api/v1/nodes", (route) =>
      route.fulfill({ json: [node] })
    )
    await page.route(`**/api/v1/nodes/${node.id}`, (route) =>
      route.fulfill({ json: node })
    )
    await page.route(`**/api/v1/nodes/${node.id}/fugu`, (route) => {
      if (route.request().method() === "POST") installed = true
      return route.fulfill({
        json: { installed, applying: false, error: "", usage: {}, rules: {} },
      })
    })
    await page.goto(`/nodes/${node.id}`)
    await page.getByRole("button", { name: "Fugu", exact: true }).click()
    await page.getByRole("button", { name: "Install Fugu" }).click()

    const dialog = page.getByRole("dialog")
    await expect(dialog.getByText("Install Fugu on")).toBeVisible()
    await expect(dialog.getByText("Fugu needs at least 512 MB")).toHaveCount(
      warns ? 1 : 0
    )
    // It is the choice of the person, so the warning does not stop it.
    await dialog.getByRole("button", { name: "Install Fugu" }).click()
    await expect(page.getByText("Running")).toBeVisible()
  })
}

test("a failed installation says why and can be tried again", async ({
  page,
}) => {
  await mockApi(page, { authenticated: true })
  const why = "Fugu was not installed: Fugu: could not download it"
  let error = ""
  await page.route("**/api/v1/nodes", (route) =>
    route.fulfill({ json: [MOCK_NODE] })
  )
  await page.route(`**/api/v1/nodes/${MOCK_NODE.id}`, (route) =>
    route.fulfill({ json: MOCK_NODE })
  )
  await page.route(`**/api/v1/nodes/${MOCK_NODE.id}/fugu`, (route) => {
    if (route.request().method() === "POST") error = why
    return route.fulfill({
      json: { installed: false, applying: false, error, usage: {}, rules: {} },
    })
  })
  await page.goto(`/nodes/${MOCK_NODE.id}?tab=fugu`)
  await page.getByRole("button", { name: "Install Fugu" }).click()
  await page
    .getByRole("dialog")
    .getByRole("button", { name: "Install Fugu" })
    .click()
  await expect(page.getByText(why)).toBeVisible()
  await expect(page.getByText("Not installed", { exact: true })).toBeVisible()
  await expect(
    page.getByRole("main").getByRole("button", { name: "Install Fugu" })
  ).toBeEnabled()
})
