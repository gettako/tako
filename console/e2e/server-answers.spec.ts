import { expect, test, type Page } from "@playwright/test"

import {
  mockApi,
  MOCK_NODE,
  MOCK_PROJECT,
  MOCK_SERVICE,
  MOCK_USER,
} from "./fixtures/mock-api"

const profile = {
  ...MOCK_USER,
  role: "member",
  handle: "sam",
  timezone: "Asia/Tokyo (UTC+09:00)",
}

async function answerOn(page: Page, method: string, url: string, json: object) {
  await page.route(url, (route) =>
    route.request().method() === method
      ? route.fulfill({ json })
      : route.fallback()
  )
}

// #308: handle and timezone were one setting for everybody, which only admins may write.
test("a member saves a handle and timezone of their own", async ({ page }) => {
  await mockApi(page)
  await answerOn(page, "GET", "**/api/v1/auth/me", {
    authenticated: true,
    user: profile,
  })
  await answerOn(page, "GET", "**/api/v1/settings", {
    user_profile_extra: { handle: "somebody-else", timezone: "UTC" },
  })
  const saved: unknown[] = []
  await page.route("**/api/v1/auth/profile", (route) => {
    const body = route.request().postDataJSON()
    saved.push(body)
    return route.fulfill({ json: { ...profile, ...body } })
  })
  await page.goto("/profile")
  const handle = page.getByLabel("Username")
  await expect(handle).toHaveValue("sam")
  await expect(page.getByText("Asia/Tokyo").first()).toBeVisible()

  await handle.fill("robin")
  await page.getByRole("button", { name: "Save Profile Changes" }).click()
  await expect(page.getByText("Changes Saved")).toBeVisible()
  await expect(page.getByText("@robin")).toBeVisible()
  expect(saved).toEqual([
    expect.objectContaining({ handle: "robin", timezone: profile.timezone }),
  ])
})

// #327: the answer names the nodes that refused.
test("a Traefik update some nodes refused is not shown as started", async ({
  page,
}) => {
  await mockApi(page)
  const message = "Traefik update accepted by 1 of 2 nodes, not by worker-a"
  await answerOn(page, "POST", "**/api/v1/system/update", {
    success: false,
    message,
    updatedComponents: ["traefik"],
    nodes: [
      { nodeId: "node-1", nodeName: "tako-master", ok: true },
      { nodeId: "node-2", nodeName: "worker-a", ok: false, error: "offline" },
    ],
  })
  await page.goto("/settings")
  await page.getByRole("button", { name: "Update Tako" }).click()
  const dialog = page.getByRole("dialog")
  await dialog.getByRole("button", { name: /^Traefik/ }).click()
  await dialog.getByRole("button", { name: "Start Update" }).click()
  await expect(dialog.getByRole("alert").getByText(message)).toBeVisible()
  await expect(dialog.getByText("Update started")).toHaveCount(0)
})

// #339: one channel that worked hid the ones that did not.
test("the notification test names each channel that failed", async ({
  page,
}) => {
  await mockApi(page)
  await answerOn(page, "GET", "**/api/v1/settings", {
    platform_settings: {
      notificationsEnabled: true,
      webhookUrl: "https://hooks.example.com/a",
      slackWebhookUrl: "https://hooks.example.com/b",
    },
  })
  await answerOn(page, "POST", "**/api/v1/settings/notifications/test", {
    ok: true,
    message: "Test alert dispatched via Discord Webhook.",
    results: [
      { channel: "Discord Webhook", ok: true, statusCode: 204 },
      { channel: "Slack Webhook", ok: false, error: "HTTP status 404" },
    ],
  })
  await page.goto("/settings")
  await page.getByRole("button", { name: "Configure Notifications" }).click()
  await page.getByRole("button", { name: "Send Test Alert" }).click()
  await expect(
    page
      .getByRole("alert")
      .getByText(
        "Delivered to Discord Webhook. Not delivered to Slack Webhook: HTTP status 404"
      )
  ).toBeVisible()
  await expect(page.getByText("Test alert sent")).toHaveCount(0)
})

// #334: only the server writes the audit log.
test("actions leave the audit log to the server", async ({ page }) => {
  await mockApi(page)
  const calls: string[] = []
  page.on("request", (request) => {
    if (request.method() !== "GET")
      calls.push(`${request.method()} ${new URL(request.url()).pathname}`)
  })
  await answerOn(
    page,
    "PATCH",
    `**/api/v1/services/${MOCK_SERVICE.id}`,
    MOCK_SERVICE
  )
  await answerOn(page, "POST", `**/api/v1/nodes/${MOCK_NODE.id}/prune`, {
    spaceReclaimedBytes: 1024,
    imagesDeleted: 1,
  })
  await page.goto(`/projects/${MOCK_PROJECT.id}/services/${MOCK_SERVICE.id}`)
  await page.getByRole("button", { name: "Restart", exact: true }).click()
  await expect.poll(() => calls.length).toBe(1)
  await page.goto(`/nodes/${MOCK_NODE.id}`)
  await page.getByRole("button", { name: "Actions" }).click()
  await page.getByRole("menuitem", { name: "Prune Docker Cache" }).click()
  await expect(page.getByText("Freed 1")).toBeVisible()
  expect(calls).toEqual([
    `PATCH /api/v1/services/${MOCK_SERVICE.id}`,
    `POST /api/v1/nodes/${MOCK_NODE.id}/prune`,
  ])
})

// #321: `ready` means the stream was down, so changes may have been missed.
test("services are read again when their event stream reconnects", async ({
  page,
}) => {
  await mockApi(page)
  let status = "running"
  let connections = 0
  await page.route("**/api/v1/services", (route) =>
    route.fulfill({ json: [{ ...MOCK_SERVICE, status }] })
  )
  await page.route("**/api/v1/events/services", (route) => {
    if (++connections > 1) status = "stopped"
    return route.fulfill({
      contentType: "text/event-stream",
      body: "retry: 1500\n\nevent: ready\ndata: {}\n\n",
    })
  })
  await page.goto(`/projects/${MOCK_PROJECT.id}/services/${MOCK_SERVICE.id}`)
  await expect(page.getByText("running", { exact: true }).first()).toBeVisible()
  // Sooner than the 15 s fallback poll.
  await expect(page.getByText("stopped", { exact: true }).first()).toBeVisible({
    timeout: 8_000,
  })
})

// #332: the password was the same, published one in every installation.
test("a template with a database gets a password of its own", async ({
  page,
}) => {
  await mockApi(page)
  const created: {
    composeFile: string
    envVars: { key: string; value: string }[]
  }[] = []
  await page.route("**/api/v1/services", (route) => {
    if (route.request().method() !== "POST") return route.fallback()
    created.push(route.request().postDataJSON())
    return route.fulfill({ status: 201, json: MOCK_SERVICE })
  })
  for (const name of ["stack-one", "stack-two"]) {
    await page.goto(`/projects/${MOCK_PROJECT.id}`)
    await page
      .getByRole("button", { name: /Service/ })
      .first()
      .click()
    const dialog = page.getByRole("dialog")
    await dialog.getByRole("tab", { name: "Compose" }).click()
    await dialog
      .getByRole("button", { name: "Deploy from Stack Template" })
      .click()
    await dialog.getByRole("button", { name: /PostgreSQL/ }).click()
    await dialog.getByPlaceholder("e.g. auth-gateway").fill(name)
    await dialog.locator('button[type="submit"]').click()
    await expect(dialog).toHaveCount(0)
  }
  const passwords = created.map(
    (body) => body.envVars.find((env) => env.key === "POSTGRES_PASSWORD")?.value
  )
  expect(passwords[0]).toMatch(/^[0-9a-f]{48}$/)
  expect(passwords[1]).not.toBe(passwords[0])
  expect(created[0].composeFile).toContain("${POSTGRES_PASSWORD}")
})

// #321: the browser gives up on an event stream for good after an answer that is not 200.
test("event streams come back after a proxy error", async ({ page }) => {
  await mockApi(page)
  let calls = 0
  await page.route("**/api/v1/events/nodes", (route) => {
    calls++
    return calls === 1
      ? route.fulfill({ status: 502, body: "Bad Gateway" })
      : route.fulfill({
          contentType: "text/event-stream",
          body: `event: snapshot\ndata: ${JSON.stringify([
            { ...MOCK_NODE, name: "renamed-node" },
          ])}\n\n`,
        })
  })
  await page.goto("/dashboard")
  await expect(page.getByText("renamed-node").first()).toBeVisible({
    timeout: 15_000,
  })
})
