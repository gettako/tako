import { expect, test } from "@playwright/test"

import { mockApi } from "./fixtures/mock-api"

test("the bell lists what is wrong now and leads there", async ({ page }) => {
  await mockApi(page, { authenticated: true })
  await page.addInitScript(() => {
    class FakeEventSource extends EventTarget {
      static CLOSED = 2
      readyState = 1
      constructor(url: string) {
        super()
        if (url.includes("/events/nodes")) {
          Object.assign(window, { stream: this })
        }
      }
      close() {}
    }
    Object.assign(window, { EventSource: FakeEventSource })
  })
  const since = new Date(Date.now() - 7_200_000).toISOString()
  let firing: object[] = [
    { rule: "node_offline", name: "alpha", since, nodeId: "n1" },
    {
      rule: "certificate",
      name: "shop.example.com",
      serviceId: "s1",
      projectId: "p1",
    },
    { rule: "backup_overdue", name: "Cluster snapshot", since },
  ]
  await page.route("**/api/v1/alerts", (route) =>
    route.fulfill({ json: { firing, rules: [], deliveryFailures: [] } })
  )

  await page.goto("/projects")
  await page.getByRole("button", { name: "Alerts: 3 firing" }).click()
  await expect(
    page.getByRole("menuitem", { name: /Node is offline.*alpha.*2h ago/ })
  ).toHaveAttribute("href", "/nodes/n1")
  await expect(
    page.getByRole("menuitem", { name: /Certificate.*shop\.example\.com/ })
  ).toHaveAttribute(
    "href",
    "/projects/p1/services/s1?tab=settings&section=domains"
  )

  // The keyboard opens a row.
  await page.keyboard.press("End")
  await page.keyboard.press("Enter")
  await expect(page).toHaveURL(/\/settings\?tab=backups/)
  await expect(page.getByRole("menu")).toHaveCount(0)

  // It is over: the count goes away without a reload.
  firing = []
  await page.evaluate(() => {
    const { stream } = window as unknown as { stream: EventTarget }
    stream.dispatchEvent(new MessageEvent("alerts", { data: "{}" }))
  })
  await page.getByRole("button", { name: "Alerts", exact: true }).click()
  await expect(page.getByText("Nothing is wrong.")).toBeVisible()
})
