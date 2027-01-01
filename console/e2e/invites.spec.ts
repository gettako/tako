import { expect, test, type Page } from "@playwright/test"

import { mockApi } from "./fixtures/mock-api"

/** A server that keeps the invites. Mail goes out while `error` is empty. */
async function inviteServer(page: Page, host: string) {
  await mockApi(page, { authenticated: true })
  const state = {
    error: "",
    invites: [] as { id: string; token: string }[],
    sent: [] as { path: string; body: unknown }[],
  }
  await page.route("**/api/v1/settings/mail-server", (route) =>
    route.fulfill({
      json: { host, port: 587, user: "", from: "", hasPassword: false },
    })
  )
  await page.route("**/api/v1/settings", (route) =>
    route.fulfill({ json: { user_invites: state.invites } })
  )
  await page.route("**/api/v1/settings/user_invites", (route) => {
    state.invites = route.request().postDataJSON().value
    return route.fulfill({ json: {} })
  })
  await page.route("**/api/v1/auth/invites/*/email", (route) => {
    if (state.error)
      return route.fulfill({ status: 502, json: { error: state.error } })
    const path = new URL(route.request().url()).pathname
    state.sent.push({ path, body: route.request().postDataJSON() })
    return route.fulfill({ status: 204 })
  })
  await page.goto("/settings#users")
  return state
}

async function invite(page: Page, email: string, button: string) {
  await page.getByRole("button", { name: "Invite Member" }).click()
  const dialog = page.getByRole("dialog")
  await dialog.getByPlaceholder("colleague@company.com").fill(email)
  await dialog.getByRole("button", { name: button }).click()
  return dialog
}

// #665
test("an invite goes out by email, and again from the list", async ({
  page,
}) => {
  const server = await inviteServer(page, "smtp.example.com")
  const dialog = await invite(page, "sam@example.com", "Send Invite")
  await expect(
    dialog.getByText("Invite sent to sam@example.com.")
  ).toBeVisible()
  const { id, token } = server.invites[0]
  await expect(dialog.getByRole("textbox")).toHaveValue(
    new RegExp(`/invite#token=${token}$`)
  )
  await dialog.getByRole("button", { name: "Done" }).click()

  const again = page.getByRole("button", { name: "Send by Email" })
  await again.click()
  await expect.poll(() => server.sent.length).toBe(2)
  for (const { path, body } of server.sent) {
    expect(path).toBe(`/api/v1/auth/invites/${id}/email`)
    expect(body).toEqual({ consoleUrl: new URL(page.url()).origin })
  }

  server.error = "451 not now"
  await again.click()
  await expect(
    page.getByText("Could not email the invite to sam@example.com: 451 not now")
  ).toBeVisible()
})

test("an invite whose email fails keeps its link", async ({ page }) => {
  const server = await inviteServer(page, "smtp.example.com")
  server.error = "451 not now"
  const dialog = await invite(page, "sam@example.com", "Send Invite")
  await expect(dialog.getByRole("alert")).toContainText(
    "Could not send the email: 451 not now"
  )
  await expect(
    dialog.getByRole("button", { name: "Copy Invite Link" })
  ).toBeVisible()
})

test("without a mail server an invite is a link to copy", async ({ page }) => {
  const server = await inviteServer(page, "")
  const dialog = await invite(page, "sam@example.com", "Generate Invite Link")
  await expect(dialog.getByText("Invite link created")).toBeVisible()
  await dialog.getByRole("button", { name: "Done" }).click()
  await expect(page.getByRole("button", { name: "Revoke" })).toBeVisible()
  await expect(page.getByRole("button", { name: "Send by Email" })).toBeHidden()
  expect(server.sent).toEqual([])

  await page.getByRole("button", { name: "Invite Member" }).click()
  await page.getByRole("button", { name: "Set up a mail server" }).click()
  await expect(
    page.getByRole("dialog").getByLabel("Server", { exact: true })
  ).toBeVisible()
})

// #688: the server and the profile ask for the same.
test("the invite page asks for ten characters", async ({ page }) => {
  await mockApi(page)
  await page.goto("/invite#token=inv_a")
  const password = page.getByLabel("Password", { exact: true })
  const refusal = page.getByText("Password must be at least 10 characters.")
  await password.fill("ninechars")
  await password.press("Enter")
  await expect(refusal).toBeVisible()
  await password.fill("tenletters")
  await password.press("Enter")
  await expect(refusal).toBeHidden()
})

test("the invite page takes the token from new and old links", async ({
  page,
}) => {
  await mockApi(page)
  for (const link of ["/invite#token=inv_a", "/invite?token=inv_a"]) {
    await page.goto("about:blank")
    await page.goto(link)
    await expect(page.getByLabel("Invite token")).toHaveValue("inv_a")
  }
})
