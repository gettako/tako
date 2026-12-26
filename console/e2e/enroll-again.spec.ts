import { expect, test } from "@playwright/test"

import { mockApi, MOCK_NODE } from "./fixtures/mock-api"

// #489: a token from Connect node belongs to no node, so the machine came back as a new one.
for (const { name, node, offered } of [
  { name: "offline worker", node: { status: "offline" }, offered: true },
  {
    name: "offline worker without Traefik",
    node: { status: "offline", ingressStatus: "disabled" },
    offered: true,
  },
  { name: "online worker", node: { status: "online" }, offered: false },
  {
    name: "offline master",
    node: { status: "offline", role: "leader" },
    offered: false,
  },
]) {
  test(`${name}: ${offered ? "enrolls again as the same node" : "is not enrolled again"}`, async ({
    page,
  }) => {
    await mockApi(page, { authenticated: true })
    const worker = {
      ...MOCK_NODE,
      id: "worker 1",
      name: "tako-worker",
      role: "worker",
      agentConnected: false,
      ...node,
    }
    await page.route("**/api/v1/nodes", (route) =>
      route.fulfill({ json: [MOCK_NODE, worker] })
    )
    await page.route("**/api/v1/nodes/worker%201", (route) =>
      route.fulfill({ json: worker })
    )
    await page.route("**/api/v1/events/nodes", (route) =>
      route.fulfill({
        contentType: "text/event-stream",
        body:
          worker.status === node.status
            ? `event: snapshot\ndata: ${JSON.stringify([MOCK_NODE, worker])}\n\n`
            : "event: node.status_changed\ndata: {}\n\n",
      })
    )
    const asked: string[] = []
    await page.route("**/api/v1/nodes/enroll-token*", (route) => {
      asked.push(new URL(route.request().url()).search)
      return route.fulfill({ json: { token: "tk_1", ca_fingerprint: "ab" } })
    })

    await page.goto("/nodes/worker%201")
    await page.getByRole("button", { name: "Actions" }).click()
    await expect(
      page.getByRole("menuitem", { name: "Drain node" })
    ).toBeVisible()
    const item = page.getByRole("menuitem", { name: "Enroll again" })
    if (!offered) return expect(item).toHaveCount(0)

    await item.click()
    const dialog = page.getByRole("dialog")
    await expect(dialog).toContainText("Enroll tako-worker again")
    await expect(dialog).toContainText("--token 'tk_1'")
    expect(asked).toEqual(["?node_id=worker%201"])
    const flag = expect(dialog)
    await (node.ingressStatus === "disabled" ? flag : flag.not).toContainText(
      "--no-traefik"
    )

    await expect(dialog).toContainText("Waiting for the agent to register")
    worker.status = "online"
    await expect(dialog).toContainText("The node is online again.", {
      timeout: 15000,
    })
  })
}
