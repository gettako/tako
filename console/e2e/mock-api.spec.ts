import { expect, test } from "@playwright/test"

import { mockApi, serverHasRoute } from "./fixtures/mock-api"

// #313: a call to a route the server does not have used to be answered with success.
test("knows the server's routes", () => {
  expect(serverHasRoute("GET", "/api/v1/services/web/health-history")).toBe(
    true
  )
  expect(serverHasRoute("GET", "/api/v1/nodes/node-1/metrics")).toBe(false)
  expect(serverHasRoute("DELETE", "/api/v1/services")).toBe(false)
})

for (const [name, method, path] of [
  ["a route the server does not have", "GET", "/api/v1/users/invites"],
  ["a real route that no mock answers", "POST", "/api/v1/nodes/node-1/reboot"],
]) {
  test(`calling ${name} fails the test`, async ({ page }) => {
    test.fail()
    await mockApi(page)
    await page.goto("/login")
    await page.evaluate(([url, m]) => fetch(url, { method: m }), [path, method])
  })
}
