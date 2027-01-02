import { expect, test } from "@playwright/test"

import {
  MOCK_NODE,
  MOCK_PROJECT,
  MOCK_SERVICE,
  mockApi,
} from "./fixtures/mock-api"

// #722
test("Test Protection says what each sample did, and offers Strict", async ({
  page,
}) => {
  await mockApi(page, { authenticated: true })
  let settings: Record<string, unknown> = {
    mode: "block",
    profile: "standard",
    failClosed: false,
    ban: "",
    exclusions: [],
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
      settings = route.request().postDataJSON()
    }
    return route.fulfill({ json: { ...settings, node, bans: [] } })
  })
  await page.route("**/api/v1/fugu/events*", (route) =>
    route.fulfill({ json: [] })
  )
  let tests = 0
  await page.route("**/api/v1/services/*/fugu/test", (route) => {
    tests++
    if (tests === 2) {
      return route.fulfill({
        status: 409,
        json: { error: "wait 20 seconds before the next test" },
      })
    }
    return route.fulfill({
      json: {
        domain: "shop.example.com",
        mode: settings.mode,
        profile: settings.profile,
        samples: [
          { name: "known_hole", result: "blocked" },
          { name: "sql_injection", result: "expected" },
          { name: "cross_site_scripting", result: "expected" },
        ],
      },
    })
  })
  await page.goto(
    `/projects/${MOCK_PROJECT.id}/services/${MOCK_SERVICE.id}?tab=fugu&section=settings`
  )

  const panel = page.getByRole("region", { name: "Protection Test" })
  const button = panel.getByRole("button", { name: "Test Protection" })
  await button.click()
  await expect(
    panel.getByText("Fugu blocks attacks on shop.example.com.")
  ).toBeVisible()
  await expect(panel.getByText("Blocked", { exact: true })).toHaveCount(1)
  await expect(panel.getByText("Let in, as expected")).toHaveCount(2)

  await button.click()
  await expect(panel.getByRole("alert")).toContainText("wait 20 seconds")

  await button.click()
  await panel.getByRole("button", { name: "Use Strict" }).click()
  await page
    .getByRole("alertdialog")
    .or(page.getByRole("dialog"))
    .getByRole("button", { name: "Use Strict" })
    .click()
  // The result was about Standard.
  await expect(panel.getByRole("listitem")).toHaveCount(0)
  expect(settings).toMatchObject({ mode: "block", profile: "strict" })
})
