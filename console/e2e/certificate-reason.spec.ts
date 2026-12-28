import { expect, test } from "@playwright/test"

import { MOCK_PROJECT, MOCK_SERVICE, mockApi } from "./fixtures/mock-api"

// #543
test("a missing certificate says why, and a late one restarts Traefik only when confirmed", async ({
  page,
}) => {
  await mockApi(page, { authenticated: true })
  const domain = (name: string, certificate: object) => ({
    id: name,
    domain: name,
    ssl: true,
    primary: false,
    port: 80,
    path: "/",
    internalPath: "/",
    ingress: "active",
    certificate: { daysLeft: 0, checkedAt: "", ...certificate },
  })
  const domainDetails = [
    domain("new.example.com", {
      status: "default",
      reason: "The domain has no DNS record that points to this node",
      details: "acme: error: 400 :: NXDOMAIN looking up A",
    }),
    domain("late.example.com", { status: "renewal_late", daysLeft: 20 }),
    domain("fine.example.com", { status: "valid", daysLeft: 80 }),
  ]
  await page.route("**/api/v1/services", (route) =>
    route.fulfill({ json: [{ ...MOCK_SERVICE, domainDetails }] })
  )
  await page.route(`**/api/v1/services/${MOCK_SERVICE.id}`, (route) =>
    route.fulfill({ json: { ...MOCK_SERVICE, domainDetails } })
  )
  const sent: unknown[] = []
  await page.route(
    "**/api/v1/services/*/domains/*/certificate",
    async (route) => {
      sent.push([
        route.request().url().split("/").at(-2),
        route.request().postDataJSON(),
      ])
      await route.fulfill({ status: 202, json: { success: true } })
    }
  )
  await page.goto(`/projects/${MOCK_PROJECT.id}/services/${MOCK_SERVICE.id}`)

  await expect(page.getByText("has no DNS record that points")).toBeVisible()
  const said = page.getByText("NXDOMAIN looking up A")
  await expect(said).toBeHidden()
  await page.getByText("What Traefik said").click()
  await expect(said).toBeVisible()

  const retry = (name: string) =>
    page.getByRole("button", {
      name: `Try again to get a certificate for ${name}`,
    })
  await expect(retry("fine.example.com")).toHaveCount(0)
  await retry("new.example.com").click()
  await expect(page.getByText("Asked for the certificate again")).toBeVisible()
  await expect(retry("new.example.com")).toBeDisabled()

  await retry("late.example.com").click()
  const dialog = page.getByRole("dialog")
  await expect(dialog).toContainText("offline for a few seconds")
  await dialog.getByRole("button", { name: "Cancel" }).click()
  await retry("late.example.com").click()
  await dialog.getByRole("button", { name: "Restart Traefik" }).click()
  await expect
    .poll(() => sent)
    .toEqual([
      ["new.example.com", { restartTraefik: false }],
      ["late.example.com", { restartTraefik: true }],
    ])
})
