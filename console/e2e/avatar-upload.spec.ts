import { expect, test } from "@playwright/test"

import { mockApi } from "./fixtures/mock-api"

// 1x1 white JPEG
const JPEG = Buffer.from(
  "/9j/4AAQSkZJRgABAQEASABIAAD/2wBDAP//////////////////////////////////////////////////////////////////////////////////////wgALCAABAAEBAREA/8QAFBABAAAAAAAAAAAAAAAAAAAAAP/aAAgBAQABPxA=",
  "base64"
)

test("uploading an avatar crops it to a small JPEG and shows it", async ({
  page,
}) => {
  await mockApi(page, { authenticated: true })

  let upload: { type: string; size: number } | null = null
  await page.route("**/api/v1/auth/avatar", async (route) => {
    if (route.request().method() !== "PUT") return route.fallback()
    const body = route.request().postDataBuffer()
    upload = {
      type: route.request().headers()["content-type"] ?? "",
      size: body?.length ?? 0,
    }
    return route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify({ avatarUrl: "/api/v1/auth/users/u1/avatar?v=1" }),
    })
  })
  await page.route("**/api/v1/auth/users/*/avatar**", (route) =>
    route.fulfill({ status: 200, contentType: "image/jpeg", body: JPEG })
  )

  await page.goto("/profile")
  // A wide 1200x400 PNG made in the page, so the crop has something to do.
  const png = await page.evaluate(async () => {
    const c = document.createElement("canvas")
    c.width = 1200
    c.height = 400
    const ctx = c.getContext("2d")!
    ctx.fillStyle = "#c7512f"
    ctx.fillRect(0, 0, 1200, 400)
    const blob = await new Promise<Blob>((r) =>
      c.toBlob((b) => r(b!), "image/png")
    )
    return Array.from(new Uint8Array(await blob.arrayBuffer()))
  })
  const chooser = page.waitForEvent("filechooser")
  await page.getByRole("button", { name: "Change profile image" }).click()
  const files = await chooser
  await files.setFiles({
    name: "me.png",
    mimeType: "image/png",
    buffer: Buffer.from(png),
  })

  await expect(page.locator('img[src*="/avatar?v=1"]').first()).toBeVisible()
  expect(upload).not.toBeNull()
  expect(upload!.type).toBe("image/jpeg")
  expect(upload!.size).toBeLessThan(256 * 1024)
  await expect(page.getByRole("button", { name: "Remove" })).toBeVisible()
})
