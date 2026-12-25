import { expect, test, type Page, type WebSocketRoute } from "@playwright/test"

import { mockApi, MOCK_PROJECT, MOCK_SERVICE } from "./fixtures/mock-api"

type Received = { bytes: string; control: Record<string, unknown>[] }

/** Plays the server's side of the terminal socket and opens the tab. */
async function openTerminal(
  page: Page,
  onOpen: (ws: WebSocketRoute, attempt: number, url: URL) => void
) {
  const received: Received = { bytes: "", control: [] }
  let attempt = 0
  await mockApi(page, { authenticated: true })
  await page.routeWebSocket(/\/terminal\?/, (ws) => {
    ws.onMessage((message) => {
      if (typeof message === "string")
        received.control.push(JSON.parse(message))
      else received.bytes += message.toString("latin1")
    })
    onOpen(ws, ++attempt, new URL(ws.url()))
  })
  await page.goto(`/projects/${MOCK_PROJECT.id}/services/${MOCK_SERVICE.id}`)
  await page.getByRole("button", { name: "Terminal", exact: true }).click()
  return received
}

const ready = JSON.stringify({ type: "ready" })

test("passes every key to the shell and draws what it answers", async ({
  page,
}) => {
  let socket: WebSocketRoute | undefined
  let size: URLSearchParams | undefined
  // Left over from an earlier version.
  await page.addInitScript(() => localStorage.setItem("tako_token", "session"))
  const received = await openTerminal(page, (ws, _, url) => {
    socket = ws
    size = url.searchParams
    ws.send(ready)
    ws.send(Buffer.from("\x1b[32m/app #\x1b[0m "))
  })
  const screen = page.locator(".xterm-rows")
  await expect(screen).toContainText("/app #")
  await expect(page.getByText("Connected", { exact: true })).toBeVisible()
  expect(Number(size?.get("cols"))).toBeGreaterThan(40)
  // #417: the URL is logged, so it carries a ticket and never the session.
  expect(size?.get("ticket")).toBe("one-time")
  expect(size?.has("token")).toBe(false)
  expect(await page.evaluate(() => localStorage.getItem("tako_token"))).toBe(
    null
  )

  // Focus is already in the terminal, and Tab stays there for completion.
  await page.keyboard.type("ls /et")
  await page.keyboard.press("Tab")
  await page.keyboard.press("ArrowUp")
  await page.keyboard.press("Control+c")
  await expect.poll(() => received.bytes).toBe("ls /et\t\x1b[A\x03")

  socket?.send(Buffer.from("héllo"))
  await expect(screen).toContainText("héllo")
  const acked = () =>
    received.control
      .filter((m) => m.type === "ack")
      .reduce((sum, m) => sum + Number(m.bytes), 0)
  await expect.poll(acked).toBe(16 + 6)

  // Escape belongs to the program in the terminal, so it must not leave full screen.
  await page.getByRole("button", { name: "Full screen" }).click()
  await expect
    .poll(() => received.control.some((m) => m.type === "resize"))
    .toBe(true)
  await page.locator(".xterm").click()
  await page.keyboard.press("Escape")
  await expect(
    page.getByRole("button", { name: "Exit full screen" })
  ).toBeVisible()
  await expect.poll(() => received.bytes.endsWith("\x1b")).toBe(true)
})

test("says why the terminal could not be opened", async ({ page }) => {
  await mockApi(page, { authenticated: true })
  await page.route("**/terminal/ticket", (route) =>
    route.fulfill({
      status: 403,
      json: { error: "Forbidden: administrator privileges required" },
    })
  )
  await page.goto(`/projects/${MOCK_PROJECT.id}/services/${MOCK_SERVICE.id}`)
  await page.getByRole("button", { name: "Terminal", exact: true }).click()
  await expect(
    page.getByText(/administrator privileges required/)
  ).toBeVisible()
})

test("says how a session ended and starts a new one", async ({ page }) => {
  await openTerminal(page, (ws, attempt) => {
    if (attempt === 1) {
      ws.send(JSON.stringify({ type: "error", message: "the node is offline" }))
      ws.close()
    } else if (attempt === 2) {
      ws.send(ready)
      ws.send(JSON.stringify({ type: "exit", code: 3 }))
      ws.close()
    } else {
      ws.send(ready)
    }
  })
  const reconnect = page.getByRole("button", { name: "Reconnect" })
  await expect(page.getByText("the node is offline")).toBeVisible()
  await reconnect.click()
  await expect(page.getByText("ended with exit code 3")).toBeVisible()
  await reconnect.click()
  await expect(page.getByText("Connected", { exact: true })).toBeVisible()
  await expect(reconnect).toHaveCount(0)
})
