import { expect, test } from "@playwright/test"

import { mockApi } from "./fixtures/mock-api"

const snapshot = (id: string, extra: object) => ({
  id,
  filename: `tako-cluster-snapshot-${id}.tar.gz`,
  sizeBytes: 5 * 1024 * 1024,
  sizeMb: 5,
  checksum: "sha256:abcdef0123456789",
  status: "completed",
  createdAt: "2026-12-20T02:00:00Z",
  ...extra,
})

test("pins, downloads and deletes cluster snapshots", async ({ page }) => {
  await mockApi(page, { authenticated: true })
  let snapshots = [
    snapshot("new", {
      origin: "scheduled",
      locations: ["local"],
      s3Error: "s3 response 403",
      locked: "It is the newest snapshot. Take another one first.",
    }),
    snapshot("old", { origin: "manual", locations: ["local", "s3"] }),
  ]
  await page.route("**/api/v1/backups/snapshots", (route) =>
    route.fulfill({ json: snapshots })
  )
  let refuse = true
  await page.route("**/api/v1/backups/snapshots/old", (route) => {
    if (route.request().method() === "PATCH") {
      Object.assign(snapshots[1], route.request().postDataJSON())
      return route.fulfill({ json: snapshots[1] })
    }
    if (refuse) {
      refuse = false
      return route.fulfill({
        status: 502,
        json: { error: "Not fully deleted: the S3 copy could not be deleted" },
      })
    }
    snapshots = snapshots.slice(0, 1)
    return route.fulfill({ status: 204 })
  })

  await page.goto("/settings#backups")
  await expect(
    page.getByText("2 snapshots, 10 MB in total. Kept for 30 days.")
  ).toBeVisible()
  const oldRow = page.getByRole("row", { name: /snapshot-old/ })
  const newRow = page.getByRole("row", { name: /snapshot-new/ })
  await expect(oldRow).toContainText("Manual")
  await expect(oldRow).toContainText("This server and S3")
  await expect(newRow).toContainText("S3 upload failed")
  await expect(newRow.getByRole("button", { name: /^Delete/ })).toBeDisabled()

  const pin = oldRow.getByRole("button", { name: /^Pin/ })
  await pin.click()
  await expect(pin).toHaveAttribute("aria-pressed", "true")

  await oldRow.getByRole("button", { name: /^Download/ }).click()
  await expect(
    page.getByRole("link", { name: "Download 5 MB" })
  ).toHaveAttribute("href", "/api/v1/backups/snapshots/old/download")
  await page.getByRole("button", { name: "Cancel" }).click()

  await oldRow.getByRole("button", { name: /^Delete/ }).click()
  const dialog = page.getByRole("dialog")
  await expect(dialog).toContainText("tako-cluster-snapshot-old.tar.gz")
  await dialog.getByRole("button", { name: "Delete Snapshot" }).click()
  await expect(dialog.getByRole("alert")).toContainText("the S3 copy")
  await dialog.getByRole("button", { name: "Delete Snapshot" }).click()
  await expect(dialog).toBeHidden()
  await expect(oldRow).toHaveCount(0)
})

test("saves the public recipient and asks for a private key at restore", async ({
  page,
}) => {
  await mockApi(page, { authenticated: true })
  const identity = "test-only-private-key"
  const recipient = "test-only-public-recipient"
  const filename = "tako-cluster-snapshot-new.tar.gz.age"
  let savedRecipient = ""
  await page.route("**/api/v1/backups/snapshot-encryption", async (route) => {
    if (route.request().method() === "PUT") {
      expect(route.request().postDataJSON()).toEqual({ recipient })
      savedRecipient = recipient
    }
    await route.fulfill({ json: { recipient: savedRecipient } })
  })
  await page.route("**/api/v1/backups/snapshot-encryption/key", (route) =>
    route.fulfill({ json: { identity, recipient } })
  )
  await page.route("**/api/v1/backups/snapshots", (route) =>
    route.fulfill({
      json: [
        snapshot("new", { filename, encrypted: true, locations: ["local"] }),
      ],
    })
  )
  await page.route("**/api/v1/backups/restore", async (route) => {
    expect(route.request().postDataJSON()).toEqual({
      snapshotId: "new",
      identity,
    })
    await route.fulfill({ json: { ok: true } })
  })

  await page.goto("/settings#backups")
  const panel = page.getByRole("region", { name: "Snapshot encryption" })
  await panel.getByRole("button", { name: "Generate Private Key" }).click()
  await expect(panel.getByLabel("Private key")).toHaveValue(identity)
  const enable = panel.getByRole("button", { name: "Turn On Encryption" })
  await expect(enable).toBeDisabled()
  await panel.getByLabel("I saved this key outside the cluster").check()
  await enable.click()
  await expect(
    panel.getByText("On for new cluster snapshots", { exact: false })
  ).toBeVisible()
  await expect(panel.getByLabel("Private key")).toHaveCount(0)

  const row = page.getByRole("row", { name: /snapshot-new/ })
  await expect(row).toContainText("Encrypted")
  await row.getByRole("button", { name: /^Restore/ }).click()
  const dialog = page.getByRole("dialog")
  await dialog.getByRole("textbox", { name: /Type RESTORE/ }).fill("RESTORE")
  const restore = dialog.getByRole("button", { name: "Confirm Restore" })
  await expect(restore).toBeDisabled()
  await dialog.getByLabel("Snapshot private key").fill(identity)
  await restore.click()
  await expect(dialog).toBeHidden()
})
