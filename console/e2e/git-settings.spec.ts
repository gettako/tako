import { expect, test, type Page } from "@playwright/test"

import { mockApi } from "./fixtures/mock-api"

const PROVIDERS = ["acme", "example"].map((login, index) => ({
  id: `git-gh-${login}`,
  type: "github",
  name: `GitHub (${login})`,
  username: login,
  connected: true,
  authMethod: "github_app",
  installationId: index + 1,
}))
const REPOS = [
  {
    id: "repo-1",
    providerId: "git-gh-acme",
    account: "acme",
    name: "web",
    fullName: "acme/web",
    defaultBranch: "main",
  },
]

/** Answers like the server's settings and GitHub routes and refuses anything else. */
async function mockGitHub(page: Page) {
  await mockApi(page, { authenticated: true })
  const state = {
    settings: { git_providers: PROVIDERS, synced_repos: REPOS } as Record<
      string,
      unknown
    >,
    settingsDown: false,
    deleteStatus: 200,
    syncStatus: 200,
    calls: [] as string[],
  }
  await page.route("**/api/v1/settings/**", (route) => {
    state.calls.push(
      `${route.request().method()} ${new URL(route.request().url()).pathname}`
    )
    return route.fulfill({ status: 404, json: { error: "not mocked" } })
  })
  await page.route("**/api/v1/settings", (route) =>
    state.settingsDown
      ? route.fulfill({ status: 500, json: { error: "database is locked" } })
      : route.fulfill({ json: state.settings })
  )
  await page.route(/\/api\/v1\/(git|github)\//, (route) => {
    const request = route.request()
    const call = `${request.method()} ${new URL(request.url()).pathname}`
    state.calls.push(call)
    switch (call) {
      case "DELETE /api/v1/github/app":
        if (state.deleteStatus !== 200) {
          return route.fulfill({
            status: state.deleteStatus,
            json: { error: "administrator privileges required" },
          })
        }
        state.settings = { git_providers: [], synced_repos: [] }
        return route.fulfill({ json: { ok: true } })
      case "POST /api/v1/github/installations/sync":
        return state.syncStatus === 200
          ? route.fulfill({ json: REPOS })
          : route.fulfill({
              status: state.syncStatus,
              json: { error: "GitHub sync failed: GitHub returned 503" },
            })
      case "GET /api/v1/github/manifest":
        return route.fulfill({ json: { url: "https://example.com" } })
      case "POST /api/v1/github/manifest/convert":
        return request.postDataJSON()?.code === "good-code"
          ? route.fulfill({ status: 201, json: { connected: true } })
          : route.fulfill({ status: 400, json: { error: "bad code" } })
      default:
        return route.fulfill({ status: 404, json: { error: "not found" } })
    }
  })
  return state
}

const convert = "POST /api/v1/github/manifest/convert"

const account = (page: Page, login: string) =>
  page.getByRole("list", { name: "Accounts" }).getByText(login, { exact: true })

async function openDisconnect(page: Page) {
  await page.goto("/settings#git")
  await page.getByRole("button", { name: "More actions for Git" }).click()
  await page.getByRole("menuitem", { name: "Disconnect GitHub App" }).click()
  return page.getByRole("dialog")
}

// #305
test("disconnecting removes the GitHub App and every account on it", async ({
  page,
}) => {
  const github = await mockGitHub(page)
  const dialog = await openDisconnect(page)
  await expect(dialog).toContainText("@acme, @example")
  await dialog.getByRole("button", { name: "Disconnect" }).click()

  await expect(dialog).toHaveCount(0)
  await expect(account(page, "acme")).toHaveCount(0)
  await expect(account(page, "example")).toHaveCount(0)
  expect(github.calls).toContain("DELETE /api/v1/github/app")
})

// #305
test("a refused disconnect stays open with the reason", async ({ page }) => {
  const github = await mockGitHub(page)
  github.deleteStatus = 403
  const dialog = await openDisconnect(page)
  await dialog.getByRole("button", { name: "Disconnect" }).click()

  await expect(dialog.getByRole("alert")).toHaveText(
    "administrator privileges required"
  )
  await dialog.getByRole("button", { name: "Cancel" }).click()
  await expect(account(page, "acme")).toBeVisible()
})

// #306
test("a failed settings read during a disconnect writes nothing and shows an error", async ({
  page,
}) => {
  const github = await mockGitHub(page)
  const dialog = await openDisconnect(page)
  github.settingsDown = true
  await dialog.getByRole("button", { name: "Disconnect" }).click()

  await expect(dialog.getByRole("alert")).toHaveText("database is locked")
  expect(github.calls.filter((call) => call.startsWith("PUT"))).toEqual([])
})

// #307
test("a failed sync shows the error, keeps the list and never says Synced", async ({
  page,
}) => {
  const github = await mockGitHub(page)
  github.syncStatus = 502
  await page.goto("/settings#git")
  await expect(page.getByText("acme/web").first()).toBeVisible()
  await page.getByRole("button", { name: "Sync Repos" }).click()

  const alert = page.getByRole("alert").filter({ hasText: "GitHub sync" })
  await expect(alert).toHaveText("GitHub sync failed: GitHub returned 503")
  await expect(page.getByRole("button", { name: "Sync Repos" })).toBeVisible()
  await expect(page.getByText("acme/web").first()).toBeVisible()

  github.syncStatus = 200
  await page.getByRole("button", { name: "Sync Repos" }).click()
  await expect(page.getByRole("button", { name: "Synced" })).toBeVisible()
  await expect(alert).toHaveCount(0)
})

// #307
test("coming back from an installation does not claim a sync that failed", async ({
  page,
}) => {
  const github = await mockGitHub(page)
  github.syncStatus = 502
  await page.goto("/settings?tab=git&setup_action=installed")
  await expect(
    page.getByRole("alert").filter({ hasText: "GitHub sync failed" })
  ).toBeVisible()
  await expect(page.getByText("Repositories are synced")).toHaveCount(0)
})

// #314
for (const query of ["", "&state=forged"]) {
  test(`refuses a GitHub code this tab did not ask for (${query || "no state"})`, async ({
    page,
  }) => {
    const github = await mockGitHub(page)
    await page.goto(`/settings?tab=git&setup=github&code=good-code${query}`)

    await expect(page.getByText(/GitHub App not connected/)).toBeVisible()
    expect(github.calls).not.toContain(convert)
    expect(page.url()).not.toContain("code=")
  })
}

// #314
test("accepts the state it sent to GitHub, once", async ({ page }) => {
  const github = await mockGitHub(page)
  let sent = ""
  await page.route("https://github.com/**", (route) => {
    sent = new URL(route.request().url()).searchParams.get("state") ?? ""
    return route.fulfill({ contentType: "text/html", body: "GitHub" })
  })
  await page.goto("/settings#git")
  await page.getByRole("button", { name: "More actions for Git" }).click()
  await page.getByRole("menuitem", { name: "Connect Provider" }).click()
  await page
    .getByRole("dialog")
    .getByRole("button", { name: "Personal Account" })
    .click()
  await page.getByRole("dialog").locator("button[type=submit]").click()
  await page.waitForURL("https://github.com/**")
  expect(sent).not.toBe("")

  const back = `/settings?tab=git&setup=github&code=good-code&state=${sent}`
  await page.goto(back)
  await expect(page.getByText(/GitHub App created/)).toBeVisible()
  expect(github.calls.filter((call) => call === convert)).toHaveLength(1)

  await page.goto(back)
  await expect(page.getByText(/GitHub App not connected/)).toBeVisible()
  expect(github.calls.filter((call) => call === convert)).toHaveLength(1)
})

// #399: GitHub adds its own setup_action to the one in the setup URL.
test("a new organization shows up on the return from GitHub", async ({
  page,
}) => {
  const github = await mockGitHub(page)
  github.settings.git_providers = PROVIDERS.slice(0, 1)
  await page.route("**/api/v1/github/installations/sync", (route) => {
    github.settings.git_providers = PROVIDERS
    return route.fulfill({ json: REPOS })
  })
  const response = await page.goto(
    "/settings?tab=git&setup_action=installed&installation_id=2&setup_action=install"
  )
  expect(response?.status()).toBe(200)
  await expect(page.getByText("Repositories are synced")).toBeVisible()
  for (const login of ["acme", "example"]) {
    await expect(
      page.getByRole("link", { name: `Configure ${login} on GitHub` })
    ).toBeVisible()
  }
})

// #399: GitHub's side of the flow, following the manifest it was sent.
test("a new GitHub App is created, installed and changed without a manual step", async ({
  page,
}) => {
  const github = await mockGitHub(page)
  github.settings = { git_providers: [], synced_repos: [] }
  const installUrl = "https://github.com/apps/tako-new/installations/new"
  await page.route("**/api/v1/github/manifest?**", (route) => {
    const base = new URL(route.request().url()).searchParams.get("baseUrl")
    return route.fulfill({
      json: {
        redirect_url: `${base}/settings?tab=git&setup=github`,
        setup_url: `${base}/settings?tab=git&setup_action=installed`,
        setup_on_update: true,
      },
    })
  })
  let converted: unknown
  await page.route("**/api/v1/github/manifest/convert", (route) => {
    converted = route.request().postDataJSON()
    return route.fulfill({ status: 201, json: { connected: true, installUrl } })
  })
  let manifest: Record<string, string> = {}
  let action = "install"
  await page.route("https://github.com/**", (route) => {
    const url = new URL(route.request().url())
    if (url.pathname === "/settings/apps/new") {
      const sent = new URLSearchParams(route.request().postData() ?? "")
      manifest = JSON.parse(sent.get("manifest") ?? "{}")
      const state = url.searchParams.get("state")
      return route.fulfill({
        contentType: "text/html",
        body: `<script>location = ${JSON.stringify(`${manifest.redirect_url}&code=good-code&state=${state}`)}</script>`,
      })
    }
    if (action === "install" || manifest.setup_on_update) {
      github.settings = {
        git_providers: [
          {
            ...PROVIDERS[0],
            installUrl,
            appSettingsUrl: "https://github.com/settings/apps/tako-new",
            setupOnUpdate: true,
          },
        ],
        synced_repos: REPOS,
      }
      return route.fulfill({
        contentType: "text/html",
        body: `<script>location = ${JSON.stringify(`${manifest.setup_url}&installation_id=1&setup_action=${action}`)}</script>`,
      })
    }
    return route.fulfill({ status: 404, body: "stranded on GitHub" })
  })
  const backInTako = async () => {
    await expect(page.getByText("Repositories are synced")).toBeVisible()
    await expect(account(page, "acme")).toBeVisible()
    await expect(page.getByText("Redirect on update")).toHaveCount(0)
    expect(page.url()).toContain("/settings?tab=git")
  }

  await page.goto("/settings#git")
  await page.getByRole("button", { name: "Connect Provider" }).click()
  const dialog = page.getByRole("dialog")
  await dialog.getByRole("button", { name: "Personal Account" }).click()
  await dialog.locator("button[type=submit]").click()
  await backInTako()
  expect(converted).toEqual({ code: "good-code" })
  expect(page.context().pages()).toHaveLength(1)

  // The same organization again: GitHub calls this an update.
  action = "update"
  await page.goto(installUrl)
  await backInTako()
})

// #399
test("an app that may strand the operator on GitHub says what to change, once", async ({
  page,
}) => {
  const github = await mockGitHub(page)
  const appSettingsUrl =
    "https://github.com/organizations/acme/settings/apps/tako-old"
  github.settings.git_providers = PROVIDERS.map((p) => ({
    ...p,
    appSettingsUrl,
  }))
  await page.goto("/settings?tab=git")
  await expect(page.getByText("select Redirect on update")).toBeVisible()
  await expect(
    page.getByText(/^http.*\/settings\?tab=git&setup_action=installed$/)
  ).toBeVisible()
  await expect(
    page.getByRole("link", { name: "Open app settings" })
  ).toHaveAttribute("href", appSettingsUrl)
  await page.getByRole("button", { name: "Dismiss" }).click()
  await expect(page.getByText("select Redirect on update")).toHaveCount(0)
  await page.reload()
  await expect(account(page, "acme")).toBeVisible()
  await expect(page.getByText("select Redirect on update")).toHaveCount(0)

  // Coming back from an update proves the setting is on.
  await page.evaluate(() => localStorage.removeItem("tako_github_return_note"))
  await page.goto(
    "/settings?tab=git&setup_action=installed&installation_id=1&setup_action=update"
  )
  await expect(page.getByText("Repositories are synced")).toBeVisible()
  await expect(page.getByText("select Redirect on update")).toHaveCount(0)
})

// #399: accounts stored before the upgrade carry no link to the settings of the app.
test("the note shows up right after an upgrade, without a click", async ({
  page,
}) => {
  const github = await mockGitHub(page)
  await page.route("**/api/v1/github/installations/sync", (route) => {
    github.settings.git_providers = PROVIDERS.map((p) => ({
      ...p,
      appSettingsUrl: "https://github.com/settings/apps/tako-old",
    }))
    return route.fulfill({ json: REPOS })
  })
  await page.goto("/settings?tab=git")
  await expect(
    page.getByRole("link", { name: "Open app settings" })
  ).toBeVisible()
})

test("each account is one line that opens its own settings on GitHub", async ({
  page,
}) => {
  const github = await mockGitHub(page)
  github.settings.git_providers = PROVIDERS.map((provider, index) => ({
    ...provider,
    accountType: index === 0 ? "Organization" : "User",
  }))
  await page.goto("/settings#git")
  await expect(
    page.getByRole("link", { name: "Configure acme on GitHub" })
  ).toHaveAttribute(
    "href",
    "https://github.com/organizations/acme/settings/installations/1"
  )
  await expect(
    page.getByRole("link", { name: "Configure example on GitHub" })
  ).toHaveAttribute("href", "https://github.com/settings/installations/2")
  await expect(page.getByRole("button", { name: "Disconnect" })).toHaveCount(0)
})
