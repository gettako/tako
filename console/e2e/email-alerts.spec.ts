import { expect, test } from "@playwright/test"

import { mockApi } from "./fixtures/mock-api"

// #634
test("alerts go to email addresses through one mail server", async ({
  page,
}) => {
  await mockApi(page, { authenticated: true })
  let saved: Record<string, unknown> | undefined
  let mail: Record<string, unknown> = { host: "", port: 0, user: "", from: "" }
  const tested: unknown[] = []
  await page.route("**/api/v1/settings/platform_settings", (route) => {
    if (route.request().method() !== "PUT") return route.fallback()
    saved = route.request().postDataJSON().value
    return route.fulfill({ json: { status: "ok" } })
  })
  await page.route("**/api/v1/settings/mail-server", (route) => {
    if (route.request().method() === "PUT")
      mail = route.request().postDataJSON()
    const { password, ...shown } = mail
    return route.fulfill({ json: { ...shown, hasPassword: Boolean(password) } })
  })
  await page.route("**/api/v1/settings/notifications/test", (route) => {
    tested.push(route.request().postDataJSON().emailRecipients)
    return route.fulfill({
      json: {
        ok: true,
        message: "",
        results: [{ channel: "Email", ok: true }],
      },
    })
  })

  await page.goto("/settings#notifications")
  await page
    .getByRole("checkbox", { name: "Global notification dispatch" })
    .check()
  const addresses = page.getByLabel("Email addresses")
  const save = page.getByRole("button", { name: "Save Notification Settings" })
  await addresses.fill("ops@example.com, nobody")
  const missing = page.getByText("until you set a mail server")
  // In the card of the mail server and at the addresses.
  await expect(missing).toHaveCount(2)
  await save.click()
  await expect(page.getByText("separated by commas.")).toBeVisible()
  expect(saved).toBeUndefined()

  await addresses.fill("ops@example.com, me@example.com")
  await page.getByRole("button", { name: "Set Up" }).click()
  const dialog = page.getByRole("dialog")
  await dialog.getByLabel("Server", { exact: true }).fill("smtp.example.com")
  await dialog.getByLabel("User").fill("tako")
  await dialog.getByLabel("Password").fill("s3cret")
  await dialog.getByLabel("Sender").fill("tako@example.com")
  await dialog.getByRole("button", { name: "Save" }).click()
  await expect(dialog.getByText("The test is on its way")).toBeVisible()
  expect(mail).toEqual({
    host: "smtp.example.com",
    port: 587,
    user: "tako",
    password: "s3cret",
    from: "tako@example.com",
  })
  // The dialog has a form of its own.
  expect(saved).toBeUndefined()
  await dialog.getByRole("button", { name: "Close" }).first().click()
  await expect(missing).toHaveCount(0)
  await expect(
    page.getByText("smtp.example.com, from tako@example.com")
  ).toBeVisible()
  await expect(page.getByRole("button", { name: "Change" })).toBeVisible()

  await page.getByRole("button", { name: "Send Test Alert" }).click()
  await expect(
    page.getByRole("button", { name: "Test Alert Sent" })
  ).toBeVisible()
  expect(tested.at(-1)).toBe("ops@example.com, me@example.com")
  await save.click()
  await expect(
    page.getByRole("button", { name: "Notification Settings Saved" })
  ).toBeVisible()
  expect(saved).toMatchObject({
    emailRecipients: "ops@example.com, me@example.com",
  })
})
