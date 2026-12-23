import { expect, test, type Page } from "@playwright/test"

import { mockApi, MOCK_NODE } from "./fixtures/mock-api"

const FILES = ["traefik.yml", "tako.yml", "web.yml"].map((name) => ({
  name,
  path: `/etc/tako/traefik/dynamic/${name}`,
  size: 10,
  updatedAt: "2026-01-01T00:00:00Z",
  isCustom: false,
  type: "yaml",
}))

async function openTraefik(page: Page, role: string, down: string[] = []) {
  // A page that is still open would ask for data while the mocks are replaced.
  await page.goto("about:blank")
  await mockApi(page, { authenticated: true })
  const node = { ...MOCK_NODE, role }
  const offline = {
    status: 502,
    json: { error: "the agent on this node is offline" },
  }
  await page.route("**/api/v1/nodes", (route) =>
    route.fulfill({ json: [node] })
  )
  await page.route(`**/api/v1/nodes/${node.id}`, (route) =>
    route.fulfill({ json: node })
  )
  await page.route(`**/api/v1/nodes/${node.id}/traefik/**`, (route) => {
    const request = route.request()
    const name = new URL(request.url()).pathname.split("/traefik/")[1]
    if (request.method() !== "GET") {
      return route.fulfill({ status: 404, json: { error: "not mocked" } })
    }
    if (name === "version") {
      return route.fulfill({ json: { current: "v3.1.0", pinned: "v3.8.3" } })
    }
    if (down.includes(name)) return route.fulfill(offline)
    if (name === "files") return route.fulfill({ json: FILES })
    const file = FILES.find((f) => name === `files/${f.name}`)
    return file
      ? route.fulfill({ json: { ...file, content: `# ${file.name} body` } })
      : route.fulfill({ status: 404, json: { error: "file not found" } })
  })
  await page.goto(`/nodes/${node.id}`)
  await page.getByRole("button", { name: /Traefik/i }).click()
}

// #255
test("tako.yml is listed on the master and not on a worker", async ({
  page,
}) => {
  await openTraefik(page, "leader")
  await page.getByRole("button", { name: "tako.yml" }).click()
  await expect(page.getByText("# tako.yml body").first()).toBeVisible()

  await openTraefik(page, "worker")
  await expect(page.getByRole("button", { name: "web.yml" })).toBeVisible()
  await expect(page.getByRole("button", { name: "tako.yml" })).toHaveCount(0)
})

// #255
test("a node that cannot be read shows the reason instead of an empty list", async ({
  page,
}) => {
  await openTraefik(page, "worker", ["files", "files/traefik.yml"])
  await expect(
    page.getByText("the agent on this node is offline")
  ).toBeVisible()
  await expect(page.getByText("No dynamic files yet")).toHaveCount(0)
  await expect(
    page.getByRole("button", { name: "New Dynamic File" })
  ).toBeDisabled()
})

// #255: the editor kept the previous file's text under the new file's name.
test("a file that cannot be read never shows another file's content", async ({
  page,
}) => {
  await openTraefik(page, "leader", ["files/web.yml"])
  await expect(page.getByText("# traefik.yml body").first()).toBeVisible()
  await page.getByRole("button", { name: "web.yml" }).first().click()
  await expect(page.getByText("web.yml could not be read.")).toBeVisible()
  await expect(page.getByText("# traefik.yml body")).toHaveCount(0)
  await expect(
    page.getByText("the agent on this node is offline")
  ).toBeVisible()
})
