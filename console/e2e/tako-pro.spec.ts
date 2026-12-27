import { expect, test, type Page } from "@playwright/test"

import { MOCK_USER, mockApi } from "./fixtures/mock-api"

const STATUS = {
  phase: "none",
  pro: false,
  nodesInUse: 1,
  reportName: "",
  weeklyOff: false,
  listOff: false,
}

/** A master whose Tako Pro accepts the licence "good". */
async function mockPro(page: Page, { available = true, role = "admin" } = {}) {
  await mockApi(page, { authenticated: true })
  await page.route("**/api/v1/auth/me", (route) =>
    route.fulfill({
      json: { authenticated: true, user: { ...MOCK_USER, role } },
    })
  )
  const calls: string[] = []
  let installed = false
  let licensed = false
  let asked = 0
  const status = () =>
    licensed
      ? {
          ...STATUS,
          phase: "active",
          pro: true,
          licenseId: "l1",
          plan: "pro",
          maxNodes: 3,
          expiresAt: "2099-01-15",
        }
      : STATUS
  await page.route("**/api/v1/fugu/pro*", (route) => {
    const request = route.request()
    if (request.method() !== "GET") {
      calls.push(`${request.method()} ${new URL(request.url()).search}`)
      installed = request.method() === "POST"
      asked = 0
    }
    // The first answer after the start has no report yet, as with a real download.
    const applying = installed && asked++ < 1
    return route.fulfill({
      json: {
        available,
        installed,
        applying,
        error: "",
        installationId: "0123456789abcdef0123456789abcdef",
        ...(installed && !applying && { status: status() }),
      },
    })
  })
  await page.route("**/api/v1/fugu/pro/api/licence", (route) => {
    const { text } = route.request().postDataJSON()
    calls.push(`PUT ${text}`)
    if (text !== "good") {
      return route.fulfill({
        status: 400,
        json: { error: "This licence cannot be used: it is cut short" },
      })
    }
    licensed = true
    return route.fulfill({ json: status() })
  })
  await page.goto("/settings#tako-pro")
  await expect(page.getByRole("heading", { name: "Tako Pro" })).toBeVisible()
  return calls
}

test("a licence installs Tako Pro and is then checked", async ({ page }) => {
  const calls = await mockPro(page)
  await expect(page.getByText("0123456789abcdef0123456789abcdef")).toBeVisible()
  await page.getByLabel("Paste your licence").fill(" good\n")
  await page.getByRole("button", { name: "Activate" }).click()

  await expect(page.getByText("Pro, until 15 January 2099")).toBeVisible()
  await expect(page.getByText("1 of 3 nodes in use")).toBeVisible()
  await expect(page.getByLabel("Paste a new licence")).toHaveValue("")
  await expect(page.getByLabel("Your name on reports")).toBeVisible()
  expect(calls).toEqual(["POST ", "PUT good"])
})

test("a refused licence leaves nothing installed", async ({ page }) => {
  const calls = await mockPro(page)
  await page.getByLabel("Paste your licence").fill("bad")
  await page.getByRole("button", { name: "Activate" }).click()

  await expect(page.getByText("it is cut short")).toBeVisible()
  await expect(page.getByLabel("Paste your licence")).toHaveValue("bad")
  await expect(
    page.getByRole("button", { name: "Uninstall Tako Pro" })
  ).toHaveCount(0)
  // What an earlier installation stored must survive.
  expect(calls).toEqual(["POST ", "PUT bad", "DELETE ?purge=false"])
})

test("a refused licence keeps a Tako Pro that was there", async ({ page }) => {
  const calls = await mockPro(page)
  await page.getByLabel("Paste your licence").fill("good")
  await page.getByRole("button", { name: "Activate" }).click()
  await page.getByLabel("Paste a new licence").fill("bad")
  await page.getByRole("button", { name: "Replace licence" }).click()

  await expect(page.getByText("it is cut short")).toBeVisible()
  await expect(page.getByText("Pro, until 15 January 2099")).toBeVisible()
  expect(calls).toEqual(["POST ", "PUT good", "PUT bad"])
})

for (const { name, options, planned } of [
  { name: "for a member", options: { role: "member" }, planned: 0 },
  {
    name: "for a member without an image",
    options: { available: false, role: "member" },
    planned: 1,
  },
]) {
  test(`there is no form ${name}`, async ({ page }) => {
    await mockPro(page, options)
    await expect(
      page.getByRole("button", { name: "Get a licence" })
    ).toHaveCount(0)
    await expect(page.getByText("cannot be bought yet")).toHaveCount(planned)
    await expect(page.getByRole("textbox")).toHaveCount(0)
  })
}

test("without an image the form says why it cannot activate", async ({
  page,
}) => {
  const calls = await mockPro(page, { available: false })
  await expect(page.getByText("0123456789abcdef0123456789abcdef")).toBeVisible()
  await page.getByLabel("Paste your licence").fill("good")
  await expect(page.getByText("cannot activate a licence yet")).toBeVisible()
  await expect(page.getByRole("button", { name: "Activate" })).toBeDisabled()
  expect(calls).toEqual([])
})

test("an admin can ask for a trial while there is nothing to buy", async ({
  page,
}) => {
  const calls = await mockPro(page, { available: false })
  await page.getByRole("button", { name: "Get a licence" }).click()

  const dialog = page.getByRole("dialog")
  await expect(dialog.getByText("not available to everyone yet")).toBeVisible()
  await expect(dialog.getByText("license@octopy.dev")).toBeVisible()
  await expect(
    dialog.getByRole("link", { name: "Request a trial by email" })
  ).toHaveAttribute(
    "href",
    /^mailto:license@octopy\.dev\?subject=Tako%20Pro%20trial%20request&body=.*0123456789abcdef0123456789abcdef/
  )
  expect(calls).toEqual([])
})
