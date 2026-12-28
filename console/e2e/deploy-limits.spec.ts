import { expect, test } from "@playwright/test"

import { mockApi, MOCK_NODE } from "./fixtures/mock-api"

test("an admin sets what a node needs free for a deployment", async ({
  page,
}) => {
  await mockApi(page, { authenticated: true })
  let limits = { minFreeDiskMb: 1024, minFreeMemoryMb: 100 }
  let refuse = true
  await page.route("**/api/v1/nodes/*/deploy-limits", (route) => {
    if (route.request().method() === "PUT") {
      if (refuse) {
        refuse = false
        return route.fulfill({
          status: 400,
          json: { error: "a limit must be from 0 to 1048576 MB" },
        })
      }
      limits = route.request().postDataJSON()
    }
    return route.fulfill({ json: limits })
  })
  await page.goto(`/nodes/${MOCK_NODE.id}`)
  await page.getByRole("button", { name: "Actions" }).click()
  await page.getByRole("menuitem", { name: "Deploy limits" }).click()

  const dialog = page.getByRole("dialog", { name: "Deploy limits" })
  const disk = dialog.getByLabel("Free disk (MB)")
  const save = dialog.getByRole("button", { name: "Save" })
  await expect(disk).toHaveValue("1024")
  await disk.fill("-5")
  await expect(save).toBeDisabled()
  await disk.fill("9999999")
  await save.click()
  await expect(dialog.getByRole("alert")).toContainText("from 0 to 1048576 MB")
  await disk.fill("2048")
  await save.click()
  await expect(dialog).toBeHidden()
  expect(limits).toEqual({ minFreeDiskMb: 2048, minFreeMemoryMb: 100 })
})
