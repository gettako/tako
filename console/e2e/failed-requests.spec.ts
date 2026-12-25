import { expect, test, type Page, type Route } from "@playwright/test"

import {
  mockApi,
  MOCK_NODE,
  MOCK_PROJECT,
  MOCK_SERVICE,
  MOCK_USER,
} from "./fixtures/mock-api"

const servicePage = `/projects/${MOCK_PROJECT.id}/services/${MOCK_SERVICE.id}`
const REASON = "database is locked"

const alert = (page: Page, text: string) =>
  page.getByRole("alert").getByText(text)

const refuse = (route: Route) =>
  route.fulfill({ status: 500, json: { error: REASON } })

/** Answers 500 to one method of a URL until `recover` is called. */
async function failOn(page: Page, method: string, url: string) {
  let failing = true
  await page.route(url, (route) =>
    failing && route.request().method() === method
      ? refuse(route)
      : route.fallback()
  )
  return () => {
    failing = false
  }
}

const member = {
  ...MOCK_USER,
  id: "user-2",
  name: "Robin",
  email: "robin@example.com",
  role: "member",
}
const invite = {
  id: "inv-1",
  email: "sam@example.com",
  role: "member",
  token: "inv_example",
  expiresAt: "2026-02-01T00:00:00Z",
  createdAt: "2026-01-01T00:00:00Z",
}
const registry = {
  id: "reg-1",
  name: "Team registry",
  serverUrl: "registry.example.com",
  username: "deployer",
  createdAt: "2026-01-01T00:00:00Z",
}
const snapshot = {
  id: "snap-1",
  filename: "tako-snapshot-1.tar.gz",
  sizeBytes: 1024,
  status: "success",
  createdAt: "2026-01-01T00:00:00Z",
  locations: ["local"],
}
const passkey = {
  id: "pk-1",
  name: "Laptop",
  createdAt: "2026-01-01T00:00:00Z",
}

async function answer(page: Page, url: string, json: unknown) {
  await page.route(url, (route) =>
    route.request().method() === "GET"
      ? route.fulfill({ json })
      : route.fallback()
  )
}

test.beforeEach(async ({ page }) => {
  await mockApi(page)
})

// #324: a list that could not be read looked like a list with nothing in it.
for (const list of [
  {
    what: "team members",
    path: "/settings#users",
    url: "**/api/v1/auth/users",
    empty: null,
    ok: MOCK_USER.email,
  },
  {
    what: "registries",
    path: "/settings#registries",
    url: "**/api/v1/registries",
    empty: "No private registries configured",
    ok: "No private registries configured",
  },
  {
    what: "snapshots",
    path: "/settings#backups",
    url: "**/api/v1/backups/snapshots",
    empty: "No backup snapshots found",
    ok: "No backup snapshots found",
  },
  {
    what: "sessions",
    path: "/profile",
    tab: /Sessions/,
    url: "**/api/v1/auth/sessions",
    empty: "0 Active",
    ok: "0 Active",
  },
  {
    what: "passkeys",
    path: "/profile",
    tab: /Security/,
    url: "**/api/v1/auth/passkeys",
    empty: "No Passkeys Registered",
    ok: "No Passkeys Registered",
  },
  {
    what: "cron jobs",
    path: servicePage,
    tab: "Cron Jobs",
    url: "**/api/v1/services/*/crons",
    empty: "No cron jobs configured",
    ok: "No cron jobs configured",
  },
]) {
  test(`${list.what} that cannot be loaded are not shown as none`, async ({
    page,
  }) => {
    if (list.what === "cron jobs") await answer(page, list.url, [])
    const recover = await failOn(page, "GET", list.url)
    await page.goto(list.path)
    if (list.tab) {
      await page.getByRole("button", { name: list.tab }).first().click()
    }
    await expect(
      alert(page, `Could not load ${list.what}: ${REASON}`)
    ).toBeVisible()
    if (list.empty) await expect(page.getByText(list.empty)).toHaveCount(0)

    recover()
    await page.getByRole("button", { name: "Retry" }).click()
    await expect(page.getByText(list.ok).first()).toBeVisible()
    await expect(page.getByText("Could not load")).toHaveCount(0)
  })
}

test("the settings overview does not count a list that failed as empty", async ({
  page,
}) => {
  await failOn(page, "GET", "**/api/v1/backups/snapshots")
  await page.goto("/settings")
  await expect(
    page.getByRole("button", { name: "Last snapshot Could not load" })
  ).toBeVisible()
  await expect(page.getByText("None yet")).toHaveCount(0)
})

test("the settings overview does not call unread invites none", async ({
  page,
}) => {
  await failOn(page, "GET", "**/api/v1/settings")
  await page.goto("/settings")
  await expect(
    page.getByRole("button", { name: "Team Could not load" })
  ).toBeVisible()
})

// #325: the plan came from the console, not from the server.
test("a service without a backup plan shows no plan", async ({ page }) => {
  await page.goto(servicePage)
  await page.getByRole("button", { name: "Service Settings" }).click()
  await page.getByRole("button", { name: /Backups & S3 Storage/ }).click()
  await expect(page.getByText("No backup plans configured")).toBeVisible()
  await expect(page.getByText("Database Backup", { exact: true })).toHaveCount(
    0
  )
})

test("backup plans that cannot be loaded cannot be overwritten", async ({
  page,
}) => {
  await failOn(page, "GET", "**/api/v1/services/*/backup")
  await page.goto(servicePage)
  await page.getByRole("button", { name: "Service Settings" }).click()
  await page.getByRole("button", { name: /Backups & S3 Storage/ }).click()
  await expect(
    alert(page, `Could not load backup plans: ${REASON}`)
  ).toBeVisible()
  await expect(page.getByText("No backup plans configured")).toHaveCount(0)
  await expect(
    page.getByRole("button", { name: "Add Backup Plan" })
  ).toBeDisabled()
})

// #326: "Saved" was shown before the server answered.
for (const form of [
  {
    path: "/settings#notifications",
    url: "**/api/v1/settings/platform_settings",
    save: "Save Notification Settings",
    saved: "Notification Settings Saved",
  },
  {
    path: "/settings#backups",
    url: "**/api/v1/settings/backup_schedule",
    save: "Save Snapshot Schedule",
    saved: "Schedule Saved",
  },
  {
    path: "/profile",
    url: "**/api/v1/auth/profile",
    save: "Save Profile Changes",
    saved: "Changes Saved",
  },
]) {
  test(`${form.save} says saved only once the server has it`, async ({
    page,
  }) => {
    await page.route("**/api/v1/settings/*", (route) =>
      route.request().method() === "PUT"
        ? route.fulfill({ json: { status: "ok" } })
        : route.fallback()
    )
    await page.route("**/api/v1/auth/profile", (route) =>
      route.fulfill({ json: MOCK_USER })
    )
    const recover = await failOn(page, "PUT", form.url)
    await page.goto(form.path)
    await page.getByRole("button", { name: form.save }).click()
    await expect(alert(page, REASON)).toBeVisible()
    await expect(page.getByText(form.saved)).toHaveCount(0)

    recover()
    await page.getByRole("button", { name: form.save }).click()
    await expect(page.getByText(form.saved)).toBeVisible()
    await expect(page.getByText(REASON)).toHaveCount(0)
  })
}

// #330: the dialog closed and nothing said the request had failed.
test("a registry that was not added keeps its form", async ({ page }) => {
  await failOn(page, "POST", "**/api/v1/registries")
  await page.goto("/settings#registries")
  await page.getByRole("button", { name: "Connect Registry" }).click()
  const dialog = page.getByRole("dialog")
  await dialog.getByRole("button", { name: "ghcr.io (GitHub)" }).click()
  await dialog.getByPlaceholder("e.g. octocat or deployer").fill("deployer")
  await dialog.getByPlaceholder("••••••••••••••••").fill("example")
  await dialog.getByRole("button", { name: "Connect Registry" }).click()
  await expect(dialog.getByRole("alert").getByText(REASON)).toBeVisible()
  await expect(dialog.getByPlaceholder("e.g. octocat or deployer")).toHaveValue(
    "deployer"
  )
})

test("a registry that was not deleted keeps its dialog", async ({ page }) => {
  await answer(page, "**/api/v1/registries", [registry])
  await failOn(page, "DELETE", "**/api/v1/registries/*")
  await page.goto("/settings#registries")
  await page.getByTitle("Delete Registry").click()
  const dialog = page.getByRole("dialog")
  await dialog.getByRole("button", { name: "Confirm Delete" }).click()
  await expect(dialog.getByRole("alert").getByText(REASON)).toBeVisible()
  await dialog.getByRole("button", { name: "Cancel" }).click()

  // The next dialog must not start with the old error.
  await page.getByTitle("Delete Registry").click()
  await expect(dialog).toBeVisible()
  await expect(dialog.getByText(REASON)).toHaveCount(0)
})

test("a user that was not removed keeps the dialog", async ({ page }) => {
  await answer(page, "**/api/v1/auth/users", [MOCK_USER, member])
  await failOn(page, "DELETE", "**/api/v1/auth/users/*")
  await page.goto("/settings#users")
  await page.getByTitle("Deactivate user").click()
  const dialog = page.getByRole("dialog")
  await dialog.getByRole("button", { name: "Confirm Deactivation" }).click()
  await expect(dialog.getByRole("alert").getByText(REASON)).toBeVisible()
})

test("a role that was not changed says so", async ({ page }) => {
  await answer(page, "**/api/v1/auth/users", [MOCK_USER, member])
  await failOn(page, "PUT", "**/api/v1/auth/users/*/role")
  await page.goto("/settings#users")
  await page.getByRole("combobox", { name: "Assigned Role" }).click()
  await page.getByRole("option", { name: /Admin/ }).click()
  await expect(
    alert(page, `Could not change the role: ${REASON}`)
  ).toBeVisible()
})

test("a passkey that was not removed keeps the dialog", async ({ page }) => {
  await answer(page, "**/api/v1/auth/passkeys", [passkey])
  await failOn(page, "DELETE", "**/api/v1/auth/passkeys/*")
  await page.goto("/profile")
  await page
    .getByRole("button", { name: /Security/ })
    .first()
    .click()
  await page.getByRole("button", { name: "Remove passkey Laptop" }).click()
  const dialog = page.getByRole("dialog")
  await dialog.getByRole("button", { name: "Remove Passkey" }).click()
  await expect(dialog.getByRole("alert").getByText(REASON)).toBeVisible()
})

// #352: a failed read counted as "no invites", and that was written back.
test("invites are not rewritten when they cannot be read", async ({ page }) => {
  await answer(page, "**/api/v1/settings", { user_invites: [invite] })
  const writes: string[] = []
  await page.route("**/api/v1/settings/user_invites", (route) => {
    writes.push(route.request().postData() ?? "")
    return route.fulfill({ json: {} })
  })
  await page.goto("/settings#users")
  await expect(page.getByText(invite.email)).toBeVisible()
  await failOn(page, "GET", "**/api/v1/settings")

  await page.getByRole("button", { name: "Revoke" }).click()
  await page.getByRole("button", { name: "Revoke invite" }).click()
  await expect(
    alert(page, `Could not revoke the invite: ${REASON}`)
  ).toBeVisible()

  await page.getByRole("button", { name: "Invite Member" }).click()
  const dialog = page.getByRole("dialog")
  await dialog.getByRole("textbox").first().fill("kim@example.com")
  await dialog.getByRole("button", { name: /Generate/ }).click()
  await expect(dialog.getByRole("alert").getByText(REASON)).toBeVisible()
  expect(writes).toEqual([])
})

// #331: these actions failed without a word.
test("a deploy that did not start says so", async ({ page }) => {
  await failOn(page, "POST", "**/api/v1/services/*/deploy")
  const message = `Could not deploy ${MOCK_SERVICE.name}: ${REASON}`

  await page.goto(servicePage)
  await page.getByRole("button", { name: "Deploy Now" }).click()
  await expect(alert(page, message)).toBeVisible()

  for (const view of ["grid", "table"]) {
    await page.goto(`/projects/${MOCK_PROJECT.id}`)
    await page.evaluate(
      (mode) => localStorage.setItem("tako_view_mode_services", mode),
      view
    )
    await page.reload()
    await page
      .getByRole("button", { name: /^Deploy/ })
      .last()
      .click()
    await expect(alert(page, message)).toBeVisible()
  }
})

test("node actions that failed say so", async ({ page }) => {
  await failOn(page, "POST", `**/api/v1/nodes/${MOCK_NODE.id}/**`)
  await failOn(page, "POST", "**/api/v1/system/ota")
  await answer(page, "**/api/v1/system/version", {
    currentVersion: "v0.6.0",
    latestVersion: "v0.6.1",
    updateAvailable: true,
  })
  await page.goto(`/nodes/${MOCK_NODE.id}`)
  for (const [item, message] of [
    ["Update agent", "Could not update the agent"],
    ["Prune Docker Cache", "Could not prune the Docker cache"],
  ]) {
    if (item === "Update agent") {
      await page.getByRole("button", { name: "Actions" }).click()
      await page.getByRole("menuitem", { name: item }).click()
    } else await page.getByRole("button", { name: item }).click()
    await page
      .getByRole("dialog")
      .getByRole("button", { name: /^(Update|Prune)$/ })
      .click()
    await expect(alert(page, `${message}: ${REASON}`)).toBeVisible()
  }
})

test("a snapshot or restore that failed says so", async ({ page }) => {
  await answer(page, "**/api/v1/backups/snapshots", [snapshot])
  await failOn(page, "POST", "**/api/v1/backups/*")
  await page.goto("/settings#backups")
  await page.getByRole("button", { name: "Create Snapshot Now" }).click()
  await expect(
    alert(page, `Could not create a snapshot: ${REASON}`)
  ).toBeVisible()

  await page.getByRole("button", { name: "Restore", exact: true }).click()
  const dialog = page.getByRole("dialog")
  // #436: the dialog did not say what a restore leaves out.
  for (const text of [
    "passkeys are not in a snapshot",
    "Everyone is signed out",
  ])
    await expect(dialog.getByText(text)).toBeVisible()
  await dialog.getByRole("textbox").fill("RESTORE")
  await dialog.getByRole("button", { name: /Restore/ }).click()
  await expect(dialog.getByRole("alert").getByText(REASON)).toBeVisible()
})

test("a Traefik update that failed says so", async ({ page }) => {
  await failOn(page, "POST", "**/api/v1/system/update")
  await page.goto("/settings")
  await page.getByRole("button", { name: "Update Tako" }).click()
  const dialog = page.getByRole("dialog")
  await dialog.getByRole("button", { name: /^Traefik/ }).click()
  await dialog.getByRole("button", { name: "Start Update" }).click()
  await expect(dialog.getByRole("alert").getByText(REASON)).toBeVisible()
  await expect(dialog.getByText("Update started")).toHaveCount(0)
})

// #324: a failed read looked like a service without load and a cluster without traffic.
test("service metrics that cannot be read are not shown as zero", async ({
  page,
}) => {
  const recover = await failOn(page, "GET", "**/api/v1/services/*/metrics?*")
  await page.goto(servicePage)
  await expect(alert(page, `Could not load metrics: ${REASON}`)).toBeVisible()
  await expect(page.getByText("No metrics recorded yet")).toHaveCount(0)
  await expect(page.getByText(/^peak /)).toHaveCount(0)
  recover()
  await page.getByRole("button", { name: "Retry" }).click()
  await expect(page.getByText(/^peak .*%/)).toBeVisible()
})

test("an access log that cannot be read is not shown as no traffic", async ({
  page,
}) => {
  const recover = await failOn(page, "GET", "**/api/v1/events/access-logs*")
  await page.goto("/live")
  await expect(alert(page, "Could not load the access log.")).toBeVisible()
  await expect(page.getByText("No traffic yet")).toHaveCount(0)
  await expect(page.getByText("Loading access log")).toHaveCount(0)
  recover()
  await expect(page.getByText("No traffic yet")).toBeVisible()
  await expect(page.getByText("Could not load the access log")).toHaveCount(0)
})

// The console made up plans before #325, so a saved one could never be removed.
test("the last backup plan can be removed", async ({ page }) => {
  let plans: object[] = [
    { id: "plan-1", name: "Nightly", enabled: true, cronSchedule: "0 2 * * *" },
  ]
  await page.route("**/api/v1/services/*/backup", (route) => {
    if (route.request().method() === "PUT") {
      plans = route.request().postDataJSON()
    }
    return route.fulfill({ json: plans })
  })
  await page.goto(servicePage)
  await page.getByRole("button", { name: "Service Settings" }).click()
  await page.getByRole("button", { name: /Backups & S3 Storage/ }).click()
  await page.getByTitle("Delete Plan").click()
  await page.getByRole("button", { name: "Delete plan", exact: true }).click()
  await expect(page.getByText("No backup plans configured")).toBeVisible()
  expect(plans).toEqual([])
})

// #382: the schedule was stored with every plan, but the console said there was none.
test("a backup plan shows its schedule and can change it", async ({ page }) => {
  let plans: Record<string, unknown>[] = [
    {
      id: "plan-1",
      name: "Nightly",
      enabled: true,
      cronSchedule: "0 2 * * *",
      retentionDays: 14,
      targetContainer: "tako-app-db",
      databaseType: "postgres",
      destinationBucketId: "",
      prefix: "",
      lastBackupAt: new Date(Date.now() - 7_200_000).toISOString(),
      lastBackupStatus: "failed",
    },
  ]
  await page.route("**/api/v1/services/*/backup", (route) => {
    if (route.request().method() === "PUT") {
      plans = route.request().postDataJSON()
    }
    return route.fulfill({ json: plans })
  })
  await page.goto(servicePage)
  await page.getByRole("button", { name: "Service Settings" }).click()
  await page.getByRole("button", { name: /Backups & S3 Storage/ }).click()
  const row = page.getByRole("row", { name: /Nightly/ })
  await expect(row).toContainText("0 2 * * * UTC, keep 14 days")
  await expect(row).toContainText("Failed, 2h ago")

  await page.getByTitle("Edit Configuration").click()
  await page.getByLabel("Cron Schedule (UTC)").fill("30 4 * * *")
  await page.getByLabel("Keep Backups (days)").fill("3")
  await page.getByLabel("Run on this schedule").uncheck()
  await page.getByRole("button", { name: "Save Backup Plan" }).click()
  await expect(row).toContainText("Off")
  expect(plans[0]).toMatchObject({
    enabled: false,
    cronSchedule: "30 4 * * *",
    retentionDays: 3,
  })
})

// #324: snapshots that are only in an unreadable bucket were missing without a word.
test("an unreadable bucket is named next to the snapshot list", async ({
  page,
}) => {
  const warning =
    "The S3 bucket could not be read, so snapshots that are only there are missing: s3 list response 403"
  let snapshots = [snapshot]
  await page.route("**/api/v1/backups/snapshots", (route) =>
    route.fulfill({ json: snapshots, headers: { "X-Tako-Warning": warning } })
  )
  await page.goto("/settings#backups")
  await expect(alert(page, warning)).toBeVisible()
  await expect(page.getByTitle(snapshot.filename)).toBeVisible()

  snapshots = []
  await page.reload()
  await expect(alert(page, warning)).toBeVisible()
  await expect(page.getByText("No backup snapshots found")).toHaveCount(0)

  await page.goto("/settings")
  const card = page.getByRole("button", { name: "Last snapshot" })
  await expect(card).toContainText("S3 bucket could not be read")
})

const bucket = (id: string, name: string, isDefault: boolean) => ({
  id,
  name,
  endpoint: "https://s3.example.com",
  bucket: id,
  region: "auto",
  accessKeyId: "example",
  secretAccessKey: "********",
  forcePathStyle: false,
  isDefault,
})

// #329: a list the server refused stayed on screen as if it were stored.
test("a backup plan that was not removed stays in the list", async ({
  page,
}) => {
  await answer(page, "**/api/v1/services/*/backup", [
    { id: "plan-1", name: "Nightly", enabled: true, cronSchedule: "0 2 * * *" },
  ])
  await failOn(page, "PUT", "**/api/v1/services/*/backup")
  await page.goto(servicePage)
  await page.getByRole("button", { name: "Service Settings" }).click()
  await page.getByRole("button", { name: /Backups & S3 Storage/ }).click()
  await page.getByTitle("Delete Plan").click()
  await page.getByRole("button", { name: "Delete plan", exact: true }).click()
  await expect(
    alert(page, `Could not remove the backup plan: ${REASON}`)
  ).toBeVisible()
  await expect(page.getByRole("cell", { name: "Nightly" })).toBeVisible()
})

test("a backup plan that was not saved keeps its form", async ({ page }) => {
  await answer(page, "**/api/v1/services/*/backup", [])
  await failOn(page, "PUT", "**/api/v1/services/*/backup")
  await page.goto(servicePage)
  await page.getByRole("button", { name: "Service Settings" }).click()
  await page.getByRole("button", { name: /Backups & S3 Storage/ }).click()
  await page.getByRole("button", { name: "Add Backup Plan" }).click()
  await page.getByRole("button", { name: "Save Backup Plan" }).click()
  const dialog = page.getByRole("dialog")
  await expect(
    dialog.getByText(`Could not save the backup plan: ${REASON}`)
  ).toBeVisible()
  await dialog.getByRole("button", { name: "Cancel" }).click()
  await expect(page.getByText("No backup plans configured")).toBeVisible()
})

test("storage buckets that were not saved do not change the list", async ({
  page,
}) => {
  await answer(page, "**/api/v1/settings", {
    s3_buckets: [
      bucket("first", "First bucket", true),
      bucket("second", "Second bucket", false),
    ],
  })
  await failOn(page, "PUT", "**/api/v1/settings/s3_buckets")
  await page.goto("/settings#storage")
  const failed = `Could not save the storage buckets: ${REASON}`
  const names = page.getByRole("heading", { level: 3 })

  await page.getByRole("button", { name: "Set as Default" }).click()
  await expect(alert(page, failed)).toBeVisible()
  await expect(
    page.getByRole("button", { name: "Set as Default" })
  ).toHaveCount(1)

  await page.getByTitle("Remove bucket").first().click()
  const dialog = page.getByRole("dialog")
  await dialog.getByRole("button", { name: "Remove Bucket" }).click()
  await expect(dialog.getByText(failed)).toBeVisible()
  await dialog.getByRole("button", { name: "Cancel" }).click()
  await expect(names.filter({ hasText: "First bucket" })).toBeVisible()
  await expect(names.filter({ hasText: "Second bucket" })).toBeVisible()
  // The bucket that would have become the default did not become it either.
  await expect(
    page.getByRole("button", { name: "Set as Default" })
  ).toHaveCount(1)

  await page.getByRole("button", { name: "Edit" }).first().click()
  await dialog.getByRole("textbox").first().fill("Renamed bucket")
  await dialog.getByRole("button", { name: "Save Bucket Changes" }).click()
  await expect(dialog.getByText(failed)).toBeVisible()
  await dialog.getByRole("button", { name: "Cancel" }).click()
  await expect(page.getByText("Renamed bucket")).toHaveCount(0)
})

test("the placeholder page setting says when it was not saved", async ({
  page,
}) => {
  await failOn(page, "PUT", "**/api/v1/settings/platform_settings")
  await page.goto("/settings#domain")
  const box = page.getByLabel("Show Tako on the page for undeployed domains")
  await box.click()
  await expect(
    alert(page, `Could not save the setting: ${REASON}`)
  ).toBeVisible()
  await expect(box).toBeChecked()
})

// #341: a check that failed kept the badge of the check before it.
test("a failed update check does not keep the up to date badge", async ({
  page,
}) => {
  await failOn(page, "POST", "**/api/v1/system/version/check")
  await page.goto("/settings")
  await expect(page.getByText("Up to date", { exact: true })).toBeVisible()
  await page.getByRole("button", { name: "Check Updates" }).click()
  await expect(
    alert(page, `Could not check for updates: ${REASON}`)
  ).toBeVisible()
  await expect(page.getByText("Up to date", { exact: true })).toHaveCount(0)
  await expect(page.getByText("Update status unknown")).toBeVisible()
  await expect(page.getByText("Tako v0.6.0")).toBeVisible()
})

// #343: the switch stayed as it was and said nothing.
test("visitor countries that were not turned on say so", async ({ page }) => {
  await answer(page, "**/api/v1/ingress/visitor-country", {
    available: true,
    enabled: false,
  })
  await failOn(page, "PUT", "**/api/v1/settings/live_map_settings")
  await page.goto("/live")
  const toggle = page.getByRole("button", { name: /Visitor countries/ })
  await toggle.click()
  await expect(
    alert(page, `Could not change visitor countries: ${REASON}`)
  ).toBeVisible()
  await expect(toggle).toHaveAttribute("aria-pressed", "false")
})
