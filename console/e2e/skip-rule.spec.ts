import { expect, test } from "@playwright/test"

import {
  MOCK_NODE,
  MOCK_PROJECT,
  MOCK_SERVICE,
  mockApi,
} from "./fixtures/mock-api"

// #527
test("Not an attack makes the narrowest exception, and says what it skips", async ({
  page,
}) => {
  await mockApi(page, { authenticated: true })
  let settings: Record<string, unknown> = {
    mode: "block",
    profile: "strict",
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
  const saved: unknown[] = []
  await page.route("**/api/v1/services/*/fugu", (route) => {
    if (route.request().method() === "PUT") {
      settings = route.request().postDataJSON()
      saved.push(settings.exclusions)
    }
    return route.fulfill({ json: { ...settings, node, bans: [] } })
  })
  await page.route("**/api/v1/fugu/pro", (route) =>
    route.fulfill({ json: { connected: false } })
  )
  await page.route("**/api/v1/fugu/events*", (route) =>
    route.fulfill({
      json: [
        {
          seq: 1,
          id: "01E",
          serviceId: MOCK_SERVICE.id,
          serviceName: MOCK_SERVICE.name,
          projectId: MOCK_PROJECT.id,
          at: new Date().toISOString(),
          action: "blocked",
          clientIp: "192.0.2.7",
          method: "POST",
          host: "shop.example.com",
          path: "/posts/1",
          rules: [
            { name: "native_rule:941100", variables: ["ARGS.content"] },
            {
              name: "crowdsecurity/vpatch-env-access",
              variables: ["REQUEST_FILENAME"],
            },
          ],
          count: 1,
        },
      ],
    })
  )
  await page.goto(
    `/projects/${MOCK_PROJECT.id}/services/${MOCK_SERVICE.id}?tab=fugu`
  )

  await page.getByRole("button", { name: "Not an Attack" }).click()
  const dialog = page.getByRole("dialog")
  await expect(dialog.getByText("in ARGS.content")).toBeVisible()
  await expect(dialog.getByText("on the whole path")).toBeVisible()
  await page.screenshot({
    path: "/tmp/claude-1000/s/208209856255/scratchpad/skip-light.png",
  })
  await page.setViewportSize({ width: 375, height: 800 })
  await page.emulateMedia({ colorScheme: "dark" })
  await page.screenshot({
    path: "/tmp/claude-1000/s/208209856255/scratchpad/skip-dark.png",
  })
  await dialog.getByRole("checkbox").nth(1).uncheck()
  await dialog.getByRole("button", { name: "Skip Rule" }).click()
  await expect(dialog).toBeHidden()
  await page.getByRole("button", { name: "Rules", exact: true }).click()
  await expect(page.getByText("/posts/1, ARGS.content")).toBeVisible()
  await page.getByRole("button", { name: "Requests", exact: true }).click()

  // The other rule has no field, so nothing narrower than the path is offered.
  await page.getByRole("button", { name: "Not an Attack" }).click()
  await expect(dialog).toContainText("did not see a single field")
  await dialog.getByRole("button", { name: "Skip Rule" }).click()
  await expect(page.getByText("Rule skipped", { exact: true })).toBeVisible()
  const first = {
    path: "/posts/1",
    rule: "native_rule:941100",
    field: "ARGS.content",
  }
  expect(saved).toEqual([
    [first],
    [first, { path: "/posts/1", rule: "crowdsecurity/vpatch-env-access" }],
  ])
})
