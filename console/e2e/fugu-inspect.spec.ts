import { expect, test } from "@playwright/test"

import { mockApi } from "./fixtures/mock-api"

test("a caught request can be inspected", async ({ page }) => {
  await mockApi(page, { authenticated: true })
  await page.route("**/api/v1/fugu", (route) =>
    route.fulfill({ json: { inUse: true } })
  )
  await page.route("**/api/v1/fugu/pro", (route) =>
    route.fulfill({
      json: {
        available: false,
        installed: false,
        applying: false,
        error: "",
        installationId: "",
      },
    })
  )
  const searches: string[] = []
  await page.route("**/api/v1/fugu/events*", (route) => {
    searches.push(
      new URL(route.request().url()).searchParams.get("search") ?? ""
    )
    return route.fulfill({
      json: [
        {
          seq: 1,
          id: "01TEST",
          serviceId: "s",
          serviceName: "Shop",
          projectId: "p",
          at: new Date().toISOString(),
          action: "blocked",
          clientIp: "192.0.2.7",
          method: "GET",
          host: "shop.example.com",
          path: "/login",
          query: "id=1%27%20OR%201=1&token=***",
          userAgent: "sqlmap/1.9",
          rules: [
            { name: "native_rule:942100", variables: ["ARGS.id"] },
            { name: "native_rule:942190", variables: ["ARGS.id"] },
            { name: "native_rule:932100", variables: ["ARGS.id"] },
          ],
        },
      ],
    })
  })
  await page.goto("/fugu")
  await expect(
    page.getByRole("heading", { name: "Fugu WAF", exact: true })
  ).toBeVisible()
  for (const cell of [
    "Blocked",
    "SQL injection +1 more",
    "GET /login?id=1%27%20OR%201=1&token=***",
    "192.0.2.7",
    "Shop",
  ]) {
    await expect(
      page.getByRole("cell", { name: cell, exact: true })
    ).toBeVisible()
  }
  // The number of the rule and the full address are one step away.
  await expect(page.getByText("native_rule:942100")).toHaveCount(0)
  await page.getByRole("button", { name: "Inspect" }).click()

  const dialog = page.getByRole("dialog")
  for (const text of [
    "shop.example.com/login?id=1' OR 1=1&token=***",
    "native_rule:942100, ARGS.id",
    "Running commands",
    "sqlmap/1.9",
    "01TEST",
  ]) {
    await expect(dialog.getByText(text, { exact: true })).toBeVisible()
  }
  await dialog.getByRole("button", { name: "Show all from" }).click()
  await expect(dialog).toBeHidden()
  await expect.poll(() => searches.at(-1)).toBe("192.0.2.7")
})
