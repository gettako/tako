import { expect, test } from "@playwright/test"

import {
  MOCK_NODE,
  MOCK_PROJECT,
  MOCK_SERVICE,
  mockApi,
} from "./fixtures/mock-api"

const fugu = (health: string, error = "") => ({
  installed: true,
  applying: false,
  queued: false,
  removing: false,
  error,
  health,
  healthSince: new Date(Date.now() - 12 * 60_000).toISOString(),
  usage: {},
  rules: {},
})

test("the Fugu tab of a node says what is wrong and since when", async ({
  page,
}) => {
  await mockApi(page, { authenticated: true })
  let state = fugu("engine_down", "Fugu cannot reach CrowdSec.")
  await page.route("**/api/v1/nodes", (route) =>
    route.fulfill({ json: [MOCK_NODE] })
  )
  await page.route(`**/api/v1/nodes/${MOCK_NODE.id}`, (route) =>
    route.fulfill({ json: MOCK_NODE })
  )
  await page.route(`**/api/v1/nodes/${MOCK_NODE.id}/fugu`, (route) =>
    route.fulfill({ json: state })
  )
  await page.goto(`/nodes/${MOCK_NODE.id}?tab=fugu`)
  await expect(page.getByText("CrowdSec down for 12m")).toBeVisible()
  await expect(page.getByText("Running", { exact: true })).toHaveCount(0)

  state = fugu("degraded")
  await page.reload()
  await expect(page.getByText("Degraded for 12m")).toBeVisible()
  await expect(
    page.getByText("CrowdSec was down and answers again.")
  ).toBeVisible()
})

test("a service says that its requests pass unchecked", async ({ page }) => {
  await mockApi(page, { authenticated: true })
  await page.route("**/api/v1/services/*/fugu", (route) =>
    route.fulfill({
      json: {
        mode: "block",
        profile: "standard",
        failClosed: false,
        ban: "",
        allow: [],
        exclusions: [],
        blockPaths: [],
        blockAgents: [],
        bans: [],
        node: fugu("engine_down", "Fugu cannot reach CrowdSec."),
      },
    })
  )
  await page.goto(`/projects/${MOCK_PROJECT.id}/services/${MOCK_SERVICE.id}`)
  await expect(
    page.getByText("CrowdSec down for 12m. Requests are not checked.")
  ).toBeVisible()
  await expect(page.getByRole("link", { name: /^Open Fugu on/ })).toBeVisible()
})

test("the service overview and Rules picker explain Fugu coverage", async ({
  page,
}) => {
  await mockApi(page, { authenticated: true })
  await page.route("**/api/v1/services/*/fugu", (route) =>
    route.fulfill({
      json: {
        mode: "block",
        profile: "standard",
        failClosed: false,
        ban: "",
        allow: [],
        exclusions: [],
        blockPaths: [],
        blockAgents: [],
        bans: [],
        node: fugu("running"),
      },
    })
  )
  await page.route("**/api/v1/fugu/events*", (route) =>
    route.fulfill({ json: [] })
  )
  await page.goto(`/projects/${MOCK_PROJECT.id}/services/${MOCK_SERVICE.id}`)
  const coverage = page.getByText(
    /SQL injection and cross-site scripting can still pass/
  )
  await expect(coverage).toBeVisible()
  await page.getByRole("link", { name: "Fugu Standard" }).click()
  await expect(coverage).toBeVisible()
  await page.getByRole("button", { name: "Strict", exact: true }).click()
  await expect(
    page.getByText(/uses more CPU and can block legitimate requests/)
  ).toBeVisible()
})
