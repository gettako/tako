import { expect, test } from "@playwright/test"

import { mockApi, MOCK_PROJECT, MOCK_SERVICE } from "./fixtures/mock-api"

test("protects a domain with a password and opens it again", async ({
  page,
}) => {
  await mockApi(page, { authenticated: true })

  const domain = {
    id: "dom-1",
    domain: "storefront.gettako.dev",
    ssl: true,
    primary: true,
    port: 3000,
    path: "/",
    createdAt: "2026-12-01T00:00:00Z",
    authUsers: [] as string[],
  }
  const service = { ...MOCK_SERVICE, domainDetails: [domain] }
  const json = (body: unknown, status = 200) => ({
    status,
    contentType: "application/json",
    body: JSON.stringify(body),
  })
  await page.route("**/api/v1/services", (route) =>
    route.fulfill(json([service]))
  )
  await page.route(`**/api/v1/services/${MOCK_SERVICE.id}`, (route) =>
    route.fulfill(json(service))
  )
  await page.route(`**/api/v1/projects/${MOCK_PROJECT.id}`, (route) =>
    route.fulfill(json(MOCK_PROJECT))
  )
  const sent: { username: string; password: string }[][] = []
  let refuse = true
  await page.route("**/domains/storefront.gettako.dev/auth", (route) => {
    if (refuse) {
      refuse = false
      return route.fulfill(
        json({ error: "Nothing was changed: update the node first" }, 502)
      )
    }
    const { users } = route.request().postDataJSON()
    sent.push(users)
    domain.authUsers = users.map((u: { username: string }) => u.username)
    return route.fulfill(json(domain))
  })

  await page.goto(`/projects/${MOCK_PROJECT.id}/services/${MOCK_SERVICE.id}`)
  await page.getByRole("button", { name: "Service Settings" }).click()
  await page
    .getByRole("button", { name: /Domains & Routing/ })
    .first()
    .click()

  const open = page.getByRole("button", {
    name: "Password protection for storefront.gettako.dev",
  })
  await expect(open).toHaveText("Set password")
  await open.click()

  const dialog = page.getByRole("dialog")
  await dialog.getByLabel("Username 1").fill("ana")
  await dialog.getByLabel("Password 1").fill("correct horse")
  await dialog.getByRole("button", { name: "Save" }).click()
  await expect(dialog.getByRole("alert")).toHaveText(/update the node first/)
  await dialog.getByRole("button", { name: "Save" }).click()
  await expect(dialog).toBeHidden()
  await expect(open).toHaveText("Edit password")

  // A stored user keeps the password when the field stays empty.
  await open.click()
  await expect(dialog.getByLabel("Username 1")).toHaveValue("ana")
  await expect(dialog.getByLabel("Password 1")).toHaveValue("")
  await dialog.getByRole("button", { name: "Add user" }).click()
  await dialog.getByLabel("Username 2").fill("bob")
  await dialog.getByLabel("Password 2").fill("another one")
  await page.screenshot({ path: "test-results/domain-auth.png" })
  await dialog.getByRole("button", { name: "Save" }).click()
  await expect(dialog).toBeHidden()

  await open.click()
  await dialog.getByRole("button", { name: "Remove user 1" }).click()
  await dialog.getByRole("button", { name: "Remove user 1" }).click()
  await dialog.getByRole("button", { name: "Remove protection" }).click()
  await expect(open).toHaveText("Set password")

  expect(sent).toEqual([
    [{ username: "ana", password: "correct horse" }],
    [
      { username: "ana", password: "" },
      { username: "bob", password: "another one" },
    ],
    [],
  ])
})
