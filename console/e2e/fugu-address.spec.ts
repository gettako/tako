import { expect, test, type Page } from "@playwright/test"

import { mockApi } from "./fixtures/mock-api"

const ADDRESS = "203.0.113.7"

async function openFugu(page: Page, ctiKey: boolean) {
  await mockApi(page, { authenticated: true })
  const asked: string[] = []
  const saved: string[] = []
  let hasKey = ctiKey
  await page.route("**/api/v1/fugu", (route) =>
    route.fulfill({ json: { inUse: true, eventDays: 14, ctiKey: hasKey } })
  )
  await page.route("**/api/v1/settings/crowdsec_cti_api_key", (route) => {
    const { value } = route.request().postDataJSON()
    saved.push(value)
    hasKey = value !== ""
    return route.fulfill({ json: {} })
  })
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
  for (const list of ["hours", "countries"]) {
    await page.route(`**/api/v1/fugu/${list}*`, (route) =>
      route.fulfill({ json: [] })
    )
  }
  await page.route("**/api/v1/fugu/events*", (route) =>
    route.fulfill({
      json: [
        {
          seq: 1,
          id: "01TEST",
          serviceId: "s",
          serviceName: "Shop",
          projectId: "p",
          at: new Date().toISOString(),
          action: "blocked",
          clientIp: ADDRESS,
          method: "GET",
          host: "shop.example.com",
          path: "/.env",
          rules: [],
        },
      ],
    })
  )
  await page.route("**/api/v1/fugu/address", (route) =>
    route.fulfill({
      json: {
        events: 41,
        services: [
          { id: "s", name: "Shop", projectId: "p", events: 40 },
          { id: "b", name: "Blog", projectId: "p", events: 1 },
        ],
        firstSeen: "2026-12-20T08:00:00Z",
        lastSeen: "2026-12-30T08:00:00Z",
        public: true,
        country: "ID",
        asn: 64500,
        asOwner: "Example Hosting",
      },
    })
  )
  await page.route("**/api/v1/fugu/address/reputation", (route) => {
    asked.push(route.request().postDataJSON().address)
    return route.fulfill({
      json: {
        reputation: "malicious",
        behaviors: ["HTTP Scan", "SSH Bruteforce"],
        tags: ["VPN"],
        lastSeen: "2026-12-30T00:00:00",
      },
    })
  })
  await page.goto("/fugu")
  return { asked, saved }
}

// #583
test("an address says who it is, in the list and in Inspect", async ({
  page,
}) => {
  const { asked } = await openFugu(page, true)
  const address = page.getByRole("button", { name: ADDRESS, exact: true })
  const panel = page.getByRole("dialog", { name: ADDRESS }).last()
  await expect(address).toBeVisible()
  expect(asked).toEqual([])

  const check = async () => {
    for (const text of [
      "Indonesia",
      "AS64500 Example Hosting",
      "41",
      "Blog",
      "malicious",
      "HTTP Scan, SSH Bruteforce",
      "VPN",
    ]) {
      await expect(panel.getByText(text, { exact: true })).toBeVisible()
    }
    await expect(
      panel.getByRole("link", { name: "AbuseIPDB" })
    ).toHaveAttribute("href", `https://www.abuseipdb.com/check/${ADDRESS}`)
  }
  await address.click()
  await check()
  await panel.getByRole("button", { name: "Close" }).first().click()

  await page.getByRole("button", { name: "Inspect" }).click()
  await page
    .getByRole("dialog")
    .getByRole("button", { name: ADDRESS, exact: true })
    .click()
  await check()
  // One lookup for both.
  expect(asked).toEqual([ADDRESS])
})

test("without a CTI key CrowdSec is not asked", async ({ page }) => {
  const { asked, saved } = await openFugu(page, false)
  await page.getByRole("button", { name: ADDRESS, exact: true }).click()
  const panel = page.getByRole("dialog")
  await expect(panel.getByText("Example Hosting")).toBeVisible()
  await expect(panel.getByText("At CrowdSec")).toHaveCount(0)
  await panel.getByRole("button", { name: "Close" }).first().click()
  expect(asked).toEqual([])

  await page.getByRole("button", { name: "Settings", exact: true }).click()
  const key = page.getByLabel("CrowdSec CTI key")
  await key.fill("a-test-key")
  await page.getByRole("button", { name: "Save", exact: true }).click()
  await expect(key).toHaveValue("")
  await page.getByRole("button", { name: "Remove", exact: true }).click()
  await page.getByRole("button", { name: "Remove Key" }).click()
  await expect(page.getByRole("button", { name: "Remove" })).toHaveCount(0)
  expect(saved).toEqual(["a-test-key", ""])
})
