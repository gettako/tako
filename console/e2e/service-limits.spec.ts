import { expect, test, type Page } from "@playwright/test"

import { mockApi, MOCK_PROJECT, MOCK_SERVICE } from "./fixtures/mock-api"

/** Opens a service on the mocked node, which has 8 vCPU and 16384 MB. */
async function open(page: Page, changes: object) {
  await mockApi(page, { authenticated: true })
  const service = { ...MOCK_SERVICE, ...changes }
  await page.route("**/api/v1/services", (route) =>
    route.fulfill({ json: [service] })
  )
  await page.route(`**/api/v1/services/${MOCK_SERVICE.id}`, (route) =>
    route.fulfill({ json: service })
  )
  await page.goto(`/projects/${MOCK_PROJECT.id}/services/${MOCK_SERVICE.id}`)
  return page.getByRole("region", { name: "Resource usage" })
}

const usage = (memoryLimitMb: number) => ({
  ...MOCK_SERVICE.usage,
  memoryUsedMb: 128,
  memoryLimitMb,
})
const NO_LIMITS = { cpuCores: 0, memoryMb: 0, swapMb: 0 }

test("the limits of a service count for each replica", async ({ page }) => {
  const card = await open(page, { replicas: 2, usage: usage(1024) })
  await expect(card).toContainText("limit 2 vCPU")
  await expect(card).toContainText("13% of 1024 MB")
})

test("a service without limits says so", async ({ page }) => {
  const card = await open(page, { limits: NO_LIMITS, usage: usage(16384) })
  await expect(card).toContainText("no limit, node has 8 vCPU")
  await expect(card).toContainText("no limit, node has 16 GB")
})

test("a Compose stack shows the memory limit that Docker enforces", async ({
  page,
}) => {
  const card = await open(page, {
    type: "compose",
    limits: NO_LIMITS,
    usage: usage(256),
  })
  await expect(card).toContainText("50% of 256 MB")
  await expect(card).toContainText("limit set in the compose file, if any")
})

test("a Compose stack without a memory limit says so", async ({ page }) => {
  const card = await open(page, {
    type: "compose",
    limits: NO_LIMITS,
    usage: usage(16384),
  })
  await expect(card).toContainText("no limit, node has 16 GB")
})
