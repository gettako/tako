import { expect, test, type Page } from "@playwright/test"

import {
  MOCK_NODE,
  MOCK_PROJECT,
  MOCK_SERVICE,
  mockApi,
} from "./fixtures/mock-api"

const SQL = {
  path: "/posts/edit",
  reason: "rules",
  rules: [{ name: "native_rule:942100", variables: ["ARGS.content"] }],
  requests: 12,
  addresses: 4,
  at: "2027-01-02T10:00:00Z",
  method: "POST",
}
const ENV = {
  path: "/.env",
  reason: "rules",
  rules: [
    {
      name: "crowdsecurity/vpatch-env-access",
      variables: ["REQUEST_FILENAME"],
    },
  ],
  requests: 120,
  addresses: 1,
  at: "2027-01-02T10:00:00Z",
  method: "GET",
}

const openTab = (page: Page) =>
  page.goto(`/projects/${MOCK_PROJECT.id}/services/${MOCK_SERVICE.id}?tab=fugu`)

async function mock(page: Page, mode: string) {
  await mockApi(page, { authenticated: true })
  const state = {
    settings: {
      mode,
      profile: "standard",
      failClosed: false,
      ban: "",
      exclusions: [] as { path: string; rule: string; field?: string }[],
    },
  }
  const node = {
    nodeId: MOCK_NODE.id,
    installed: true,
    applying: false,
    error: "",
    usage: {},
    rules: {},
  }
  await page.route("**/api/v1/services/*/fugu", (route) => {
    if (route.request().method() === "PUT") {
      state.settings = route.request().postDataJSON()
    }
    return route.fulfill({ json: { ...state.settings, node, bans: [] } })
  })
  await page.route("**/api/v1/fugu/events*", (route) =>
    route.fulfill({ json: [] })
  )
  return state
}

// #526
test("Preview Block lists what Block would refuse, skips a rule and switches", async ({
  page,
}) => {
  const state = await mock(page, "monitor")
  await page.route("**/api/v1/services/*/fugu/impact", (route) => {
    const paths = state.settings.exclusions.length ? [ENV] : [SQL, ENV]
    return route.fulfill({
      json: {
        of: "block",
        since: "2026-12-26T10:00:00Z",
        requests: paths.length === 2 ? 132 : 120,
        addresses: paths.length === 2 ? 5 : 1,
        pathCount: paths.length,
        paths,
      },
    })
  })
  await openTab(page)

  await page.getByRole("button", { name: "Preview Block" }).click()
  const dialog = page.getByRole("dialog", { name: "Block Preview" })
  await expect(
    dialog.getByText("Block would have refused 132 requests from 5 addresses")
  ).toBeVisible()
  await dialog
    .getByRole("button", { name: "Not an Attack: /posts/edit" })
    .click()
  await page
    .getByRole("dialog", { name: "Skip a Rule" })
    .getByRole("button", { name: "Skip Rule" })
    .click()
  await expect(dialog.getByText("120 requests from 1 address")).toBeVisible()
  await expect(dialog.getByText("/posts/edit")).toHaveCount(0)

  await dialog.getByRole("button", { name: "Use Block" }).click()
  await expect(dialog).toBeHidden()
  expect(state.settings).toMatchObject({
    mode: "block",
    exclusions: [
      {
        path: "/posts/edit",
        rule: "native_rule:942100",
        field: "ARGS.content",
      },
    ],
  })
  await expect(
    page.getByRole("button", { name: "Preview Strict" })
  ).toBeVisible()
})

test("Strict can be tried before it blocks", async ({ page }) => {
  const state = await mock(page, "block")
  const empty = {
    of: "strict",
    requests: 0,
    addresses: 0,
    pathCount: 0,
    paths: [],
  }
  let impact: object = empty
  await page.route("**/api/v1/services/*/fugu/impact", (route) =>
    route.fulfill({ json: impact })
  )
  await page.route("**/api/v1/services/*/fugu/strict-trial", (route) => {
    const since = "2026-12-26T10:00:00Z"
    impact =
      route.request().method() === "POST"
        ? { ...empty, since, until: "2027-01-02T10:00:00Z" }
        : {
            ...empty,
            since,
            requests: 1,
            addresses: 1,
            pathCount: 1,
            paths: [{ ...SQL, reason: "too_large", rules: [] }],
          }
    return route.fulfill({ json: impact })
  })
  await openTab(page)

  await page.getByRole("button", { name: "Preview Strict" }).click()
  const dialog = page.getByRole("dialog", { name: "Strict Preview" })
  // It would be a guess before anything was tried.
  await expect(dialog.getByRole("button", { name: "Use Strict" })).toHaveCount(
    0
  )
  await dialog.getByRole("button", { name: "Try Strict" }).click()
  await expect(
    dialog.getByText("Strict would have refused nothing since")
  ).toBeVisible()
  await dialog.getByRole("button", { name: "Stop Trial" }).click()
  await expect(dialog.getByText("The trial is over.")).toBeVisible()
  await expect(dialog.getByText("Text too long for Strict")).toBeVisible()
  await expect(
    dialog.getByRole("button", { name: /Not an Attack/ })
  ).toHaveCount(0)
  await dialog.getByRole("button", { name: "Use Strict" }).click()
  await expect(dialog).toBeHidden()
  expect(state.settings).toMatchObject({ mode: "block", profile: "strict" })
  await expect(page.getByRole("button", { name: /^Preview/ })).toHaveCount(0)
})
