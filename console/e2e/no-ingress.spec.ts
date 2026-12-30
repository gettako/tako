import { expect, test, type Page } from "@playwright/test"

import {
  mockApi,
  MOCK_NODE,
  MOCK_SERVICE,
  MOCK_USER,
} from "./fixtures/mock-api"

const COMMAND =
  "curl -fsSL https://gettako.dev/install.sh | sudo bash -s -- --enable-traefik"

async function setup(page: Page, change: object = {}, role = "admin") {
  await mockApi(page, { authenticated: true })
  await page.route("**/api/v1/auth/me", (route) =>
    route.fulfill({
      json: { authenticated: true, user: { ...MOCK_USER, role } },
    })
  )
  const node = {
    ...MOCK_NODE,
    role: "worker",
    ingressStatus: "disabled",
    ...change,
  }
  await page.route("**/api/v1/nodes", (route) =>
    route.fulfill({ json: [node] })
  )
  await page.route(`**/api/v1/nodes/${node.id}`, (route) =>
    route.fulfill({ json: node })
  )
  await page.route("**/api/v1/events/nodes", (route) =>
    route.fulfill({
      contentType: "text/event-stream",
      body: `event: snapshot\ndata: ${JSON.stringify([node])}\n\n`,
    })
  )
  let asked = 0
  await page.route("**/api/v1/nodes/*/ingress-ports", (route) => {
    asked++
    return route.fulfill({
      json: [
        { port: 80, name: "nginx", container: false },
        { port: 443, name: "dokploy-traefik", container: true },
      ],
    })
  })
  return { node, asked: () => asked }
}

const tab = (page: Page, name: string) =>
  page.getByRole("button", { name, exact: true })

test("a node without ingress says so once and has no Traefik or Fugu tab", async ({
  page,
}) => {
  await setup(page)
  await page.goto(`/nodes/${MOCK_NODE.id}?tab=traefik`)
  const banner = page.getByRole("region", { name: "No ingress" })
  await expect(banner).toContainText(
    "Domains, HTTPS and Fugu do not work here."
  )
  await expect(banner).toContainText(
    "Port 80 is held by nginx. Port 443 is held by the dokploy-traefik container."
  )
  await expect(banner).toContainText(COMMAND)
  await expect(tab(page, "System metrics")).toBeVisible()
  await expect(tab(page, "Traefik config")).toHaveCount(0)
  await expect(tab(page, "Fugu")).toHaveCount(0)
  // The address named a tab that is not there.
  await expect(page.getByRole("button", { name: "1h" })).toBeVisible()
  await page.getByRole("button", { name: "Actions" }).click()
  await expect(
    page.getByRole("menuitem", { name: "Deploy Limits" })
  ).toBeVisible()
  await expect(
    page.getByRole("menuitem", { name: "Restart Traefik" })
  ).toHaveCount(0)
})

test("a node with ingress has the tabs and no banner", async ({ page }) => {
  const { asked } = await setup(page, { ingressStatus: "active" })
  await page.goto(`/nodes/${MOCK_NODE.id}`)
  await expect(tab(page, "Traefik config")).toBeVisible()
  await expect(tab(page, "Fugu")).toBeVisible()
  await expect(page.getByRole("region", { name: "No ingress" })).toHaveCount(0)
  expect(asked()).toBe(0)
})

test("a member reads what does not work, without the command", async ({
  page,
}) => {
  const { asked } = await setup(page, {}, "member")
  await page.goto(`/nodes/${MOCK_NODE.id}`)
  const banner = page.getByRole("region", { name: "No ingress" })
  await expect(banner).toContainText("do not work here")
  await expect(banner).not.toContainText("curl")
  expect(asked()).toBe(0)
})

test("Fugu that is left on such a node can still be uninstalled", async ({
  page,
}) => {
  await setup(page, { fugu: "running" })
  await page.goto(`/nodes/${MOCK_NODE.id}`)
  await expect(tab(page, "Fugu")).toBeVisible()
  await expect(tab(page, "Traefik config")).toHaveCount(0)
})

for (const mode of ["block", "off"]) {
  test(`a service on such a node with Fugu ${mode}`, async ({ page }) => {
    await setup(page)
    await page.route("**/api/v1/services/*/fugu", (route) =>
      route.fulfill({
        json: {
          mode,
          profile: "standard",
          failClosed: false,
          ban: "",
          allow: [],
          exclusions: [],
          blockPaths: [],
          blockAgents: [],
          bans: [],
          node: {
            installed: true,
            applying: false,
            queued: false,
            removing: false,
            error: "",
            usage: {},
            rules: {},
            health: "running",
          },
        },
      })
    )
    await page.goto(
      `/projects/${MOCK_SERVICE.projectId}/services/${MOCK_SERVICE.id}`
    )
    await expect(tab(page, "Overview")).toBeVisible()
    const notActive = page.getByText(
      "Fugu is not active, because this node has no Traefik."
    )
    await expect(notActive).toHaveCount(mode === "off" ? 0 : 1)
    await expect(page.getByText("Fugu Standard")).toHaveCount(0)
    await expect(tab(page, "Fugu")).toHaveCount(mode === "off" ? 0 : 1)
  })
}
