import { expect, test, type Page } from "@playwright/test"

import { mockApi } from "./fixtures/mock-api"

const bucket = {
  id: "bucket-1",
  name: "Offsite",
  endpoint: "https://s3.example.com",
  bucket: "snapshots",
  region: "us-east-1",
  accessKeyId: "example",
  secretAccessKey: "********",
  isDefault: true,
}

const initial = {
  platform_settings: {
    notificationsEnabled: true,
    webhookUrl: "https://discord.example.com/hook",
    slackWebhookUrl: "https://slack.example.com/hook",
    telegramEnabled: true,
    telegramBotToken: "********",
    telegramChatId: "42",
  },
  backup_schedule: {
    enabled: true,
    frequency: "weekly",
    timeUtc: "04:30",
    retentionDays: 7,
  },
  domain_settings: { domain: "tako.example.com", customDnsIp: "198.51.100.42" },
  s3_buckets: [bucket],
}

/** Holds the answer to GET /settings until `answer` is called. */
async function slowSettings(page: Page) {
  await mockApi(page)
  const stored: Record<string, unknown> = { ...initial }
  const saved: Record<string, unknown> = {}
  let answer = () => {}
  const ready = new Promise<void>((resolve) => (answer = resolve))
  let failing = false
  await page.route("**/api/v1/settings", async (route) => {
    await ready
    return failing
      ? route.fulfill({ status: 500, json: { error: "database is locked" } })
      : route.fulfill({ json: stored })
  })
  await page.route("**/api/v1/settings/*", (route) => {
    if (route.request().method() !== "PUT") return route.fallback()
    const key = new URL(route.request().url()).pathname.split("/").pop()!
    saved[key] = route.request().postDataJSON().value
    stored[key] = saved[key]
    return route.fulfill({ json: { status: "ok" } })
  })
  return { saved, answer, fail: (on: boolean) => (failing = on) }
}

// #362: the form was filled before the settings arrived, and Save wrote the blanks.
for (const form of [
  {
    path: "/settings#notifications",
    save: "Save Notification Settings",
    done: "Notification Settings Saved",
    key: "platform_settings" as const,
  },
  {
    path: "/settings#backups",
    save: "Save Snapshot Schedule",
    done: "Schedule Saved",
    key: "backup_schedule" as const,
  },
  {
    path: "/settings#domain",
    save: "Save Domain Settings",
    done: "Domain Settings Saved",
    key: "domain_settings" as const,
  },
]) {
  test(`${form.save} keeps what is stored when the settings load late`, async ({
    page,
  }) => {
    const settings = await slowSettings(page)
    await page.goto(form.path)
    await expect(page.getByText("Loading...")).toBeVisible()
    await expect(page.getByRole("button", { name: form.save })).toHaveCount(0)

    settings.answer()
    await page.getByRole("button", { name: form.save }).click()
    await expect(page.getByText(form.done)).toBeVisible()
    expect(settings.saved[form.key]).toMatchObject(initial[form.key])
  })

  test(`${form.save} is not offered when the settings cannot be read`, async ({
    page,
  }) => {
    const settings = await slowSettings(page)
    settings.fail(true)
    settings.answer()
    await page.goto(form.path)
    await expect(
      page
        .getByRole("alert")
        .getByText("Could not load the settings: database is locked")
    ).toBeVisible()
    await expect(page.getByRole("button", { name: form.save })).toHaveCount(0)

    settings.fail(false)
    await page.getByRole("button", { name: "Retry" }).click()
    await expect(page.getByRole("button", { name: form.save })).toBeVisible()
  })
}

test("buckets are not shown as missing before the settings arrive", async ({
  page,
}) => {
  const settings = await slowSettings(page)
  await page.goto("/settings#storage")
  await expect(page.getByText("Loading...")).toBeVisible()
  await expect(page.getByRole("button", { name: /Add.*Bucket/ })).toHaveCount(0)
  settings.answer()
  await expect(page.getByText("Offsite").first()).toBeVisible()
})

test("a saved schedule is what the form shows the next time", async ({
  page,
}) => {
  const settings = await slowSettings(page)
  settings.answer()
  await page.goto("/settings#backups")
  await page.getByLabel("Keep snapshots for (days)").fill("21")
  await page.getByRole("button", { name: "Save Snapshot Schedule" }).click()
  await expect(page.getByText("Schedule Saved")).toBeVisible()
  await page.evaluate(() => (location.hash = "users"))
  await expect(page.getByLabel("Keep snapshots for (days)")).toHaveCount(0)
  await page.evaluate(() => (location.hash = "backups"))
  await expect(page.getByLabel("Keep snapshots for (days)")).toHaveValue("21")
})

test("a saved domain is what the overview shows", async ({ page }) => {
  const settings = await slowSettings(page)
  settings.answer()
  await page.goto("/settings#domain")
  await page.getByPlaceholder("e.g. tako.example.com").fill("new.example.com")
  await page.getByRole("button", { name: "Save Domain Settings" }).click()
  await expect(page.getByText("Domain Settings Saved")).toBeVisible()
  await page.evaluate(() => (location.hash = "overview"))
  await expect(
    page.getByRole("button", { name: "Configure Cluster Domain" })
  ).toContainText("new.example.com")
})
