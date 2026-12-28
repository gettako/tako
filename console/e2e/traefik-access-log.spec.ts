import { expect, test } from "@playwright/test"

import { mockApi } from "./fixtures/mock-api"

// #393: the access log of Traefik can be turned off, and the Live page says so.
test("turning the access log off warns of the restart and shows what each node did", async ({
  page,
}) => {
  await mockApi(page, { authenticated: true })
  let sent: unknown
  let enabled = true
  await page.route("**/api/v1/traefik/access-log", (route) => {
    if (route.request().method() !== "PUT") {
      return route.fulfill({ json: { enabled } })
    }
    sent = route.request().postDataJSON()
    enabled = false
    return route.fulfill({
      json: {
        enabled: false,
        nodes: [
          { id: "node-1", name: "master", result: "changed" },
          {
            id: "node-2",
            name: "worker-a",
            result: "offline",
            error: "it gets the change when it connects again",
          },
        ],
      },
    })
  })
  await page.goto("/settings")

  await page.getByRole("button", { name: "Turn off" }).click()
  const dialog = page.getByRole("dialog")
  await expect(dialog).toContainText("unreachable for a few seconds")
  await dialog.getByRole("button", { name: "Turn off and restart" }).click()

  const nodes = page.getByRole("list", { name: "Nodes" })
  await expect(nodes).toContainText("master")
  expect(sent).toEqual({ enabled: false })
  await expect(nodes).toContainText("Restarted")
  await expect(nodes).toContainText(
    "Offline: it gets the change when it connects again"
  )
  await expect(page.getByRole("button", { name: "Turn on" })).toBeVisible()
})

test("the live page says the access log is off and links to the setting", async ({
  page,
}) => {
  await mockApi(page, { authenticated: true })
  await page.route("**/api/v1/traefik/access-log", (route) =>
    route.fulfill({ json: { enabled: false } })
  )
  await page.goto("/live")

  await expect(
    page.getByText(
      "The Traefik access log is off, so this page shows no traffic."
    )
  ).toBeVisible()
  await expect(
    page.getByRole("link", { name: "Turn it on in Settings" })
  ).toHaveAttribute("href", "/settings")
})
