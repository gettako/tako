import { expect, test } from "@playwright/test"

import { mockApi } from "./fixtures/mock-api"

test("the setup card leads to the next step and stays hidden once hidden", async ({
  page,
}) => {
  await mockApi(page, { authenticated: true })
  await page.goto("/dashboard")
  const card = page.getByRole("region", {
    name: "3 more steps to finish setup",
  })
  await expect(card).toContainText("5 of 8 done")
  for (const [name, url] of [
    ["Set the console domain", /\/settings#domain$/],
    ["Set domain", /\/settings#domain$/],
    ["Schedule backups", /\/settings#backups$/],
    ["Turn on two-factor sign-in", /\/profile\?tab=security$/],
  ] as const) {
    await card.getByRole("link", { name }).click()
    await expect(page).toHaveURL(url)
    await page.goto("/dashboard")
  }

  await card.getByRole("button", { name: "Hide" }).click()
  await expect(card).toHaveCount(0)
  await page.reload()
  await expect(page.getByRole("region", { name: "Backups" })).toBeVisible()
  await expect(card).toHaveCount(0)
})
