import { expect, test } from "@playwright/test"

import {
  mockApi,
  MOCK_NODE,
  MOCK_PROJECT,
  MOCK_SERVICE,
} from "./fixtures/mock-api"

test.describe("Console bug fixes (#29)", () => {
  test("login header logo does not overlap tagline at desktop viewport", async ({
    page,
  }) => {
    await page.setViewportSize({ width: 1280, height: 800 })
    await mockApi(page, { authenticated: false })

    await page.goto("/login")
    const brand = page.getByText("Tako").first()
    const tagline = page.getByText(/Golang gRPC Mesh/i)
    await expect(brand).toBeVisible()
    await expect(tagline).toBeVisible()

    const brandBox = await brand.boundingBox()
    const taglineBox = await tagline.boundingBox()
    expect(brandBox).not.toBeNull()
    expect(taglineBox).not.toBeNull()
    if (brandBox && taglineBox) {
      expect(taglineBox.y).toBeGreaterThanOrEqual(
        brandBox.y + brandBox.height - 2
      )
    }
  })

  test("Container Image creation dialog shows correct title and service cards hide 0: host ports", async ({
    page,
  }) => {
    await mockApi(page, { authenticated: true })

    const imageService = {
      ...MOCK_SERVICE,
      id: "svc-image-1",
      name: "redis-cache",
      slug: "redis-cache",
      type: "image",
      image: "redis:7-alpine",
      repository: "",
      ports: [6379],
      portMappings: [{ hostPort: 0, containerPort: 6379, protocol: "tcp" }],
      publishToHost: false,
    }

    await page.route(`**/api/v1/projects/${MOCK_PROJECT.id}`, (route) =>
      route.fulfill({
        status: 200,
        contentType: "application/json",
        body: JSON.stringify(MOCK_PROJECT),
      })
    )
    await page.route("**/api/v1/services", (route) =>
      route.fulfill({
        status: 200,
        contentType: "application/json",
        body: JSON.stringify([imageService]),
      })
    )

    await page.goto(`/projects/${MOCK_PROJECT.id}`)
    await expect(page.getByText("6379/tcp").first()).toBeVisible()
    await expect(page.getByText("0:6379")).toHaveCount(0)

    await page
      .getByRole("button", { name: "Select service deployment type" })
      .click()
    await page.getByRole("menuitem", { name: /Container Image/i }).click()

    const dialog = page.getByRole("dialog")
    await expect(dialog.getByText("Deploy Container Image")).toBeVisible()
    await expect(dialog.getByText("Deploy Docker Service")).toHaveCount(0)
  })

  test("service logs tab does not render synthetic fake logs when backend returns empty", async ({
    page,
  }) => {
    await mockApi(page, { authenticated: true })

    await page.route(`**/api/v1/services/${MOCK_SERVICE.id}/logs**`, (route) =>
      route.fulfill({
        status: 200,
        contentType: "application/json",
        body: JSON.stringify({ logs: "" }),
      })
    )
    await page.route(`**/api/v1/nodes/${MOCK_NODE.id}`, (route) =>
      route.fulfill({
        status: 200,
        contentType: "application/json",
        body: JSON.stringify(MOCK_NODE),
      })
    )

    await page.goto(`/projects/${MOCK_PROJECT.id}/services/${MOCK_SERVICE.id}`)
    await page.getByRole("button", { name: /^Logs$/i }).click()

    await expect(
      page.getByText("No container logs available yet.")
    ).toBeVisible()
    await expect(page.getByText(/Runtime listening on 0\.0\.0\.0/)).toHaveCount(
      0
    )
  })

  test("legacy app-typed image service renders Image label and live 4 MB RAM in grid and table views", async ({
    page,
  }) => {
    await mockApi(page, { authenticated: true })

    const legacyImageService = {
      ...MOCK_SERVICE,
      id: "svc-hello-tako",
      projectId: MOCK_PROJECT.id,
      nodeId: MOCK_NODE.id,
      name: "Hello Tako",
      slug: "hello-tako",
      type: "app",
      image: "nginx:alpine",
      repository: "",
      branch: "",
      status: "running",
      ports: [80],
      portMappings: [{ hostPort: 0, containerPort: 80, protocol: "tcp" }],
      publishToHost: false,
      usage: {
        cpuPercent: 0.4,
        memoryUsedMb: 4,
        memoryLimitMb: 512,
        networkRxKbps: 12,
        networkTxKbps: 8,
      },
    }

    await page.route(`**/api/v1/projects/${MOCK_PROJECT.id}`, (route) =>
      route.fulfill({
        status: 200,
        contentType: "application/json",
        body: JSON.stringify(MOCK_PROJECT),
      })
    )
    await page.route("**/api/v1/services", (route) =>
      route.fulfill({
        status: 200,
        contentType: "application/json",
        body: JSON.stringify([legacyImageService]),
      })
    )

    await page.goto(`/projects/${MOCK_PROJECT.id}`)

    // Grid view checks
    await expect(page.getByText("Hello Tako").first()).toBeVisible()
    await expect(page.getByText("Image", { exact: true }).first()).toBeVisible()
    await expect(page.getByText("Dockerfile", { exact: true })).toHaveCount(0)
    await expect(page.getByText(/4\s+MB RAM/)).toBeVisible()
    await expect(page.getByText(/0\s+MB RAM/)).toHaveCount(0)

    // Switch to Table view and re-verify
    await page.getByRole("button", { name: /^Table$/i }).click()
    await expect(page.getByText("Image", { exact: true }).first()).toBeVisible()
    await expect(page.getByText("Dockerfile", { exact: true })).toHaveCount(0)
    await expect(page.getByText("4 MB", { exact: true })).toBeVisible()
    await expect(page.getByText("0 MB", { exact: true })).toHaveCount(0)
  })
})
