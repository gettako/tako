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

// #308: the handle was one setting for everybody, which only admins may write.
// #429: saving also replaced a time zone that the console never used.
test("a member saves a handle of their own and nothing else changes", async ({
  page,
}) => {
  await mockApi(page)
  await answerOn(page, "GET", "**/api/v1/auth/me", {
    authenticated: true,
    user: profile,
  })
  await answerOn(page, "GET", "**/api/v1/settings", {
    user_profile_extra: { handle: "somebody-else" },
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
  await expect(page.getByText(/time ?zone/i)).toHaveCount(0)

  await handle.fill("robin")
  await page.getByRole("button", { name: "Save Profile Changes" }).click()
  await expect(page.getByText("Changes Saved")).toBeVisible()
  await expect(page.getByText("@robin")).toBeVisible()
  expect(saved).toEqual([expect.objectContaining({ handle: "robin" })])
  expect(saved[0]).not.toHaveProperty("timezone")
})

// #465: the email signs in, so changing it takes the password.
test("a new email asks for the password, a new name does not", async ({
  page,
}) => {
  await mockApi(page)
  await answerOn(page, "GET", "**/api/v1/auth/me", {
    authenticated: true,
    user: profile,
  })
  const saved: Record<string, unknown>[] = []
  await page.route("**/api/v1/auth/profile", (route) => {
    const body = route.request().postDataJSON()
    saved.push(body)
    return route.fulfill({ json: { ...profile, ...body } })
  })
  await page.goto("/profile")
  const save = page.getByRole("button", { name: "Save Profile Changes" })
  const password = page.getByLabel("Current password")

  await expect(page.getByLabel("Username")).toHaveValue("sam")
  await expect(password).toHaveCount(0)
  await page.getByLabel("Email").fill("sam@new.example.com")
  await password.fill("secret")
  await save.click()
  await expect(password).toHaveCount(0)
  expect(saved).toEqual([
    expect.objectContaining({
      email: "sam@new.example.com",
      password: "secret",
    }),
  ])
})

// #470: every refresh fetched lists that no page took from there.
test("the dashboard does not fetch users, snapshots or passkeys", async ({
  page,
}) => {
  await mockApi(page)
  const paths: string[] = []
  page.on("request", (request) => paths.push(new URL(request.url()).pathname))
  const last = page.waitForResponse("**/api/v1/system/version")
  await page.goto("/dashboard")
  await last
  await page.waitForLoadState("networkidle")
  expect(paths).toContain("/api/v1/auth/sessions")
  expect(
    paths.filter((path) => /(users|snapshots|passkeys)$/.test(path))
  ).toEqual([])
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
  await page
    .getByRole("button", { name: "Notifications Discord, Slack" })
    .click()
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
  await page.getByRole("button", { name: "Prune Docker Cache" }).click()
  await page.getByRole("dialog").getByRole("button", { name: "Prune" }).click()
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
  await page.route("**/api/v1/events/nodes", (route) => {
    if (++connections > 1) status = "stopped"
    return route.fulfill({
      contentType: "text/event-stream",
      body: `retry: 1500\n\nevent: snapshot\ndata: ${JSON.stringify([MOCK_NODE])}\n\n`,
    })
  })
  await page.goto(`/projects/${MOCK_PROJECT.id}/services/${MOCK_SERVICE.id}`)
  await expect(page.getByText("running", { exact: true }).first()).toBeVisible()
  // Sooner than the 15 s fallback poll.
  await expect(page.getByText("stopped", { exact: true }).first()).toBeVisible({
    timeout: 8_000,
  })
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

async function serviceSettings(page: Page, tab: RegExp, service: object = {}) {
  await answerOn(page, "GET", "**/api/v1/services", [
    { ...MOCK_SERVICE, ...service },
  ])
  await answerOn(page, "GET", `**/api/v1/services/${MOCK_SERVICE.id}`, {
    ...MOCK_SERVICE,
    ...service,
  })
  await page.goto(`/projects/${MOCK_PROJECT.id}/services/${MOCK_SERVICE.id}`)
  await page.getByRole("button", { name: "Service Settings" }).click()
  await page.getByRole("button", { name: tab }).first().click()
}

// #290: the variables were saved, but the containers still ran with the old ones.
test("a redeploy that did not start is not shown as saved variables", async ({
  page,
}) => {
  await mockApi(page)
  const reason =
    "Saved, but not applied: the node is draining and takes no deployments"
  await page.route(`**/api/v1/services/${MOCK_SERVICE.id}/env`, (route) =>
    route.fulfill({
      json: route.request().postDataJSON() ?? [],
      headers: { "X-Tako-Redeploy-Error": reason },
    })
  )
  await serviceSettings(page, /Environment Variables/)
  await page.getByRole("button", { name: "Add Variable" }).click()
  await page.getByPlaceholder("KEY").last().fill("APP_ENV")
  await page.getByPlaceholder("VALUE").last().fill("production")
  await page.getByRole("button", { name: "Save Variables" }).click()
  await expect(page.getByRole("alert").getByText(reason)).toBeVisible()
  await expect(page.getByText("Variables Saved")).toHaveCount(0)
})

test("replicas that did not change show the reason", async ({ page }) => {
  await mockApi(page)
  const warning =
    "Saved, but the service still runs 1 replicas because the redeploy did not start: the node is draining"
  await answerOn(page, "PATCH", `**/api/v1/services/${MOCK_SERVICE.id}`, {
    ...MOCK_SERVICE,
    replicas: 2,
    warning,
  })
  await serviceSettings(page, /CPU & Memory/)
  await page.getByRole("button", { name: "Save limits" }).click()
  await expect(page.getByRole("alert").getByText(warning)).toBeVisible()
  await expect(page.getByText("Specs Saved")).toHaveCount(0)
})

// #245, #277: none of these ever had an effect on a Compose service.
test("a Compose service offers no limits and no replicas", async ({ page }) => {
  await mockApi(page)
  await serviceSettings(page, /Domains & Routing/, {
    type: "compose",
    composeFile: "services: {}",
  })
  await expect(page.getByRole("button", { name: /CPU & Memory/ })).toHaveCount(
    0
  )
})

const storedBucket = {
  id: "bucket-1",
  name: "Team bucket",
  endpoint: "https://s3.example.com",
  bucket: "team-bucket",
  region: "auto",
  accessKeyId: "example",
  secretAccessKey: "********",
  forcePathStyle: false,
  isDefault: true,
}

// #333: nothing had tested the registry or the bucket.
test("the settings overview claims only what the server knows", async ({
  page,
}) => {
  await mockApi(page)
  await answerOn(page, "GET", "**/api/v1/registries", [
    {
      id: "reg-1",
      name: "Team registry",
      serverUrl: "registry.example.com",
      username: "deployer",
      createdAt: "2026-01-01T00:00:00Z",
    },
  ])
  await answerOn(page, "GET", "**/api/v1/settings", {
    s3_buckets: [storedBucket],
    git_providers: [
      { id: "git-1", type: "github", name: "Team", connected: false },
    ],
  })
  await page.goto("/settings")
  await expect(page.getByRole("button", { name: "Domain" })).toBeVisible()
  for (const claim of ["Authenticated", "Storage Ready", "Connected"]) {
    await expect(page.getByText(claim, { exact: true })).toHaveCount(0)
  }
  await expect(page.getByText(/Synced$/)).toHaveCount(0)
})

// #335: the server answers "ok", the console waited for "success".
test("a service backup kept on the server is not shown as a failure", async ({
  page,
}) => {
  await mockApi(page)
  await answerOn(page, "GET", "**/api/v1/services/*/backup", [
    { id: "plan-1", name: "Nightly", enabled: true, cronSchedule: "0 2 * * *" },
  ])
  const message = "Backup saved locally (no S3 destination configured)."
  await answerOn(page, "POST", "**/api/v1/services/*/backup", {
    ok: true,
    message,
    filename: "service-storefront-api.tar.gz",
    s3Synced: false,
  })
  await serviceSettings(page, /Backups & S3 Storage/)
  await page.getByTitle("Run Backup Now").click()
  await expect(page.getByRole("status").getByText(message)).toBeVisible()
  await expect(page.getByRole("alert").getByText(message)).toHaveCount(0)
})

// #422: ranges up to a day were offered over samples of a few minutes.
test("the metrics of a service cover what the server keeps", async ({
  page,
}) => {
  await mockApi(page)
  await page.goto(`/projects/${MOCK_PROJECT.id}/services/${MOCK_SERVICE.id}`)
  const metrics = page.getByRole("region", {
    name: "Resource Utilization Trend",
  })
  await expect(metrics).toContainText("14.5%")
  await expect(metrics.getByText("Last 15 minutes")).toBeVisible()
  await expect(metrics.getByRole("button")).toHaveCount(0)

  await answerOn(page, "GET", "**/api/v1/services/*/metrics?*", [])
  await page.reload()
  await expect(metrics).toContainText("No metrics in the last 15 minutes.")
  await expect(metrics.locator("svg")).toHaveCount(0)
})

// #337: a Compose file sets its own policy, and the server does not send it.
test("a Compose service states no restart policy", async ({ page }) => {
  await mockApi(page)
  await page.goto(`/projects/${MOCK_PROJECT.id}/services/${MOCK_SERVICE.id}`)
  await expect(page.getByText("unless-stopped")).toBeVisible()
  await answerOn(page, "GET", "**/api/v1/services", [
    { ...MOCK_SERVICE, type: "docker-compose" },
  ])
  await answerOn(page, "GET", `**/api/v1/services/${MOCK_SERVICE.id}`, {
    ...MOCK_SERVICE,
    type: "docker-compose",
  })
  await page.reload()
  await expect(page.getByText("Git Repository")).toBeVisible()
  await expect(page.getByText("Restart Policy")).toHaveCount(0)
  await expect(page.getByText("unless-stopped")).toHaveCount(0)
})

// #342: the result was a fixed "200", and a failed test read "Not tested".
test("a bucket test shows what the server found and stores nothing", async ({
  page,
}) => {
  await mockApi(page)
  await answerOn(page, "GET", "**/api/v1/settings", {
    s3_buckets: [storedBucket],
  })
  const writes: string[] = []
  page.on("request", (request) => {
    if (request.method() === "PUT") writes.push(request.url())
  })
  const reason = "Bucket 'team-bucket' not found on s3.example.com (HTTP 404)."
  await answerOn(page, "POST", "**/api/v1/settings/s3/test", {
    ok: false,
    message: "",
    error: reason,
  })
  await page.goto("/settings#storage")
  await expect(page.getByText("Not tested", { exact: true })).toBeVisible()
  await page.getByRole("button", { name: "Test Connection" }).click()
  await expect(page.getByRole("alert").getByText(reason)).toBeVisible()
  await expect(page.getByText("Test failed", { exact: true })).toBeVisible()
  await expect(page.getByText("Not tested", { exact: true })).toHaveCount(0)

  const found =
    "Bucket 'team-bucket' on s3.example.com reached and credentials verified (HTTP 204)."
  await answerOn(page, "POST", "**/api/v1/settings/s3/test", {
    ok: true,
    message: found,
  })
  await page.getByRole("button", { name: "Test Connection" }).click()
  await expect(page.getByText(found)).toBeVisible()
  await expect(page.getByText("1 reachable")).toBeVisible()
  await expect(page.getByText(/\(200\)/)).toHaveCount(0)
  expect(writes).toEqual([])
})

// #338: no node reports disk throughput, so the chart was always a flat zero.
test("a node shows no disk throughput", async ({ page }) => {
  await mockApi(page)
  await page.goto(`/nodes/${MOCK_NODE.id}`)
  await expect(page.getByRole("heading", { name: "Network" })).toBeVisible()
  await expect(page.getByText(/Disk I\/O/)).toHaveCount(0)
})

// #367: a browser allows six HTTP/1.1 connections to a host, for all tabs together.
test("a tab holds one event stream", async ({ page }) => {
  await mockApi(page)
  await page.addInitScript(() => {
    const opened: EventSource[] = []
    const Native = window.EventSource
    window.EventSource = class extends Native {
      constructor(url: string | URL, init?: EventSourceInit) {
        super(url, init)
        opened.push(this)
      }
    }
    Object.assign(window, {
      openStreams: () =>
        opened
          .filter((source) => source.readyState !== Native.CLOSED)
          .map((source) => new URL(source.url).pathname),
    })
  })
  for (const path of [
    "/dashboard",
    "/live",
    `/nodes/${MOCK_NODE.id}`,
    `/projects/${MOCK_PROJECT.id}/services/${MOCK_SERVICE.id}`,
  ]) {
    const stream = page.waitForRequest("**/api/v1/events/nodes")
    await page.goto(path)
    await stream
    // Which of the two opens first is up to the timing.
    await expect
      .poll(() =>
        page.evaluate(() =>
          (window as unknown as { openStreams: () => string[] })
            .openStreams()
            .sort()
        )
      )
      .toEqual([
        // #414: only the live page reads the access log too.
        ...(path === "/live" ? ["/api/v1/events/access-logs"] : []),
        "/api/v1/events/nodes",
      ])
  }
})

// #246: a service without a memory limit was measured against one of 1024 MB, or said "0 MB".
test("a service without a memory limit states none", async ({ page }) => {
  await mockApi(page)
  const open = {
    ...MOCK_SERVICE,
    limits: { cpuCores: 0, memoryMb: 0, swapMb: 0 },
  }
  await answerOn(page, "GET", "**/api/v1/services", [open])
  await answerOn(page, "GET", `**/api/v1/services/${MOCK_SERVICE.id}`, open)
  await answerOn(
    page,
    "GET",
    "**/api/v1/services/*/metrics?*",
    [0, 1].map((minute) => ({
      timestamp: new Date(Date.now() - minute * 60_000).toISOString(),
      cpu: 1,
      memory: 300,
      memoryPercent: 0,
      networkRx: 0,
      networkTx: 0,
    }))
  )
  await page.goto(`/projects/${MOCK_PROJECT.id}/services/${MOCK_SERVICE.id}`)
  const metrics = page.getByRole("region", {
    name: "Resource Utilization Trend",
  })
  await expect(metrics.getByText("300 MB", { exact: true })).toBeVisible()
  // The scale ends at what was used, not at a limit nobody set.
  await expect(metrics.locator("svg").nth(1)).toContainText("300")
  await expect(metrics).not.toContainText("1024")

  await page.getByRole("button", { name: "Service Settings" }).click()
  await page.getByRole("button", { name: /CPU & Memory/ }).click()
  await expect(page.getByText("No limit", { exact: true })).toHaveCount(2)
  await expect(page.getByText(/Limit: 0/)).toHaveCount(0)
})

test("everything on a node card stays inside it", async ({ page }) => {
  await mockApi(page)
  const nodes = ["a", "b", "c", "d"].map((id) => ({
    ...MOCK_NODE,
    id,
    name: `worker-${id}`,
    role: "worker",
    ipAddress: "203.113.110.210",
    agentVersion: "nightly+054bd85",
    agentBuild: "behind",
  }))
  await answerOn(page, "GET", "**/api/v1/nodes", nodes)
  await page.route("**/api/v1/events/nodes", (route) =>
    route.fulfill({
      contentType: "text/event-stream",
      body: `event: snapshot\ndata: ${JSON.stringify(nodes)}\n\n`,
    })
  )
  await page.goto("/nodes")
  const badge = page.getByRole("button", { name: "behind master, update" })
  await expect(badge).toHaveCount(4)
  for (const width of [320, 375, 768, 1024, 1280, 1536]) {
    await page.setViewportSize({ width, height: 900 })
    const spill = await badge.evaluateAll((badges) =>
      badges.map((element) => {
        const card = element.closest("[data-slot=node-card]")!
        const right = Math.max(
          ...[...card.querySelectorAll("*")].map(
            (child) => child.getBoundingClientRect().right
          )
        )
        return Math.round(right - card.getBoundingClientRect().right)
      })
    )
    expect(Math.max(...spill), `at ${width} px`).toBeLessThanOrEqual(0)
  }
})
