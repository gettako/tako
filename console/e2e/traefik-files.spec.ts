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

// #426: another file dropped the edits, Refresh kept the old content, and saving won silently.
test("edits are not lost or saved over a newer version without asking", async ({
  page,
}) => {
  await openTraefik(page, "leader")
  let onNode = "# version 1"
  const saved: string[] = []
  await page.route(
    `**/api/v1/nodes/${MOCK_NODE.id}/traefik/files/web.yml`,
    (route) => {
      if (route.request().method() === "PUT") {
        onNode = route.request().postDataJSON().content
        saved.push(onNode)
      }
      return route.fulfill({ json: { ...FILES[2], content: onNode } })
    }
  )
  const editor = page.getByRole("textbox")
  const dialog = page.getByRole("alertdialog").or(page.getByRole("dialog"))
  const press = (name: string) =>
    dialog.getByRole("button", { name, exact: true }).click()

  await page.getByRole("button", { name: "web.yml" }).first().click()
  await expect(editor).toHaveValue("# version 1")

  // Changed on the node, nothing edited here.
  onNode = "# version 2"
  await page.getByRole("button", { name: "Refresh" }).click()
  await expect(editor).toHaveValue("# version 2")

  await editor.fill("# mine")
  await page.getByRole("button", { name: "tako.yml" }).click()
  await press("Cancel")
  await expect(editor).toHaveValue("# mine")

  onNode = "# version 3"
  await page.getByRole("button", { name: "Save File" }).click()
  await expect(dialog).toContainText("web.yml changed on the node")
  await press("Cancel")
  await expect(editor).toHaveValue("# mine")
  expect(saved).toEqual([])

  await page.getByRole("button", { name: "Save File" }).click()
  await press("Replace it")
  await expect(page.getByText("Unsaved", { exact: true })).toHaveCount(0)
  expect(saved).toEqual(["# mine"])

  await editor.fill("# thrown away")
  await page.getByRole("button", { name: "tako.yml" }).click()
  await press("Discard changes")
  await expect(editor).toHaveValue("# tako.yml body")
})

// #393
test("traefik.yml warns of a mistake, and a restart says whether Traefik came back", async ({
  page,
}) => {
  await openTraefik(page, "worker")
  let answer: { status: number; json: object } = {
    status: 200,
    json: { reloaded: true, message: "Traefik restarted and kept running" },
  }
  let restarts = 0
  await page.route(
    `**/api/v1/nodes/${MOCK_NODE.id}/traefik/reload`,
    (route) => {
      restarts++
      return route.fulfill(answer)
    }
  )
  const dialog = page.getByRole("alertdialog").or(page.getByRole("dialog"))

  await expect(
    page.getByText("A mistake here stops Traefik on this node")
  ).toBeVisible()

  await page.getByRole("button", { name: "Restart Traefik" }).click()
  await expect(dialog).toContainText("unreachable for a few seconds")
  await dialog.getByRole("button", { name: "Cancel", exact: true }).click()
  expect(restarts).toBe(0)

  await page.getByRole("button", { name: "Restart Traefik" }).click()
  await dialog
    .getByRole("button", { name: "Restart Traefik", exact: true })
    .click()
  await expect(
    page.getByRole("button", { name: "Traefik restarted" })
  ).toBeVisible()
  expect(restarts).toBe(1)

  answer = {
    status: 502,
    json: {
      error:
        "Traefik did not keep running after the restart, so sites on this node are down. Its last lines: field not found",
    },
  }
  await page
    .getByRole("button", { name: /^(Restart Traefik|Traefik restarted)$/ })
    .click()
  await dialog
    .getByRole("button", { name: "Restart Traefik", exact: true })
    .click()
  await expect(
    page.getByRole("alert").filter({ hasText: "sites on this node are down" })
  ).toBeVisible()
})
