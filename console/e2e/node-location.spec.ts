import { expect, test, type Page } from "@playwright/test"

import { mockApi, MOCK_NODE } from "./fixtures/mock-api"

type Body = { latitude: number; longitude: number; city?: string }

// Serves the node with whatever location the last PUT set, so the page
// reloads the saved position the way the real server would.
async function serveNode(page: Page) {
  let location: Body | undefined
  const puts: Body[] = []
  let deletes = 0

  const node = () => ({ ...MOCK_NODE, ...(location ? { location } : {}) })

  await page.route(`**/api/v1/nodes/${MOCK_NODE.id}`, (route) =>
    route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify(node()),
    })
  )
  await page.route("**/api/v1/nodes", (route) =>
    route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify([node()]),
    })
  )
  await page.route(`**/api/v1/nodes/${MOCK_NODE.id}/location`, (route, req) => {
    if (req.method() === "PUT") {
      location = req.postDataJSON() as Body
      puts.push(location)
    } else if (req.method() === "DELETE") {
      location = undefined
      deletes++
    }
    return route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify(node()),
    })
  })
  await page.route("**/api/v1/events/nodes", (route) =>
    route.fulfill({
      status: 200,
      contentType: "text/event-stream",
      body: `event: snapshot\ndata: ${JSON.stringify([node()])}\n\n`,
    })
  )
  return { puts, deletes: () => deletes }
}

test.describe("Node map location", () => {
  test("starts unplaced and is saved, validated and removed from the node page", async ({
    page,
  }) => {
    await mockApi(page, { authenticated: true })
    const sent = await serveNode(page)

    await page.goto(`/nodes/${MOCK_NODE.id}`)
    await expect(page.getByText("Not on the map yet")).toBeVisible()

    await page.getByLabel("Latitude").fill("95")
    await page.getByLabel("Longitude").fill("113.9213")
    await page.getByRole("button", { name: "Save location" }).click()
    await expect(page.getByText("Must be between -90 and 90")).toBeVisible()
    expect(sent.puts).toHaveLength(0)

    await page.getByLabel("Latitude").fill("-2.2136")
    await page.getByLabel("City (optional)").fill("Palangka Raya")
    await page.getByRole("button", { name: "Save location" }).click()
    await expect(page.getByText("Shown on the Live map")).toBeVisible()
    expect(sent.puts).toEqual([
      { latitude: -2.2136, longitude: 113.9213, city: "Palangka Raya" },
    ])

    await page.getByRole("button", { name: "Remove from map" }).click()
    await expect(page.getByText("Not on the map yet")).toBeVisible()
    expect(sent.deletes()).toBe(1)
  })

  test("an unplaced node is listed beside the map and placed by clicking it", async ({
    page,
  }) => {
    await mockApi(page, { authenticated: true })
    const sent = await serveNode(page)

    await page.goto("/live")
    await page.getByRole("button", { name: /1 node not on the map/ }).click()

    await page.getByRole("button", { name: /Place/ }).click()
    await expect(page.getByText("Click the map to place")).toBeVisible()

    const map = page
      .locator("img[alt='world map light'], img[alt='world map dark']")
      .first()
    const box = (await map.boundingBox())!
    // Roughly Borneo: 83% across and 55% down the map image.
    await page.mouse.click(box.x + box.width * 0.83, box.y + box.height * 0.55)

    await expect.poll(() => sent.puts.length).toBe(1)
    const placed = sent.puts[0]
    expect(placed.latitude).toBeGreaterThan(-15)
    expect(placed.latitude).toBeLessThan(15)
    expect(placed.longitude).toBeGreaterThan(95)
    expect(placed.longitude).toBeLessThan(135)

    await expect(page.getByText("not on the map")).toHaveCount(0)
    await expect(
      page.getByRole("button", { name: /Node tako-master/ })
    ).toBeVisible()
  })
})
