import { test, expect } from "@playwright/test"
import { mockApi, MOCK_NODE } from "./fixtures/mock-api"
test("code editor gutter and highlighted layer follow the textarea while scrolling", async ({
  page,
}) => {
  await page.setViewportSize({ width: 1440, height: 900 })
  await mockApi(page, { authenticated: true })
  const cfg = Array.from(
    { length: 120 },
    (_, i) => "http:\n  # line " + i + " " + "x".repeat(i % 7 === 0 ? 220 : 10)
  ).join("\n")
  await page.route("**/api/v1/nodes/" + MOCK_NODE.id, (r) =>
    r.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify(MOCK_NODE),
    })
  )
  await page.route(
    "**/api/v1/nodes/" + MOCK_NODE.id + "/traefik/files/traefik.yml",
    (r) =>
      r.fulfill({
        status: 200,
        contentType: "application/json",
        body: JSON.stringify({
          name: "traefik.yml",
          path: "/x",
          size: 1,
          updatedAt: new Date().toISOString(),
          isCustom: false,
          type: "yaml",
          content: cfg,
        }),
      })
  )
  await page.goto("/nodes/" + MOCK_NODE.id)
  await page.getByRole("button", { name: /Traefik/i }).click()
  const sc = page.locator('[data-slot="code-editor-scroll"]').first()
  await expect(sc).toBeVisible()
  await sc.hover()
  await page.mouse.wheel(0, 700)
  await page.mouse.wheel(150, 0)
  await page.waitForTimeout(200)
  const r = await sc.evaluate((el) => {
    const g = el
      .querySelector('[data-slot="code-editor-gutter"]')!
      .getBoundingClientRect()
    const pre = el.querySelector("pre")!.getBoundingClientRect()
    const ta = el.querySelector("textarea")!.getBoundingClientRect()
    return {
      top: el.scrollTop,
      left: el.scrollLeft,
      gTop: g.top,
      preTop: pre.top,
      taTop: ta.top,
      taH: ta.height,
      preH: pre.height,
      gLeft: g.left,
      scLeft: el.getBoundingClientRect().left,
    }
  })
  expect(Math.abs(r.gTop - r.preTop)).toBeLessThan(1)
  expect(Math.abs(r.taTop - r.preTop)).toBeLessThan(1)
  expect(Math.abs(r.taH - r.preH)).toBeLessThan(1)
  expect(r.top).toBeGreaterThan(0)
  expect(r.left).toBeGreaterThan(0)
  expect(Math.abs(r.gLeft - r.scLeft)).toBeLessThan(1)
})
