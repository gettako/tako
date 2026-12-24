import { expect, test, type Page } from "@playwright/test"

import { mockApi, MOCK_NODE } from "./fixtures/mock-api"

type Body = { latitude?: number; longitude?: number; city?: string }

// Serves the node with whatever location the last PUT set, so the page
// reloads the saved position the way the real server would.
async function serveNode(page: Page) {
  let location: Body | undefined
  let label = ""
  const puts: Body[] = []
  let deletes = 0

  const node = () => ({
    ...MOCK_NODE,
    ...(label ? { label } : {}),
    ...(location ? { location } : {}),
  })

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
      const body = req.postDataJSON() as Body
      puts.push(body)
      label = body.city ?? ""
      if (body.latitude !== undefined) location = body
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
  test("label and position are edited in a dialog from the page header", async ({
    page,
  }) => {
    await mockApi(page, { authenticated: true })
    const sent = await serveNode(page)

    await page.goto(`/nodes/${MOCK_NODE.id}`)
    // Nothing about the position sits on the page itself.
    await expect(page.getByText("Map location")).toHaveCount(0)

    const open = async () => {
      await page
        .getByRole("button", { name: /Edit label and location/ })
        .click()
      return page.getByRole("dialog")
    }

    let dialog = await open()
    await dialog.getByLabel("Latitude").fill("95")
    await dialog.getByLabel("Longitude").fill("113.9213")
    await dialog.getByRole("button", { name: "Save" }).click()
    await expect(dialog.getByText("Must be between -90 and 90")).toBeVisible()
    expect(sent.puts).toHaveLength(0)

    await dialog.getByLabel("Latitude").fill("-2.2136")
    await dialog.getByLabel("Label on the map").fill("Palangka Raya")
    await dialog.getByRole("button", { name: "Save" }).click()
    await expect(dialog).toBeHidden()
    expect(sent.puts).toEqual([
      { latitude: -2.2136, longitude: 113.9213, city: "Palangka Raya" },
    ])

    // Label only: the position fields are cleared, so only the label is sent.
    dialog = await open()
    const reset = page.getByRole("dialog", { name: /^Reset the location/ })
    await dialog.getByRole("button", { name: "Reset to automatic" }).click()
    await reset.getByRole("button", { name: "Cancel" }).click()
    await expect(reset).toBeHidden()
    await expect(dialog.getByLabel("Latitude")).toHaveValue("-2.2136")
    expect(sent.deletes()).toBe(0)
    await dialog.getByRole("button", { name: "Reset to automatic" }).click()
    await reset.getByRole("button", { name: "Reset location" }).click()
    await expect(reset).toBeHidden()
    await expect(dialog).toBeHidden()
    expect(sent.deletes()).toBe(1)

    dialog = await open()
    await dialog.getByLabel("Label on the map").fill("Rack 3")
    await dialog.getByRole("button", { name: "Save" }).click()
    await expect(dialog).toBeHidden()
    expect(sent.puts.at(-1)).toEqual({ city: "Rack 3" })
  })

  test("clicking the map picker fills the coordinates", async ({ page }) => {
    await mockApi(page, { authenticated: true })
    await serveNode(page)

    await page.goto(`/nodes/${MOCK_NODE.id}`)
    await page.getByRole("button", { name: /Edit label and location/ }).click()
    const dialog = page.getByRole("dialog")

    const picker = dialog.getByRole("button", { name: /Pick a position/ })
    const box = (await picker.boundingBox())!
    await page.mouse.click(box.x + box.width * 0.83, box.y + box.height * 0.55)
    const lat = Number(await dialog.getByLabel("Latitude").inputValue())
    const lng = Number(await dialog.getByLabel("Longitude").inputValue())
    expect(lat).toBeGreaterThan(-15)
    expect(lat).toBeLessThan(15)
    expect(lng).toBeGreaterThan(95)
    expect(lng).toBeLessThan(135)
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
