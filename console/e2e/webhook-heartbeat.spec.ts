import { expect, test } from "@playwright/test"

import { mockApi } from "./fixtures/mock-api"

// #542
test("saves and tests a webhook, and a heartbeat with notifications off", async ({
  page,
}) => {
  await mockApi(page, { authenticated: true })
  let saved: Record<string, unknown> = {}
  let tested: Record<string, unknown> = {}
  await page.route("**/api/v1/settings/platform_settings", (route) => {
    if (route.request().method() !== "PUT") return route.fallback()
    saved = route.request().postDataJSON().value
    return route.fulfill({ json: { status: "ok" } })
  })
  await page.route("**/api/v1/settings/notifications/test", (route) => {
    tested = route.request().postDataJSON()
    return route.fulfill({ json: { ok: true, message: "", results: [] } })
  })

  await page.goto("/settings#notifications")
  const save = page.getByRole("button", { name: "Save Notification Settings" })
  const heartbeat = page.getByLabel("Heartbeat URL")

  const dispatch = page.getByRole("checkbox", {
    name: "Global Notification Dispatch",
  })

  await dispatch.check()
  await page.getByLabel("Webhook URL", { exact: true }).fill("nope")
  await heartbeat.fill("nope")
  await save.click()
  await expect(page.getByText("Enter a valid webhook URL.")).toBeVisible()
  await expect(page.getByText("Enter a valid heartbeat URL.")).toBeVisible()
  expect(saved).toEqual({})

  const hook = {
    alertWebhookUrl: "https://hooks.example.com/tako",
    alertWebhookSecret: "s3cret",
  }
  await page
    .getByLabel("Webhook URL", { exact: true })
    .fill(hook.alertWebhookUrl)
  await page.getByLabel(/Signing Secret/).fill(hook.alertWebhookSecret)
  await page.getByRole("button", { name: "Send Test Alert" }).click()
  await expect(
    page.getByRole("button", { name: "Test alert sent" })
  ).toBeVisible()
  expect(tested).toMatchObject(hook)

  await dispatch.uncheck()
  await expect(heartbeat).toBeEnabled()
  await heartbeat.fill("https://ping.example.com/abc")
  await save.click()
  await expect(
    page.getByRole("button", { name: "Notification Settings Saved" })
  ).toBeVisible()
  expect(saved).toMatchObject({
    ...hook,
    heartbeatUrl: "https://ping.example.com/abc",
    notificationsEnabled: false,
  })
})
