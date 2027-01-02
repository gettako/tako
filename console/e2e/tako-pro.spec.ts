import { expect, test, type Page } from "@playwright/test"

import { MOCK_SERVICE, MOCK_USER, mockApi } from "./fixtures/mock-api"

const STATUS = {
  phase: "none",
  pro: false,
  nodesInUse: 1,
  reportName: "",
  weeklyOff: false,
  online: "check-in",
}

const LOGO = Buffer.from(
  "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNkYPhfDwAChwGA60e6kgAAAABJRU5ErkJggg==",
  "base64"
)

/** A master whose Tako Pro accepts the license "good". */
async function mockPro(
  page: Page,
  {
    available = true,
    role = "admin",
    license = false,
    path = "/settings#tako-pro",
    heading = "Tako Pro",
    features = undefined as string[] | undefined,
    brand = {},
    stored = {},
  } = {}
) {
  await mockApi(page, { authenticated: true })
  await page.route("**/api/v1/auth/me", (route) =>
    route.fulfill({
      json: { authenticated: true, user: { ...MOCK_USER, role } },
    })
  )
  const calls: string[] = []
  let installed = license
  let licensed = license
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
          ...(features && { features }),
          ...brand,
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
  await page.route("**/api/v1/fugu/pro/api/license", (route) => {
    const { text } = route.request().postDataJSON()
    calls.push(`PUT ${text}`)
    if (text !== "good") {
      return route.fulfill({
        status: 400,
        json: { error: "This license cannot be used: it is cut short" },
      })
    }
    licensed = true
    return route.fulfill({ json: status() })
  })
  // What Tako Pro has now, which can be newer than what the page shows.
  await page.route("**/api/v1/fugu/pro/api/status", (route) =>
    route.fulfill({ json: { ...status(), ...stored } })
  )
  await page.route("**/api/v1/fugu/pro/api/pages", (route) =>
    route.fulfill({ json: { pages: [], mailError: "" } })
  )
  await page.route("**/api/v1/fugu/pro/api/logo*", (route) =>
    route.fulfill({ contentType: "image/png", body: LOGO })
  )
  await page.goto(path)
  await expect(
    page.getByRole("heading", { name: heading, exact: true })
  ).toBeVisible()
  return calls
}

test("a license installs Tako Pro and is then checked", async ({ page }) => {
  const calls = await mockPro(page)
  await page.getByRole("button", { name: "I Have a License" }).click()
  await expect(page.getByText("0123456789abcdef0123456789abcdef")).toBeVisible()
  await page.getByLabel("Paste your license").fill(" good\n")
  await page.getByRole("button", { name: "Activate" }).click()

  await expect(page.getByText("15 Jan 2099")).toBeVisible()
  await expect(page.getByText("1 of 3")).toBeVisible()
  await expect(page.getByRole("dialog")).toHaveCount(0)
  await expect(page.getByLabel("Your name on reports")).toBeVisible()
  expect(calls).toEqual(["POST ", "PUT good"])
})

test("a refused license leaves nothing installed", async ({ page }) => {
  const calls = await mockPro(page)
  await page.getByRole("button", { name: "I Have a License" }).click()
  await page.getByLabel("Paste your license").fill("bad")
  await page.getByRole("button", { name: "Activate" }).click()

  await expect(page.getByText("it is cut short")).toBeVisible()
  await expect(page.getByLabel("Paste your license")).toHaveValue("bad")
  await expect(
    page.getByRole("button", { name: "Uninstall Tako Pro" })
  ).toHaveCount(0)
  await page.getByRole("button", { name: "Close" }).first().click()
  await expect(page.getByText("it is cut short")).toBeVisible()
  // What an earlier installation stored must survive.
  expect(calls).toEqual(["POST ", "PUT bad", "DELETE ?purge=false"])
})

test("a refused license keeps a Tako Pro that was there", async ({ page }) => {
  const calls = await mockPro(page)
  await page.getByRole("button", { name: "I Have a License" }).click()
  await page.getByLabel("Paste your license").fill("good")
  await page.getByRole("button", { name: "Activate" }).click()
  await page.getByRole("button", { name: "Replace License" }).click()
  const dialog = page.getByRole("dialog")
  await dialog.getByLabel("Paste your license").fill("bad")
  await dialog.getByRole("button", { name: "Replace License" }).click()

  await expect(page.getByText("it is cut short")).toBeVisible()
  await expect(page.getByText("15 Jan 2099")).toBeVisible()
  expect(calls).toEqual(["POST ", "PUT good", "PUT bad"])
})

test("a license is refreshed beside its figures", async ({ page }) => {
  await mockPro(page)
  await page.getByRole("button", { name: "I Have a License" }).click()
  await page.getByLabel("Paste your license").fill("good")
  await page.getByRole("button", { name: "Activate" }).click()
  let checks = 0
  await page.route("**/api/v1/fugu/pro/api/check", (route) =>
    ++checks === 1
      ? route.fulfill({
          status: 502,
          json: { error: "The license server cannot be reached." },
        })
      : route.fulfill({ json: {} })
  )
  await page.getByRole("button", { name: "Refresh License" }).click()
  await expect(page.getByText("cannot be reached")).toHaveCount(1)
  await page.getByRole("button", { name: "Refresh License" }).click()
  await expect(page.getByText("License refreshed")).toBeVisible()
  await expect(page.getByText("cannot be reached")).toHaveCount(0)
  // One button for one thing.
  await expect(page.getByRole("button", { name: "Check Now" })).toHaveCount(0)
})

test("a member cannot ask for or add a license", async ({ page }) => {
  await mockPro(page, { role: "member" })
  await expect(page.getByText("An admin can add a license here")).toBeVisible()
  await expect(
    page.getByRole("button", { name: /a license|Uninstall/ })
  ).toHaveCount(0)
})

test("one part of the settings leaves the others alone", async ({ page }) => {
  // Someone else changed the name after this page was loaded.
  await mockPro(page, { license: true, stored: { reportName: "Newer" } })
  let saved: unknown
  await page.route("**/api/v1/fugu/pro/api/settings", (route) => {
    saved = route.request().postDataJSON()
    return route.fulfill({ json: {} })
  })
  let list: unknown
  await page.route("**/api/v1/fugu/pro/api/file", (route) => {
    list = route.request().postDataJSON()
    return route.fulfill({ json: {} })
  })

  await page.getByRole("button", { name: "Change license updates" }).click()
  const dialog = page.getByRole("dialog", { name: "License Updates" })
  const paste = dialog.getByRole("button", { name: "Paste a List" })
  await expect(dialog.getByLabel("Automatic, once a day")).toBeChecked()
  await expect(paste).toHaveCount(0)
  await dialog.getByLabel("Never, this server works offline").check()
  await paste.click()
  await page.getByLabel("Content of license.json").fill("{}")
  await page.getByRole("button", { name: "Save List" }).click()
  await expect(page.getByLabel("Content of license.json")).toHaveCount(0)
  expect(list).toEqual({ file: "{}" })
  expect(saved).toBeUndefined()

  await dialog.getByRole("button", { name: "Save" }).click()
  await expect(page.getByRole("dialog")).toHaveCount(0)
  expect(saved).toEqual({
    reportName: "Newer",
    weeklyOff: false,
    online: "off",
  })
})

test("the messages of Tako Pro are among the alert rules", async ({ page }) => {
  await mockPro(page, {
    license: true,
    path: "/settings#notifications",
    heading: "Alert Rules",
    features: ["reports", "slow-alerts"],
    stored: { reportName: "Studio", online: "file" },
  })
  const saved: unknown[] = []
  await page.route("**/api/v1/fugu/pro/api/settings", (route) => {
    saved.push(route.request().postDataJSON())
    return route.fulfill({ json: {} })
  })
  await page.route("**/api/v1/alerts*", (route) =>
    route.fulfill({ json: { rules: [], firing: [], deliveryFailures: [] } })
  )
  await page.route("**/api/v1/alerts/rules", (route) =>
    route.fulfill({ json: { rules: [], firing: [], deliveryFailures: [] } })
  )
  await page.reload()

  const weekly = page.getByLabel("Summary of the week")
  await expect(weekly).toBeChecked()
  await expect(page.getByLabel("on a status page is slow")).toBeChecked()
  await weekly.uncheck()
  await page.getByRole("button", { name: "Save Alert Rules" }).click()
  await expect(
    page.getByRole("button", { name: "Alert Rules Saved" })
  ).toBeVisible()
  expect(saved).toEqual([
    { reportName: "Studio", weeklyOff: true, online: "file" },
  ])
})

test("without Tako Pro its messages are not among the alert rules", async ({
  page,
}) => {
  await mockPro(page, {
    path: "/settings#notifications",
    heading: "Alert Rules",
  })
  await expect(
    page.getByRole("button", { name: "Save Alert Rules" })
  ).toBeVisible()
  await expect(page.getByLabel("Summary of the week")).toHaveCount(0)
})

test("a license can be renewed from its own page", async ({ page }) => {
  await mockPro(page, { license: true })
  await expect(
    page.getByRole("link", { name: "Renew or Add Nodes" })
  ).toHaveAttribute(
    "href",
    "https://lic.gettako.dev/order?installation=0123456789abcdef0123456789abcdef"
  )
  await expect(page.getByText("0123456789abcdef0123456789abcdef")).toBeVisible()
  await expect(page.getByText("Once a day, no contact so far")).toBeVisible()
})

const LOGO_FILE = { name: "logo.png", mimeType: "image/png", buffer: LOGO }

test("the main brand has a name and a logo", async ({ page }) => {
  await mockPro(page, {
    license: true,
    features: ["brand"],
    brand: { reportName: "Studio", logo: "ab12" },
  })
  const saved: unknown[] = []
  await page.route("**/api/v1/fugu/pro/api/settings", (route) => {
    saved.push(route.request().postDataJSON())
    return route.fulfill({ json: {} })
  })
  const brand = page
    .locator("section")
    .filter({ has: page.getByRole("heading", { name: "Brand" }) })
  await expect(brand.getByLabel("Name")).toHaveValue("Studio")
  await expect(brand.getByAltText("The chosen logo")).toHaveAttribute(
    "src",
    /v=ab12$/
  )
  const save = page.getByRole("button", { name: "Save" })
  await expect(save).toBeDisabled()

  await brand.getByLabel("Choose a logo").setInputFiles({
    ...LOGO_FILE,
    buffer: Buffer.alloc(257 * 1024),
  })
  await expect(brand.getByRole("alert")).toContainText("at most 256 KB")
  await expect(save).toBeDisabled()
  await brand.getByLabel("Choose a logo").setInputFiles(LOGO_FILE)
  await expect(brand.getByRole("alert")).toHaveCount(0)
  await save.click()
  await expect
    .poll(() => saved[0])
    .toMatchObject({ reportName: "Studio", logo: LOGO.toString("base64") })

  await brand.getByRole("button", { name: "Remove Logo" }).click()
  await expect(brand.getByAltText("The chosen logo")).toHaveCount(0)
  await save.click()
  await expect.poll(() => saved[1]).toMatchObject({ logo: "" })
})

test("a status page shows what it takes from the main brand", async ({
  page,
}) => {
  await mockPro(page, {
    license: true,
    path: "/status-pages",
    heading: "Status Pages",
    features: ["status-pages", "brand"],
    brand: { reportName: "Studio", logo: "ab12" },
  })
  const saved: unknown[] = []
  await page.route("**/api/v1/fugu/pro/api/pages", (route) =>
    route.fulfill({
      json: {
        mailError: "",
        pages: [
          {
            id: "p1",
            name: "Client",
            domain: "status.example.com",
            services: [MOCK_SERVICE.id],
            hasLogo: true,
            subscribers: 0,
          },
        ],
      },
    })
  )
  await page.route("**/api/v1/fugu/pro/api/page", (route) => {
    saved.push(route.request().postDataJSON())
    return route.fulfill({ json: {} })
  })
  await page.reload()
  await page.getByRole("button", { name: "Edit Client" }).click()

  const form = page.getByRole("region", { name: "Page", exact: true })
  const preview = page.getByRole("region", { name: "Preview" })
  const hint = form.getByText("From the main brand")
  await expect(preview.locator("img")).toHaveAttribute("src", /id=p1$/)
  await expect(hint).toHaveCount(0)

  await form.getByRole("button", { name: "Remove Logo" }).click()
  await expect(preview.locator("img")).toHaveAttribute("src", /v=ab12$/)
  await expect(preview.getByText("Client")).toBeVisible()
  await expect(hint).toHaveCount(1)
  await expect(form.getByRole("button", { name: "Remove Logo" })).toHaveCount(0)

  await form.getByLabel("Name", { exact: true }).fill("")
  await expect(hint).toHaveCount(2)
  await expect(preview.getByText("Client")).toHaveCount(0)
  await page.getByRole("button", { name: "Save Page" }).click()
  await expect.poll(() => saved[0]).toMatchObject({ name: "", logo: "" })
})

test("a failed check-in says so and shows what was sent", async ({ page }) => {
  await mockPro(page)
  await page.getByRole("button", { name: "I Have a License" }).click()
  await page.getByLabel("Paste your license").fill("good")
  await page.getByRole("button", { name: "Activate" }).click()
  await page.route("**/api/v1/fugu/pro/api/check", (route) =>
    route.fulfill({
      status: 502,
      json: { error: "The license server cannot be reached." },
    })
  )
  await page.route("**/api/v1/fugu/pro", (route) =>
    route.fulfill({
      json: {
        available: true,
        installed: true,
        applying: false,
        error: "",
        installationId: "0123456789abcdef0123456789abcdef",
        status: {
          ...STATUS,
          phase: "active",
          pro: true,
          licenseId: "l1",
          plan: "pro",
          maxNodes: 3,
          expiresAt: "2099-01-15",
          lastSent: '{"nodes_in_use":1}',
        },
      },
    })
  )
  await page.getByRole("button", { name: "Refresh License" }).click()
  await expect(
    page.getByText("cannot be reached. Tako Pro keeps working.")
  ).toBeVisible()
  await page.getByRole("button", { name: "Change license updates" }).click()
  await page.getByText("What Was Sent Last").click()
  await expect(page.getByText('"nodes_in_use": 1')).toBeVisible()
})

test("without an image the form says why it cannot activate", async ({
  page,
}) => {
  const calls = await mockPro(page, { available: false })
  await page.getByRole("button", { name: "I Have a License" }).click()
  await page.getByLabel("Paste your license").fill("good")
  await expect(page.getByText("cannot activate a license yet")).toBeVisible()
  await expect(page.getByRole("button", { name: "Activate" })).toBeDisabled()
  expect(calls).toEqual([])
})

test("an admin can order a license or start a trial", async ({ page }) => {
  const calls = await mockPro(page, { available: false })
  for (const [name, path] of [
    ["Get a License", "order"],
    ["Start a Trial", "trial"],
  ]) {
    await expect(page.getByRole("link", { name })).toHaveAttribute(
      "href",
      `https://lic.gettako.dev/${path}?installation=0123456789abcdef0123456789abcdef`
    )
  }
  expect(calls).toEqual([])
})

test("an installation that had a license is offered no trial", async ({
  page,
}) => {
  await mockPro(page)
  await page.route("**/api/v1/fugu/pro", (route) =>
    route.fulfill({
      json: {
        available: true,
        installed: true,
        applying: false,
        error: "",
        installationId: "0123456789abcdef0123456789abcdef",
        status: { ...STATUS, phase: "revoked", licenseId: "l1" },
      },
    })
  )
  await page.reload()
  await expect(page.getByText("The license was revoked.")).toBeVisible()
  await expect(page.getByRole("link", { name: "Get a License" })).toBeVisible()
  await expect(page.getByRole("link", { name: "Start a Trial" })).toHaveCount(0)
})

test("the end of a trial is announced, and then says what stopped", async ({
  page,
}) => {
  await mockPro(page, { license: true })
  const day = 24 * 60 * 60 * 1000
  const midnight = (days: number) =>
    new Date((Math.floor(Date.now() / day) + days) * day).toISOString()
  let status: object = {
    phase: "active",
    pro: true,
    expiresAt: midnight(2).slice(0, 10),
    until: midnight(3),
  }
  await page.route("**/api/v1/fugu/pro", (route) =>
    route.fulfill({
      json: {
        available: true,
        installed: true,
        applying: false,
        error: "",
        installationId: "0123456789abcdef0123456789abcdef",
        status: { ...STATUS, licenseId: "l1", maxNodes: 3, ...status },
      },
    })
  )
  const id = { groups: [], labels: {}, announcements: [], hasLogo: false }
  await page.route("**/api/v1/fugu/pro/api/pages", (route) =>
    route.fulfill({
      json: {
        pages: [
          { ...id, id: "p1" },
          { ...id, id: "p2" },
        ],
        mailError: "",
      },
    })
  )
  await page.route("**/api/v1/fugu/pro/api/mailings", (route) =>
    route.fulfill({ json: { mailings: [], hasMailServer: false } })
  )
  await page.route("**/api/v1/fugu/rules", (route) =>
    route.fulfill({ json: [] })
  )
  await page.reload()
  await expect(page.getByText("Tako Pro ends in 3 days.")).toBeVisible()
  await expect(page.getByText("offline")).toHaveCount(0)
  await expect(page.getByRole("link", { name: "Get a License" })).toBeVisible()

  status = {
    phase: "ended",
    expiresAt: midnight(-1).slice(0, 10),
    until: midnight(0),
  }
  await page.reload()
  await expect(page.getByText("2 status pages are offline.")).toBeVisible()
  await expect(page.getByText("the old ones can still be read.")).toBeVisible()
  await expect(page.getByRole("link", { name: "Get a License" })).toBeVisible()
})

test("a status page is added with its services, and email is set up", async ({
  page,
}) => {
  await mockPro(page, {
    license: true,
    path: "/status-pages",
    heading: "Status Pages",
  })
  const calls: Record<string, unknown> = {}
  let state: Record<string, unknown> = { pages: [], mailError: "" }
  await page.route("**/api/v1/fugu/pro/api/pages", (route) =>
    route.fulfill({ json: state })
  )
  await page.route("**/api/v1/fugu/pro/api/page", (route) => {
    const draft = route.request().postDataJSON()
    if (draft.domain === "taken.example.com") {
      return route.fulfill({
        status: 409,
        json: { error: "taken.example.com already belongs to a service" },
      })
    }
    calls.page = draft
    state = {
      ...state,
      pages: [{ ...draft, id: "p1", hasLogo: false, subscribers: 2 }],
    }
    return route.fulfill({ json: state })
  })
  await page.route("**/api/v1/fugu/pro/api/page-delete", (route) => {
    calls.deleted = route.request().postDataJSON()
    state = { ...state, pages: [] }
    return route.fulfill({ json: state })
  })
  await page.route("**/api/v1/settings/mail-server", (route) => {
    if (route.request().method() === "PUT") {
      calls.mail = route.request().postDataJSON()
    }
    const { password, ...mail } = (calls.mail ?? {
      host: "",
      port: 0,
      user: "",
      from: "",
    }) as Record<string, unknown>
    return route.fulfill({ json: { ...mail, hasPassword: Boolean(password) } })
  })
  await page.route("**/api/v1/settings/notifications/test", (route) =>
    route.fulfill({
      status: 502,
      json: { error: "Email (connection refused)." },
    })
  )
  await page.reload()

  const dialog = page.getByRole("dialog")
  await page.getByRole("button", { name: "Add Page" }).click()
  await expect(page).toHaveURL(/\/status-pages\/new$/)
  const add = page.getByRole("button", { name: "Add Page" })
  await add.click()
  const alert = page.getByRole("main").getByRole("alert")
  await expect(alert).toContainText("needs a name")
  await page.getByLabel("Name", { exact: true }).fill("Studio North")
  await page.getByLabel("Domain").fill("taken.example.com")
  await add.click()
  await expect(alert).toContainText("Choose at least one service")
  await page.getByRole("button", { name: "Add Services" }).click()
  await page.getByRole("checkbox", { name: /storefront-api/ }).check()
  await page.keyboard.press("Escape")
  await add.click()
  await expect(alert).toContainText("already belongs")
  await page.getByLabel("Domain").fill(" Status.example.com ")
  await add.click()

  await expect(page).toHaveURL(/\/status-pages$/)
  await expect(
    page.getByRole("link", { name: "status.example.com" })
  ).toHaveAttribute("href", "https://status.example.com")
  expect(calls.page).toMatchObject({
    id: "",
    name: "Studio North",
    domain: "status.example.com",
  })
  expect(calls.page).not.toHaveProperty("logo")
  expect(calls.page).toMatchObject({ groups: [] })
  // This Tako Pro does not say that it can store them.
  expect(calls.page).not.toHaveProperty("labels")

  const hint = page.getByText("once a mail server is set")
  await expect(hint).toBeVisible()
  await page.getByRole("button", { name: "Mail Server" }).click()
  await dialog.getByLabel("Server").fill("smtp.example.com")
  await dialog.getByLabel("Sender").fill("status@example.com")
  await dialog.getByRole("button", { name: "Save" }).click()
  await expect(dialog.getByRole("alert")).toContainText(
    "connection refused). The settings are saved."
  )
  expect(calls.mail).toMatchObject({ host: "smtp.example.com", port: 587 })
  await dialog.getByRole("button", { name: "Close" }).first().click()
  await expect(hint).toHaveCount(0)

  await page.getByRole("button", { name: "Delete Studio North" }).click()
  await expect(dialog).toContainText("2 subscribers will be deleted too")
  await dialog.getByRole("button", { name: "Delete Page" }).click()
  await expect(
    page.getByRole("link", { name: "status.example.com" })
  ).toHaveCount(0)
  expect(calls.deleted).toEqual({ id: "p1" })
})

test.describe("the editor of a status page", () => {
  const SERVICES = ["web", "checkout", "images"].map((name) => ({
    ...MOCK_SERVICE,
    id: name,
    name,
  }))
  const PAGE = {
    id: "p1",
    name: "Studio North",
    domain: "status.example.com",
    services: ["web", "checkout", "images", "deleted"],
    groups: [{ name: "Shop", services: ["checkout", "images"], folded: false }],
    labels: { web: { name: "Website", about: "" } },
    hasLogo: false,
    subscribers: 0,
  }

  async function openEditor(page: Page, answer: object, features?: string[]) {
    await mockPro(page, {
      license: true,
      features,
      path: "/status-pages",
      heading: "Status Pages",
    })
    const saved: Record<string, unknown>[] = []
    await page.route("**/api/v1/services", (route) =>
      route.fulfill({ json: SERVICES })
    )
    await page.route("**/api/v1/fugu/pro/api/pages", (route) =>
      route.fulfill({ json: { mailError: "", ...answer } })
    )
    await page.route("**/api/v1/fugu/pro/api/page", (route) => {
      saved.push(route.request().postDataJSON())
      return route.fulfill({ json: {} })
    })
    await page.reload()
    await page.getByRole("button", { name: "Edit Studio North" }).click()
    await expect(
      page.getByRole("heading", { name: "Studio North" })
    ).toBeVisible()
    return saved
  }

  const expectOrder = (page: Page, names: string[]) =>
    expect
      .poll(() =>
        page
          .getByRole("button", { name: /^Move / })
          .evaluateAll((all) =>
            all.map((it) =>
              it.getAttribute("aria-label")!.replace(/^Move /, "")
            )
          )
      )
      .toEqual(names)

  test("sorts, labels and folds", async ({ page }) => {
    const saved = await openEditor(page, { pages: [PAGE], hasLabels: true })
    const preview = page.getByRole("region", { name: "Preview" })
    await expectOrder(page, ["Website", "Shop", "checkout", "images"])

    // By keyboard, and the focus stays on the row.
    const images = page.getByRole("button", {
      name: "Move images",
      exact: true,
    })
    await images.focus()
    await page.keyboard.press("ArrowUp")
    await expect(images).toBeFocused()
    await expectOrder(page, ["Website", "Shop", "images", "checkout"])
    await expect(page.getByText("Position 1 of 2 in Shop")).toBeAttached()

    // A group steps over the services above it only when there is another group.
    const shop = page.getByRole("button", { name: "Move Shop", exact: true })
    await shop.focus()
    await page.keyboard.press("Home")
    await expectOrder(page, ["Website", "Shop", "images", "checkout"])

    // Into a group with one key.
    await page
      .getByRole("button", { name: "Move Website", exact: true })
      .focus()
    await page.keyboard.press("End")
    await page.keyboard.press("Enter")
    await expectOrder(page, ["Shop", "images", "checkout", "Website"])

    // By dragging.
    // Hovering waits until the rows stand still.
    await images.hover()
    const from = (await images.boundingBox())!
    const to = (await page
      .getByRole("button", { name: "Move Shop", exact: true })
      .boundingBox())!
    await page.mouse.move(from.x + 10, from.y + 10)
    await page.mouse.down()
    await page.mouse.move(to.x + 10, to.y + 20, { steps: 4 })
    await page.mouse.move(to.x + 10, to.y + 2)
    await page.mouse.up()
    await expectOrder(page, ["images", "Shop", "checkout", "Website"])

    await page.getByRole("button", { name: "Edit checkout" }).click()
    await page.getByLabel("Label").fill("Checkout")
    await page.getByLabel("Description").fill("Cart and payment")
    await expect(preview.getByText("Cart and payment")).toBeVisible()
    await page.getByRole("button", { name: "Edit Shop" }).click()
    await page.getByLabel("Folded until").check()
    await expect(preview.getByText("Cart and payment")).toBeHidden()

    await page.getByRole("button", { name: "Cancel" }).click()
    const dialog = page.getByRole("dialog")
    await expect(dialog).toContainText("Discard your changes?")
    await dialog.getByRole("button", { name: "Cancel" }).click()
    await page.getByRole("button", { name: "Save Page" }).click()
    await expect(page).toHaveURL(/\/status-pages$/)
    expect(saved).toEqual([
      {
        id: "p1",
        name: "Studio North",
        domain: "status.example.com",
        services: ["images", "checkout", "web"],
        groups: [{ name: "Shop", services: ["checkout", "web"], folded: true }],
        labels: {
          web: { name: "Website", about: "" },
          checkout: { name: "Checkout", about: "Cart and payment" },
        },
      },
    ])
  })

  test("moves a group with its services", async ({ page }) => {
    const two = [
      { name: "One", services: ["web"], folded: false },
      { name: "Two", services: ["checkout", "images"], folded: false },
    ]
    await openEditor(page, {
      pages: [{ ...PAGE, groups: two, labels: {} }],
      hasLabels: true,
    })
    const group = page.getByRole("button", { name: "Move Two" })
    const [before, after] = [
      ["One", "web", "Two", "checkout", "images"],
      ["Two", "checkout", "images", "One", "web"],
    ]
    await expectOrder(page, before)
    await group.focus()
    await page.keyboard.press("ArrowUp")
    await expectOrder(page, after)
    await expect(group).toBeFocused()
    await page.keyboard.press("ArrowDown")
    await expectOrder(page, before)
    await page.keyboard.press("Enter")

    await group.hover()
    const top = page.getByRole("button", { name: "Move One" })
    const to = (await top.boundingBox())!
    await page.mouse.down()
    await page.mouse.move(to.x + 10, to.y + 2, { steps: 8 })
    await expectOrder(page, after)
    await page.mouse.up()
    await expectOrder(page, after)
  })

  test("hides what an older Tako Pro would drop", async ({ page }) => {
    const { labels: _labels, ...old } = PAGE
    const saved = await openEditor(page, { pages: [old] })
    await expect(page.getByRole("button", { name: "Edit web" })).toHaveCount(0)
    await page.getByRole("button", { name: "Edit Shop" }).click()
    await expect(page.getByLabel("Name of the group")).toBeFocused()
    await expect(page.getByLabel("Folded until")).toHaveCount(0)
    await page.getByRole("button", { name: "Add Group" }).click()
    const save = page.getByRole("button", { name: "Save Page" })
    await save.click()
    const alert = page.getByRole("main").getByRole("alert")
    await expect(alert).toContainText("Every group needs a name")
    await page.getByLabel("Name of the group").fill("Empty")
    await save.click()
    await expect(alert).toContainText("Move a service to the group Empty")
    await page.getByRole("button", { name: "Delete Empty" }).click()
    await save.click()
    await expect.poll(() => saved.length).toBe(1)
    expect(saved[0]).not.toHaveProperty("labels")
  })

  test("sets, changes and removes a password", async ({ page }) => {
    const features = ["status-pages", "page-password"]
    const saved = await openEditor(
      page,
      { pages: [{ ...PAGE, hasPassword: false, subscribers: 2 }] },
      features
    )
    const field = page.getByLabel("Password", { exact: true })
    const save = page.getByRole("button", { name: "Save Page" })
    const note = page.getByText("2 subscribers keep getting emails")
    await expect(field).toHaveAttribute(
      "placeholder",
      "Anyone can open the page"
    )
    await expect(note).toHaveCount(0)
    await field.fill("short")
    await expect(note).toBeVisible()
    await save.click()
    await expect(page.getByRole("main").getByRole("alert")).toContainText(
      "at least 8 characters"
    )
    await field.fill("long enough")
    await expect(field).toHaveAttribute("type", "password")
    await page.getByRole("button", { name: "Show Password" }).click()
    await expect(field).toHaveAttribute("type", "text")
    await save.click()
    await expect(page).toHaveURL(/\/status-pages$/)
    expect(saved[0]).toHaveProperty("password", "long enough")

    // Now it has one.
    await page.route("**/api/v1/fugu/pro/api/pages", (route) =>
      route.fulfill({
        json: { mailError: "", pages: [{ ...PAGE, hasPassword: true }] },
      })
    )
    await page.reload()
    await expect(page.getByText("with a password")).toBeVisible()
    const edit = page.getByRole("button", { name: "Edit Studio North" })
    await edit.click()
    await expect(field).toHaveAttribute("placeholder", "Unchanged")
    await field.fill("typed")
    await field.fill("")
    await save.click()
    await expect.poll(() => saved.length).toBe(2)
    expect(saved[1]).not.toHaveProperty("password")
    await edit.click()
    await page.getByRole("button", { name: "Remove Password" }).click()
    await save.click()
    await expect.poll(() => saved.length).toBe(3)
    expect(saved[2]).toHaveProperty("password", "")
  })

  test("offers no password that Tako Pro would ignore", async ({ page }) => {
    await openEditor(page, { pages: [PAGE] }, ["status-pages"])
    await expect(page.getByLabel("Domain")).toBeVisible()
    await expect(page.getByLabel("Password")).toHaveCount(0)
  })
})

test("the menu has status pages only for an admin with a license", async ({
  page,
}) => {
  const link = page.getByRole("link", { name: "Status Pages" })
  await mockPro(page, { license: true })
  await expect(page.getByText("Sharing", { exact: true })).toBeVisible()
  await link.click()
  await expect(page.getByText("No status pages yet")).toBeVisible()
  await expect(page).toHaveTitle(/^Status Pages/)
})

test("without a license the menu has no empty group", async ({ page }) => {
  await mockPro(page)
  const group = page.getByText("Sharing", { exact: true })
  await expect(page.getByText("Infrastructure", { exact: true })).toBeVisible()
  await expect(group).toHaveCount(0)
  await page.setViewportSize({ width: 390, height: 844 })
  await page
    .getByRole("navigation", { name: "Primary" })
    .getByRole("button", { name: "More" })
    .click()
  await expect(
    page.getByText("Infrastructure", { exact: true }).last()
  ).toBeVisible()
  await expect(group).toHaveCount(0)
})

for (const [who, options] of [
  ["an admin without a license", {}],
  ["a member", { license: true, role: "member" }],
] as const) {
  test(`${who} has no status pages`, async ({ page }) => {
    await mockPro(page, {
      ...options,
      path: "/status-pages",
      heading: "Status Pages",
    })
    await expect(page.getByText("No access to status pages")).toBeVisible()
    await expect(page.getByRole("link", { name: "Status Pages" })).toHaveCount(
      0
    )
    await expect(page.getByRole("button", { name: "Add Page" })).toHaveCount(0)
  })
}

test("after the end of a license the pages say they are offline", async ({
  page,
}) => {
  await mockPro(page, { license: true })
  await page.route("**/api/v1/fugu/pro", (route) =>
    route.fulfill({
      json: {
        available: true,
        installed: true,
        applying: false,
        error: "",
        installationId: "0123456789abcdef0123456789abcdef",
        status: { ...STATUS, phase: "ended", licenseId: "l1" },
      },
    })
  )
  await page.goto("/status-pages")
  await expect(page.getByText("The pages are offline")).toBeVisible()
  await expect(page.getByRole("button", { name: "Add Page" })).toBeDisabled()
})

test("only what Tako Pro lists is shown, and old reports stay", async ({
  page,
}) => {
  await mockPro(page, { license: true })
  let status: object = {
    phase: "active",
    pro: true,
    features: ["reports", "a-new-one"],
  }
  await page.route("**/api/v1/fugu/pro", (route) =>
    route.fulfill({
      json: {
        available: true,
        installed: true,
        applying: false,
        error: "",
        installationId: "0123456789abcdef0123456789abcdef",
        status: { ...STATUS, licenseId: "l1", ...status },
      },
    })
  )
  const review = page
    .getByRole("navigation", { name: "Fugu" })
    .getByRole("button", { name: "Review" })
  const reports = page.getByRole("link", { name: "Reports" })
  const pages = page.getByRole("link", { name: "Status Pages" })
  await page.goto("/fugu?tab=rules")
  await expect(reports).toBeVisible()
  await expect(review).toHaveCount(0)
  await expect(pages).toHaveCount(0)

  status = { phase: "ended", pro: false, features: [] }
  await page.reload()
  await expect(reports).toBeVisible()
  await expect(pages).toBeVisible()
  await expect(review).toHaveCount(0)
})

test.describe("announcements", () => {
  test.use({ timezoneId: "Asia/Jakarta" })

  test("tell visitors about problems and maintenance", async ({ page }) => {
    // The days that are clicked have to be in the month that opens.
    await page.clock.setFixedTime(new Date("2027-01-02T03:00:00Z"))
    const PAGE = {
      id: "p1",
      name: "Studio North",
      domain: "status.example.com",
      services: ["web", "api"],
      groups: [],
      labels: { web: { name: "Website", about: "" } },
      announcements: [] as Record<string, unknown>[],
      hasLogo: false,
      subscribers: 12,
    }
    const posted: Record<string, unknown>[] = []
    await mockPro(page, { license: true })
    await page.route("**/api/v1/services", (route) =>
      route.fulfill({
        json: ["web", "api"].map((name) => ({
          ...MOCK_SERVICE,
          id: name,
          name,
        })),
      })
    )
    await page.route("**/api/v1/settings/mail-server", (route) =>
      route.fulfill({ json: { host: "smtp.example.com", port: 587 } })
    )
    await page.route("**/api/v1/fugu/pro/api/pages", (route) =>
      route.fulfill({
        json: { mailError: "", hasLabels: true, pages: [PAGE] },
      })
    )
    await page.route("**/api/v1/fugu/pro/api/announcement*", (route) => {
      const body = route.request().postDataJSON()
      posted.push(body)
      const at = Math.floor(Date.now() / 1000)
      const path = new URL(route.request().url()).pathname
      if (path.endsWith("-delete")) {
        PAGE.announcements = PAGE.announcements.filter(
          ({ id }) => id !== body.id
        )
      } else if (path.endsWith("-update")) {
        const it = PAGE.announcements.find(({ id }) => id === body.id)!
        const { status, text } = body
        it.updates = [{ status, text, at }, ...(it.updates as object[])]
      } else {
        const { title, services, maintenance, text } = body
        const status = maintenance ? undefined : "investigating"
        const updates = [{ status, text, at }]
        const id = `a${posted.length}`
        PAGE.announcements.unshift({
          id,
          title,
          services,
          maintenance,
          updates,
        })
      }
      return route.fulfill({ json: {} })
    })
    await page.goto("/status-pages")
    await page
      .getByRole("button", { name: "Announcements Studio North" })
      .click()
    await expect(page.getByText("No announcements yet")).toBeVisible()
    const preview = page.getByRole("region", { name: "Preview" })
    const past = page.getByRole("region", { name: "Past" })

    // A problem, which the preview shows before it is posted.
    await page.getByRole("button", { name: "New Announcement" }).click()
    await expect(page.getByLabel("Title")).toBeFocused()
    await page.getByRole("button", { name: "Post Announcement" }).click()
    await expect(
      page.getByText("The announcement needs a title.")
    ).toBeVisible()
    await page.getByLabel("Title").fill("Payments fail")
    await page.getByLabel("Message").fill("We are looking into it.")
    await page.getByLabel("Website").check()
    await page.getByLabel("Email the 12 subscribers").check()
    await expect(preview).toContainText("Payments failWebsiteInvestigatingWe")
    await page.getByRole("button", { name: "Post Announcement" }).click()
    await expect(page.getByLabel("Title")).toHaveCount(0)
    expect(posted.pop()).toEqual({
      page: "p1",
      title: "Payments fail",
      services: ["web"],
      text: "We are looking into it.",
      mail: true,
    })

    // Once it is fixed it is history.
    await page.getByRole("button", { name: "Add Update" }).click()
    await page.getByRole("button", { name: "Fixed" }).click()
    await page.getByLabel("Message").fill("It works again.")
    await page.getByRole("button", { name: "Post Update" }).click()
    await expect(past).toContainText("FixedIt works again.")
    await expect(preview).not.toContainText("Payments fail")
    expect(posted.pop()).toEqual({
      id: "a1",
      status: "fixed",
      text: "It works again.",
      end: false,
      mail: false,
    })
    await page.getByRole("button", { name: "Delete Payments fail" }).click()
    await page.getByRole("button", { name: "Delete Announcement" }).click()
    await expect(past).toHaveCount(0)

    // Maintenance is planned in the zone of the browser, and visitors read UTC.
    await page.getByRole("button", { name: "New Announcement" }).click()
    await page.getByRole("button", { name: "Planned maintenance" }).click()
    await page.getByLabel("Title").fill("A new server")
    await page.getByLabel("Message").fill("We move.")
    await page.getByRole("button", { name: "Post Announcement" }).click()
    await expect(page.getByText("and an end after it")).toBeVisible()
    await page.getByRole("button", { name: "Starts" }).click()
    await page.getByRole("button", { name: /\D 5 January 2027/ }).click()
    await page.getByRole("button", { name: "22:00", exact: true }).click()
    await page.getByRole("button", { name: "Done" }).click()
    // The end follows the start until it is set.
    await expect(page.getByRole("button", { name: "Ends" })).toContainText(
      "5 Jan 2027, 23:00"
    )
    await expect(page.getByRole("dialog")).toHaveCount(0)
    await page.getByRole("button", { name: "Ends" }).click()
    await expect(
      page.getByRole("button", { name: /\D 4 January 2027/ })
    ).toBeDisabled()
    await expect(
      page.getByRole("button", { name: /\D 5 January 2027/ })
    ).toBeFocused()
    await page.keyboard.press("ArrowRight")
    await page.keyboard.press("Enter")
    await page.getByLabel("Exact time").fill("0115")
    await page.getByLabel("Exact time").press("Enter")
    await expect(page.getByRole("button", { name: "Ends" })).toBeFocused()
    await expect(
      page.getByText("Visitors see 15:00 to 18:15 UTC on 5 January 2027.")
    ).toBeVisible()
    await page.getByRole("button", { name: "Post Announcement" }).click()
    await expect(preview).toContainText(
      "Planned: 15:00 to 18:15 UTC on 5 January 2027"
    )
    expect(posted.pop()).toMatchObject({
      maintenance: {
        starts: Date.UTC(2027, 0, 5, 15) / 1000,
        ends: Date.UTC(2027, 0, 5, 18, 15) / 1000,
      },
    })
    await expect(page.getByRole("button", { name: "Add Update" })).toBeVisible()
    await expect(
      page.getByRole("button", { name: "End Maintenance" })
    ).toHaveCount(0)
  })

  test("are written in Markdown when Tako Pro can show it", async ({
    page,
  }) => {
    const posted: Record<string, unknown>[] = []
    let features = ["status-pages", "announcements"]
    await mockPro(page, { license: true })
    await page.route("**/api/v1/fugu/pro", (route) =>
      route.fulfill({
        json: {
          installed: true,
          applying: false,
          error: "",
          installationId: "0123456789abcdef0123456789abcdef",
          status: { ...STATUS, pro: true, licenseId: "l1", features },
        },
      })
    )
    const update = { status: "investigating", at: 1_798_800_000 }
    await page.route("**/api/v1/fugu/pro/api/pages", (route) =>
      route.fulfill({
        json: {
          mailError: "",
          pages: [
            {
              id: "p1",
              name: "Studio North",
              domain: "status.example.com",
              services: [],
              groups: [],
              announcements: [
                {
                  id: "a1",
                  title: "An old one",
                  services: [],
                  updates: [{ ...update, text: "**as it is**" }],
                },
              ],
              hasLogo: false,
              subscribers: 0,
            },
          ],
        },
      })
    )
    await page.route("**/api/v1/fugu/pro/api/announcement", (route) => {
      posted.push(route.request().postDataJSON())
      return route.fulfill({ json: {} })
    })
    const open = async () => {
      await page.goto("/status-pages/p1/announcements")
      await page.getByRole("button", { name: "New Announcement" }).click()
      await page.getByLabel("Title").fill("A new server")
    }
    const preview = page.getByRole("region", { name: "Preview" })
    const message = page.getByLabel("Message")
    const post = page.getByRole("button", { name: "Post Announcement" })

    // An older Tako Pro shows the signs, and the console says so.
    await open()
    await expect(page.getByText("needs a newer Tako Pro")).toBeVisible()
    await expect(page.getByRole("button", { name: "Bold" })).toHaveCount(0)
    await message.fill("**We move.**")
    await expect(preview).toContainText("**We move.**")
    await post.click()
    await expect.poll(() => posted.length).toBe(1)
    expect(posted.pop()).not.toHaveProperty("markdown")

    features = [...features, "announcement-markdown"]
    await open()
    await message.fill("We move.")
    await message.selectText()
    await page.getByRole("button", { name: "Bold" }).click()
    await expect(message).toHaveValue("**We move.**")
    await expect(message).toBeFocused()
    await page.keyboard.press("ControlOrMeta+z")
    await expect(message).toHaveValue("We move.")
    await message.selectText()
    await page.keyboard.press("ControlOrMeta+b")
    await expect(preview.locator("strong")).toHaveText("We move.")
    await expect(preview).toContainText("**as it is**")
    await page.getByRole("button", { name: "Preview" }).click()
    await expect(message).toBeHidden()
    await expect(page.locator("form strong")).toHaveText("We move.")
    await post.click()
    await expect.poll(() => posted.length).toBe(1)
    expect(posted.pop()).toMatchObject({
      text: "**We move.**",
      markdown: true,
    })
  })
})

/** The page of Fugu without a caught request. */
async function mockFugu(page: Page) {
  await page.route("**/api/v1/fugu", (route) =>
    route.fulfill({ json: { inUse: true, eventDays: 14, ctiKey: false } })
  )
  for (const list of ["events", "hours", "countries"]) {
    await page.route(`**/api/v1/fugu/${list}*`, (route) =>
      route.fulfill({ json: [] })
    )
  }
}

test("an admin without Tako Pro can close the line about reports", async ({
  page,
}) => {
  await mockPro(page)
  await mockFugu(page)
  await page.goto("/fugu")
  const line = page.getByText("Need this as a report for a client?")
  await expect(line).toBeVisible()
  await expect(
    page.getByRole("link", { name: "Tako Pro", exact: true })
  ).toHaveAttribute("href", "/settings#tako-pro")
  await page
    .getByRole("button", { name: "Hide the line about reports" })
    .click()
  await expect(line).toHaveCount(0)
  await page.reload()
  await expect(page.getByLabel("Filter by service")).toBeVisible()
  await expect(line).toHaveCount(0)
})

for (const { who, options } of [
  { who: "a member", options: { role: "member" } },
  { who: "an admin with Tako Pro", options: { license: true } },
]) {
  test(`${who} sees no line about reports`, async ({ page }) => {
    await mockPro(page, options)
    await mockFugu(page)
    const answered = page.waitForResponse("**/api/v1/fugu/pro")
    await page.goto("/fugu")
    await answered
    await expect(page.getByLabel("Filter by service")).toBeVisible()
    await expect(
      page.getByText("Need this as a report for a client?")
    ).toHaveCount(0)
  })
}

test("without a license the settings show examples of a report and a status page", async ({
  page,
}) => {
  await mockPro(page)
  for (const name of ["a client report", "a public status page"]) {
    const example = page.getByRole("figure", { name: `Example of ${name}` })
    await example.scrollIntoViewIfNeeded()
    await expect
      .poll(() =>
        example
          .locator("img:visible")
          .evaluate((img: HTMLImageElement) => img.naturalWidth)
      )
      .toBe(1400)
  }
})
