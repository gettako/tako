import { expect, test } from "@playwright/test"
import { mockApi } from "./fixtures/mock-api"

test("shows the offline node and gates retirement until it reconnects", async ({
  page,
}) => {
  await mockApi(page, { authenticated: true })
  let state = {
    currentFingerprint: "a".repeat(64),
    nextFingerprint: "",
    remainingNodes: [] as string[],
  }
  await page.route("**/api/v1/system/ca-rotation", async (route) => {
    if (route.request().method() === "POST") {
      state = {
        ...state,
        nextFingerprint: "b".repeat(64),
        remainingNodes: ["worker-offline"],
      }
    }
    await route.fulfill({ json: state })
  })
  await page.route("**/api/v1/system/ca-rotation/finalize", async (route) => {
    expect(state.remainingNodes).toEqual([])
    state = {
      currentFingerprint: state.nextFingerprint,
      nextFingerprint: "",
      remainingNodes: [],
    }
    await route.fulfill({ json: state })
  })

  await page.goto("/nodes")
  await expect(page.getByRole("button", { name: "CA rotation" })).toHaveCount(0)
  await expect(page.getByRole("button", { name: "Live Traffic" })).toBeVisible()
  await page.getByRole("button", { name: "More actions" }).click()
  await page.getByRole("menuitem", { name: "CA rotation" }).click()
  const dialog = page.getByRole("dialog", { name: "Rotate the agent CA" })
  await dialog.getByRole("button", { name: "Start rotation" }).click()
  await expect(dialog.getByText("worker-offline")).toBeVisible()
  const retire = dialog.getByRole("button", { name: "Retire old CA" })
  await expect(retire).toBeDisabled()

  state = { ...state, remainingNodes: [] }
  await expect(retire).toBeEnabled({ timeout: 10_000 })
  await retire.click()
  await expect(dialog.getByRole("status")).toHaveText("The new CA is active.")
})

test("the menu of the page header does not repeat its buttons", async ({
  page,
}) => {
  await mockApi(page, { authenticated: true })
  await page.goto("/nodes")
  const menu = page.getByRole("button", { name: "More actions" })
  await menu.click()
  await expect(page.getByRole("menuitem")).toHaveText(["CA rotation"])
  await page.keyboard.press("Escape")
  await page.setViewportSize({ width: 390, height: 844 })
  await menu.click()
  await expect(page.getByRole("menuitem")).toHaveText([
    "CA rotation",
    "Live Traffic",
  ])
})
