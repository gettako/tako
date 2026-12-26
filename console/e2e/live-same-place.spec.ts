import { expect, test } from "@playwright/test"

import { mockApi, MOCK_NODE } from "./fixtures/mock-api"

test("nodes in the same country can each be pointed at on the map", async ({
  page,
}) => {
  await page.setViewportSize({ width: 1440, height: 900 })
  await mockApi(page, { authenticated: true })
  const nodes = ["SG-1", "SG-2", "SG-3", "ID-1", "ID-2"].map((name, i) => ({
    ...MOCK_NODE,
    id: name,
    name,
    role: i === 0 ? "leader" : "worker",
    locationCountry: name.slice(0, 2),
    locationSource: "auto",
  }))
  await page.route("**/api/v1/nodes", (route) => route.fulfill({ json: nodes }))
  await page.route("**/api/v1/events/nodes", (route) =>
    route.fulfill({
      contentType: "text/event-stream",
      body: `event: snapshot\ndata: ${JSON.stringify(nodes)}\n\n`,
    })
  )
  await page.goto("/live")
  for (const { name } of nodes) {
    await page.getByRole("button", { name: `Node ${name} in` }).click()
    await expect(page.getByRole("heading", { name, exact: true })).toBeVisible()
    await page.keyboard.press("Escape")
  }
})
