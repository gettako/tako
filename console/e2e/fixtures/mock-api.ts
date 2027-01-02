import { readFileSync } from "node:fs"
import { expect, type Page } from "@playwright/test"

/**
 * All console e2e tests run against a mocked REST/SSE API, not a live
 * Tako server (the real backend lives behind an Incus VM with a spoofed
 * public IP and isn't reachable from CI or most dev machines). Every
 * `/api/v1/*` call the browser makes is intercepted here and answered
 * with deterministic fixtures, so these tests exercise the console's own
 * logic (routing, forms, rendering, SSE handling) independent of Tako Core.
 */

export const MOCK_USER = {
  id: "user-1",
  name: "Supian Operator",
  email: "operator@gettako.dev",
  role: "owner",
  twoFactorEnabled: false,
  createdAt: "2026-01-01T00:00:00Z",
}

export const MOCK_NODE = {
  id: "node-1",
  name: "tako-master",
  ipAddress: "10.201.52.10",
  publicIp: "203.0.113.10",
  role: "leader",
  status: "online",
  cpuTotalCores: 8,
  memoryTotalMb: 16384,
  diskTotalGb: 200,
  usage: {
    cpuPercent: 12,
    memoryUsedMb: 4096,
    memoryLimitMb: 16384,
  },
  servicesCount: 1,
  agentConnected: true,
  agentVersion: "1.0.0",
  dockerVersion: "26.0.0",
  os: "Ubuntu 24.04",
  kernelVersion: "6.8.0",
  uptime: "3d 4h",
  lastHeartbeat: new Date().toISOString(),
}

export const MOCK_PROJECT = {
  id: "project-1",
  name: "Storefront",
  slug: "storefront",
  description: "Main storefront project",
  environment: "production",
  status: "active",
  tags: ["web"],
  createdAt: "2026-01-01T00:00:00Z",
  updatedAt: "2026-01-01T00:00:00Z",
  servicesCount: 1,
  healthyServicesCount: 1,
}

export const MOCK_SERVICE = {
  id: "service-1",
  projectId: "project-1",
  nodeId: "node-1",
  nodeName: "tako-master",
  name: "storefront-api",
  slug: "storefront-api",
  type: "docker",
  status: "running",
  repository: "git@github.com:gettako/storefront.git",
  branch: "main",
  commitHash: "abc1234",
  ports: [3000],
  domains: ["storefront.gettako.dev"],
  publishToHost: false,
  autoRollbackEnabled: true,
  replicas: 1,
  limits: { cpuCores: 1, memoryMb: 512, swapMb: 0 },
  usage: {
    cpuPercent: 4,
    memoryUsedMb: 128,
    memoryLimitMb: 512,
    networkRxKbps: 1,
    networkTxKbps: 1,
  },
  envVars: [],
  maintenanceMode: false,
  createdAt: "2026-01-01T00:00:00Z",
  updatedAt: "2026-01-01T00:00:00Z",
}

export const MOCK_METRICS = {
  cpu: 14.5,
  memory: 4096,
  memoryPercent: 25,
  networkRx: 120,
  networkTx: 85,
  disk: 42,
  diskPercent: 21,
}

// Server tests keep this file in step with the router, so it is the list of routes that exist.
const SERVER_ROUTES: { method: string; pattern: RegExp }[] = []
let specPath = ""
for (const line of readFileSync(
  new URL("../../../docs/openapi.yaml", import.meta.url),
  "utf8"
).split("\n")) {
  const route = line.match(/^ {2}(\/\S*):$/)
  const method = line.match(/^ {4}(get|post|put|patch|delete):$/)
  if (route) specPath = route[1]
  if (method) {
    SERVER_ROUTES.push({
      method: method[1].toUpperCase(),
      pattern: new RegExp(`^${specPath.replace(/\{\w+\}/g, "[^/]+")}/?$`),
    })
  }
}

export function serverHasRoute(method: string, pathname: string) {
  return SERVER_ROUTES.some(
    (route) => route.method === method && route.pattern.test(pathname)
  )
}

interface MockApiOptions {
  authenticated?: boolean
}

/**
 * Registers mock responses for every REST endpoint the console calls on
 * bootstrap plus auth. SSE endpoints resolve with a single snapshot event
 * so the UI settles instead of hanging on a pending connection.
 */
export async function mockApi(
  page: Page,
  { authenticated = true }: MockApiOptions = {}
) {
  // Mutable across requests so a successful /auth/login flips subsequent
  // /auth/me responses, mirroring the real session lifecycle.
  let isAuthenticated = authenticated

  // Checked on every request, so a spec cannot mock a route the server does not have (#313).
  page.on("request", (request) => {
    const { pathname } = new URL(request.url())
    if (!pathname.startsWith("/api/v1/")) return
    const call = `${request.method()} ${pathname}`
    expect
      .soft(
        serverHasRoute(request.method(), pathname),
        `the server has no route ${call}`
      )
      .toBe(true)
  })

  // Playwright runs the most-recently-registered matching route first, so
  // this only fires for requests that neither this file nor the spec mocks.
  await page.route("**/api/v1/**", (route) => {
    const { pathname } = new URL(route.request().url())
    const call = `${route.request().method()} ${pathname}`
    expect.soft(call, "a request that no mock answers").toBe("mocked")
    return route.fulfill({
      status: 404,
      json: { error: `not mocked: ${call}` },
    })
  })

  await page.route("**/api/v1/auth/me", async (route) => {
    if (!isAuthenticated) {
      return route.fulfill({
        status: 401,
        contentType: "application/json",
        body: JSON.stringify({ error: "Unauthorized" }),
      })
    }
    return route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify({ authenticated: true, user: MOCK_USER }),
    })
  })

  await page.route("**/api/v1/auth/login", async (route, request) => {
    const body = request.postDataJSON() as { email?: string; password?: string }
    if (
      body?.email === MOCK_USER.email &&
      body?.password === "correct-horse-battery"
    ) {
      isAuthenticated = true
      return route.fulfill({
        status: 200,
        contentType: "application/json",
        body: JSON.stringify({ token: "mock-token", user: MOCK_USER }),
      })
    }
    return route.fulfill({
      status: 401,
      contentType: "application/json",
      body: JSON.stringify({ error: "Invalid email or password." }),
    })
  })

  await page.route("**/api/v1/services/*/terminal/ticket", (route) =>
    route.fulfill({ status: 201, json: { ticket: "one-time" } })
  )

  await page.route("**/api/v1/settings/mail-server", (route) =>
    route.fulfill({
      json: { host: "", port: 0, user: "", from: "", hasPassword: false },
    })
  )
  await page.route("**/api/v1/settings", (route) =>
    route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify({}),
    })
  )

  await page.route("**/api/v1/nodes", (route) =>
    route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify([MOCK_NODE]),
    })
  )

  await page.route("**/api/v1/projects", (route) =>
    route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify([MOCK_PROJECT]),
    })
  )

  await page.route("**/api/v1/projects/**/services", (route) =>
    route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify([MOCK_SERVICE]),
    })
  )

  await page.route("**/api/v1/services", (route) =>
    route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify([MOCK_SERVICE]),
    })
  )

  await page.route("**/api/v1/backups/snapshots", (route) =>
    route.fulfill({ status: 200, contentType: "application/json", body: "[]" })
  )

  await page.route("**/api/v1/backups/snapshot-encryption", (route) =>
    route.fulfill({ json: { recipient: "" } })
  )

  await page.route("**/api/v1/alerts", (route) =>
    route.fulfill({ json: { firing: [], rules: [], deliveryFailures: [] } })
  )

  await page.route("**/api/v1/backups/status", (route) =>
    route.fulfill({
      json: { snapshot: { state: "none", scheduled: false }, services: [] },
    })
  )

  await page.route("**/api/v1/registries", (route) =>
    route.fulfill({ status: 200, contentType: "application/json", body: "[]" })
  )

  await page.route("**/api/v1/auth/users", (route) =>
    route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify([MOCK_USER]),
    })
  )

  await page.route("**/api/v1/auth/passkeys", (route) =>
    route.fulfill({ status: 200, contentType: "application/json", body: "[]" })
  )

  await page.route("**/api/v1/auth/sessions", (route) =>
    route.fulfill({ status: 200, contentType: "application/json", body: "[]" })
  )

  await page.route("**/api/v1/system/version", (route) =>
    route.fulfill({
      json: {
        currentVersion: "v0.6.0",
        commit: "abc1234",
        channel: "stable",
        buildTime: "2026-01-01T00:00:00Z",
        latestVersion: "v0.6.0",
        updateAvailable: false,
        updateStatus: "up_to_date",
        releaseUrl: "",
        releaseNotes: "",
        checkedAt: "2026-01-01T00:00:00Z",
      },
    })
  )

  const traefikFile = {
    name: "traefik.yml",
    path: "/etc/traefik/traefik.yml",
    size: 9,
    updatedAt: "2026-01-01T00:00:00Z",
    isCustom: false,
    type: "yaml",
  }
  const metrics = [{ timestamp: new Date().toISOString(), ...MOCK_METRICS }]
  for (const [url, json] of [
    ["**/api/v1/audit-logs?*", []],
    ["**/api/v1/metrics?*", metrics],
    [`**/api/v1/projects/${MOCK_PROJECT.id}`, MOCK_PROJECT],
    [`**/api/v1/nodes/${MOCK_NODE.id}`, MOCK_NODE],
    [
      `**/api/v1/nodes/${MOCK_NODE.id}/traefik/version`,
      { current: "v3.1.0", pinned: "v3.8.3" },
    ],
    [`**/api/v1/nodes/${MOCK_NODE.id}/traefik/files`, [traefikFile]],
    [
      `**/api/v1/nodes/${MOCK_NODE.id}/traefik/files/traefik.yml`,
      { ...traefikFile, content: "ping: {}\n" },
    ],
    ["**/api/v1/services/*/metrics?*", metrics],
    ["**/api/v1/services/*/volumes", []],
    ["**/api/v1/services/*/health-history", { changes: [] }],
    ["**/api/v1/services/*/backup", []],
    ["**/api/v1/services/*/backup/history", { backups: [], restores: [] }],
    ["**/api/v1/services/*/deploy-key", { key: null }],
    ["**/api/v1/services/*/rate-limit", { average: 0, burst: 0 }],
    ["**/api/v1/deployments/queue", []],
    ["**/api/v1/traefik/access-log", { enabled: true }],
    [
      "**/api/v1/traefik/cloudflare",
      { enabled: false, outdated: false, applying: false, nodes: [] },
    ],
    ["**/api/v1/fugu", { inUse: false, eventDays: 14, ctiKey: false }],
    [
      "**/api/v1/fugu/pro",
      {
        available: true,
        installed: false,
        applying: false,
        error: "",
        installationId: "",
      },
    ],
    ["**/api/v1/fugu/rules", []],
    ["**/api/v1/fugu/shared-bans", { enabled: false, except: [], bans: [] }],
    ["**/api/v1/fugu/services", []],
    ["**/api/v1/nodes/*/fugu/usage", []],
    [
      "**/api/v1/nodes/*/disk-usage",
      {
        images: 0,
        containers: 0,
        volumes: 0,
        buildCache: 0,
        logs: 0,
        prunable: 0,
      },
    ],
    [
      "**/api/v1/services/*/fugu",
      {
        mode: "off",
        profile: "standard",
        failClosed: false,
        ban: "",
        exclusions: [],
        node: {
          installed: false,
          applying: false,
          queued: false,
          removing: false,
          error: "",
          usage: {},
          rules: {},
        },
        bans: [],
      },
    ],
    ["**/api/v1/system/database", { available: false }],
    ["**/api/v1/system/ota", { run: null }],
    ["**/api/v1/system/channel", { channel: "stable", options: [] }],
    ["**/api/v1/ingress/visitor-country", { available: false, enabled: false }],
  ] as const) {
    await page.route(url, (route) =>
      route.request().method() === "GET"
        ? route.fulfill({ json })
        : route.fallback()
    )
  }

  await page.route("**/api/v1/services/*/domains/dns-check", (route) => {
    if (route.request().method() !== "POST") return route.fallback()
    const { domain } = route.request().postDataJSON()
    return route.fulfill({
      json: {
        status: "resolves_here",
        resolvedIps: [MOCK_NODE.publicIp],
        record: `A ${domain} ${MOCK_NODE.publicIp}`,
      },
    })
  })

  await page.route("**/api/v1/events/access-logs*", (route) =>
    route.fulfill({
      status: 200,
      contentType: "text/event-stream",
      body: "event: snapshot\ndata: []\n\n",
    })
  )
  // The nodes SSE snapshot must carry the same fleet as GET /nodes, since the
  // context replaces its node list wholesale on this event, and an empty
  // snapshot racing the REST response would wipe out the mocked node.
  await page.route("**/api/v1/events/nodes", (route) =>
    route.fulfill({
      status: 200,
      contentType: "text/event-stream",
      body: `event: snapshot\ndata: ${JSON.stringify([MOCK_NODE])}\n\n`,
    })
  )
}
