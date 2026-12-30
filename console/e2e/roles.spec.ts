import { expect, test, type Page } from "@playwright/test"

import { MOCK_PROJECT, MOCK_USER, mockApi } from "./fixtures/mock-api"

const signInAs = (page: Page, role: string) =>
  page.route("**/api/v1/auth/me", (route) =>
    route.fulfill({
      json: { authenticated: true, user: { ...MOCK_USER, role } },
    })
  )

test("a token that cannot be made is asked for once, then on request", async ({
  page,
}) => {
  await mockApi(page, { authenticated: true })
  let requests = 0
  await page.route("**/api/v1/nodes/enroll-token", (route) => {
    requests++
    return requests === 1
      ? route.fulfill({ status: 500, json: { error: "no token today" } })
      : route.fulfill({ json: { token: "tk_1", ca_fingerprint: "ab" } })
  })
  await page.goto("/nodes")
  await page.getByRole("button", { name: "Connect node" }).click()
  const dialog = page.getByRole("dialog")
  await expect(dialog).toContainText("no token today")
  await page.waitForTimeout(700)
  expect(requests).toBe(1)
  await expect(dialog).not.toContainText("Issuing enrollment token")

  await dialog.getByRole("button", { name: "New token" }).click()
  await expect(dialog).toContainText("--token 'tk_1'")
  await expect(dialog).not.toContainText("no token today")
  expect(requests).toBe(2)
})

for (const { role, count } of [
  { role: "admin", count: 1 },
  { role: "member", count: 0 },
]) {
  test(`${role}: ${count} button to connect a node`, async ({ page }) => {
    await mockApi(page, { authenticated: true })
    await signInAs(page, role)
    for (const { path, ready } of [
      { path: "/nodes", ready: "Live traffic" },
      { path: "/dashboard", ready: "Create project" },
    ]) {
      await page.goto(path)
      await expect(page.getByRole("button", { name: ready })).toBeVisible()
      await expect(
        page.getByRole("button", { name: /^connect node$/i })
      ).toHaveCount(count)
    }
  })
}

// #416
for (const { role, count } of [
  { role: "admin", count: 1 },
  { role: "member", count: 0 },
]) {
  test(`${role}: ${count} way to create a Compose stack`, async ({ page }) => {
    await mockApi(page, { authenticated: true })
    await signInAs(page, role)
    await page.goto(`/projects/${MOCK_PROJECT.id}`)
    await page.getByRole("button", { name: "Select service type" }).click()
    const menu = page.getByRole("menu")
    await expect(menu.getByText("Container image")).toBeVisible()
    await expect(menu.getByText("Docker Compose")).toHaveCount(count)
    await menu.getByText("Container image").click()
    const tabs = page.getByRole("tablist", { name: "Service type" })
    await expect(tabs.getByRole("tab", { name: "Application" })).toBeVisible()
    await expect(tabs.getByRole("tab", { name: "Compose" })).toHaveCount(count)
  })
}

test("the only admin has no role to change, and giving it up asks first", async ({
  page,
}) => {
  await mockApi(page, { authenticated: true })
  const admin = { ...MOCK_USER, role: "admin" }
  const other = {
    ...admin,
    id: "user-2",
    name: "Robin",
    email: "robin@example.com",
  }
  let users = [admin, { ...other, role: "member" }]
  const roles: unknown[] = []
  await signInAs(page, "admin")
  await page.route("**/api/v1/auth/users", (route) =>
    route.fulfill({ json: users })
  )
  await page.route(`**/api/v1/auth/users/${admin.id}/role`, (route) => {
    roles.push(route.request().postDataJSON())
    return route.fulfill({ json: { ...admin, role: "member" } })
  })
  await page.goto("/settings#users")
  const row = page.getByRole("row").filter({ hasText: admin.email })
  await expect(row.getByText("Admin", { exact: true })).toBeVisible()
  await expect(row.getByLabel("Assigned role")).toHaveCount(0)
  await expect(row.getByTitle("Deactivate user")).toHaveCount(0)
  await expect(page.getByLabel("Assigned role")).toHaveCount(1)

  users = [admin, other]
  await page.reload()
  const dialog = page.getByRole("dialog", { name: "Give up your admin role?" })
  const demote = async () => {
    await row.getByLabel("Assigned role").click()
    await page.getByRole("option", { name: /Member/ }).click()
  }
  await demote()
  await dialog.getByRole("button", { name: "Cancel" }).click()
  await expect(dialog).toHaveCount(0)
  expect(roles).toEqual([])
  await demote()
  await dialog.getByRole("button", { name: "Become a member" }).click()
  await expect(page).toHaveURL(/\/dashboard$/)
  expect(roles).toEqual([{ role: "member" }])
})
