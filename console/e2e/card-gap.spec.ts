import { expect, test, type Page } from "@playwright/test"

import {
  mockApi,
  MOCK_NODE,
  MOCK_PROJECT,
  MOCK_SERVICE,
} from "./fixtures/mock-api"

const GAP = 24
const service = `/projects/${MOCK_PROJECT.id}/services/${MOCK_SERVICE.id}`

/** The space from each outer card to the nearest one beside it and below it. */
function cardGaps(page: Page) {
  return page.evaluate(() => {
    const panel = ".border.border-border:is(.bg-card, .bg-border)"
    const cards = [
      ...document.querySelectorAll<HTMLElement>(
        `main :is(div, section, aside, nav, article, ul, form)${panel}:not(.absolute, [role="menu"], :is(${panel}, [role="dialog"], [data-slot]) *)`
      ),
    ]
      .map((el) => el.getBoundingClientRect())
      .filter((box) => box.width > 0)
    const beside: number[] = []
    const below: number[] = []
    for (const a of cards) {
      const x = cards
        .filter(
          (b) => b.left >= a.right && b.top < a.bottom && b.bottom > a.top
        )
        .map((b) => Math.round(b.left - a.right))
      const y = cards
        .filter(
          (b) => b.top >= a.bottom && b.left < a.right && b.right > a.left
        )
        .map((b) => Math.round(b.top - a.bottom))
      if (x.length > 0) beside.push(Math.min(...x))
      if (y.length > 0) below.push(Math.min(...y))
    }
    return { cards: cards.length, beside, below }
  })
}

for (const width of [1280, 375]) {
  test(`cards keep one gap on every page at ${width}px`, async ({ page }) => {
    test.setTimeout(90_000)
    await page.setViewportSize({ width, height: 900 })
    await page.emulateMedia({ reducedMotion: "reduce" })
    await mockApi(page, { authenticated: true })
    const four = <T extends { id: string; name: string }>(item: T) =>
      [1, 2, 3, 4].map((n) =>
        n === 1 ? item : { ...item, id: `${item.id}-${n}`, name: `item-${n}` }
      )
    const nodes = four(MOCK_NODE)
    await page.route("**/api/v1/nodes", (r) => r.fulfill({ json: nodes }))
    await page.route("**/api/v1/events/nodes", (r) =>
      r.fulfill({
        contentType: "text/event-stream",
        body: `event: snapshot\ndata: ${JSON.stringify(nodes)}\n\n`,
      })
    )
    await page.route("**/api/v1/projects", (r) =>
      r.fulfill({ json: four(MOCK_PROJECT) })
    )
    await page.route("**/api/v1/services", (r) =>
      r.fulfill({ json: four(MOCK_SERVICE) })
    )

    await page.route("**/api/v1/deployments?*", (r) => r.fulfill({ json: [] }))

    // A heading or a shorter neighbor leaves more room below a card, never less. The poll waits
    // for the cards to settle.
    const measure = (where: string) =>
      expect
        .poll(
          async () => {
            const { cards, beside, below } = await cardGaps(page)
            return {
              found: cards > 1,
              beside: beside.filter((gap) => gap !== GAP),
              below: below.filter((gap) => gap < GAP),
            }
          },
          { message: where }
        )
        .toEqual({ found: true, beside: [], below: [] })

    for (const path of [
      "/dashboard",
      "/projects",
      `/projects/${MOCK_PROJECT.id}`,
      "/monitor",
      "/deployments",
      service,
      `${service}?tab=settings`,
      "/settings#backups",
      "/settings#domain",
      "/settings#notifications",
      "/profile?tab=security",
    ]) {
      await page.goto(path)
      await measure(path)
    }

    const empty = page
      .getByRole("heading", { name: "No S3 Storage Buckets Configured" })
      .locator("..")
    await page.goto("/settings#storage")
    await expect(empty).toHaveCSS("border-top-width", "1px")
    await measure("no buckets")

    await page.route("**/api/v1/settings", (r) =>
      r.fulfill({
        json: {
          s3_buckets: ["first", "second"].map((id) => ({
            id,
            name: id,
            endpoint: "https://s3.example.com",
            bucket: id,
            region: "auto",
            accessKeyId: "example",
            secretAccessKey: "********",
            forcePathStyle: false,
            isDefault: id === "first",
          })),
        },
      })
    )
    await page.reload()
    await expect(page.getByRole("heading", { name: "second" })).toBeVisible()
    await measure("two buckets")

    await page.goto("/nodes")
    await page
      .getByRole("button", { name: "Grid", exact: false })
      .first()
      .click()
    await measure("/nodes")

    await page.goto(`/nodes/${MOCK_NODE.id}`)
    await expect(page.getByRole("heading", { name: "Memory" })).toBeVisible()
    await measure("node metrics")
    await page.getByRole("button", { name: "Traefik Config" }).click()
    await expect(page.getByText("Files Explorer")).toBeVisible()
    await measure("node traefik")
  })
}
