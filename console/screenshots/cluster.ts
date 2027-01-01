import { test, type Page } from "@playwright/test"

import { MOCK_USER, mockApi } from "../e2e/fixtures/mock-api"
import {
  ACTIVITY,
  CLUSTER_METRICS,
  DISK_USAGE,
  JAKARTA_METRICS,
  FUGU_EVENTS,
  FUGU_COUNTRIES,
  FUGU_NODE,
  fuguHours,
  NODES,
  PROJECTS,
  SERVICES,
  STOREFRONT,
  STOREFRONT_HEALTH,
  STOREFRONT_METRICS,
  traffic,
} from "./sample-data"

const events = (...parts: [name: string, data: unknown][]) =>
  parts
    .map(([name, data]) => `event: ${name}\ndata: ${JSON.stringify(data)}\n\n`)
    .join("")

/** Answers every request of the console. `more` has the answers of one picture, and wins. */
export async function sampleCluster(
  page: Page,
  more: [url: string, json: unknown][] = []
) {
  await mockApi(page)
  const hour = 3_600_000
  const ago = (ms: number) => new Date(Date.now() - ms).toISOString()
  const storefront = SERVICES.find(({ id }) => id === STOREFRONT)
  const shop = PROJECTS.find(({ id }) => id === "shop")
  const backup = {
    state: "ok",
    scheduled: true,
    lastSuccessAt: ago(5 * hour),
    locations: ["local", "s3"],
  }
  for (const [url, json] of [
    [
      "auth/me",
      {
        authenticated: true,
        user: { ...MOCK_USER, name: "Maya", email: "maya@example.com" },
      },
    ],
    ["nodes", NODES],
    ["projects", PROJECTS],
    ["projects/shop", shop],
    ["services", SERVICES],
    ["projects/**/services", SERVICES.filter((s) => s.projectId === "shop")],
    [`services/${STOREFRONT}`, storefront],
    [`services/${STOREFRONT}/metrics?*`, STOREFRONT_METRICS],
    [`services/${STOREFRONT}/health-history`, STOREFRONT_HEALTH],
    ["nodes/jakarta-1", NODES.find(({ id }) => id === "jakarta-1")],
    [
      "nodes/jakarta-1/traefik/version",
      { current: "v3.8.3", pinned: "v3.8.3" },
    ],
    ["nodes/jakarta-1/traefik/files", []],
    ["nodes/*/disk-usage", DISK_USAGE],
    ["metrics?*", CLUSTER_METRICS],
    ["metrics?nodeId=jakarta-1&*", JAKARTA_METRICS],
    ["audit-logs?*", ACTIVITY],
    [
      "backups/status",
      {
        snapshot: backup,
        services: ["storefront-db", "api-db"].map((id) => ({
          ...backup,
          serviceId: id,
          serviceName: id,
          projectId: "shop",
        })),
      },
    ],
    [
      "system/version",
      {
        currentVersion: NODES[0].agentVersion,
        commit: "7706a53",
        channel: "nightly",
        buildTime: ago(5 * hour),
        latestVersion: NODES[0].agentVersion,
        updateAvailable: false,
        updateStatus: "up_to_date",
        releaseUrl: "",
        releaseNotes: "",
        checkedAt: ago(hour),
      },
    ],
    [
      "ingress/visitor-country",
      {
        available: true,
        enabled: true,
        attribution: "IP geolocation by DB-IP.com (CC BY 4.0)",
      },
    ],
    ["fugu", { inUse: true, eventDays: 14, ctiKey: true }],
    [
      "fugu/pro",
      {
        available: false,
        installed: false,
        applying: false,
        error: "",
        installationId: "",
      },
    ],
    ["fugu/hours*", fuguHours(1)],
    ["nodes/*/fugu", FUGU_NODE],
    ["fugu/countries*", FUGU_COUNTRIES],
    ["fugu/events*", FUGU_EVENTS],
    ...more,
  ] as [string, unknown][]) {
    await page.route(`**/api/v1/${url}`, (route) =>
      route.request().method() === "GET"
        ? route.fulfill({ json })
        : route.fallback()
    )
  }
  await page.route("**/api/v1/events/nodes", (route) =>
    route.fulfill({
      contentType: "text/event-stream",
      body: events(["snapshot", NODES]),
    })
  )
  await page.route("**/api/v1/events/access-logs*", (route) => {
    const { history, fresh } = traffic()
    return route.fulfill({
      contentType: "text/event-stream",
      body: events(["snapshot", history], ["requests", fresh]),
    })
  })
  await page.addInitScript(() => {
    localStorage.setItem("tako_setup_card", "hidden")
    localStorage.setItem("tako_view_mode_nodes", "topology")
  })
}

export interface Shot {
  name: string
  path: string
  more?: [url: string, json: unknown][]
  ready: (page: Page) => Promise<unknown>
}

/** Takes each picture in light and in dark. */
export function shoot(shots: Shot[]) {
  for (const theme of ["light", "dark"] as const) {
    for (const { name, path, more, ready } of shots) {
      test(`${name}, ${theme}`, async ({ page }, { project }) => {
        await page.emulateMedia({ colorScheme: theme })
        await page.addInitScript(
          (value) => localStorage.setItem("theme", value),
          theme
        )
        await sampleCluster(page, more)
        await page.goto(path)
        await ready(page)
        await page.evaluate(() => document.fonts.ready)
        // Cards slide in, and charts measure themselves.
        await page.waitForTimeout(1_000)
        await page.screenshot({
          path: `screenshots/output/${project.name}/${name}-${theme}.png`,
        })
      })
    }
  }
}
