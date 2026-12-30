import { expect, test } from "@playwright/test"

import type { ServiceFugu } from "../services/fugu.service"
import { mockApi, MOCK_PROJECT, MOCK_SERVICE } from "./fixtures/mock-api"

const SERVICE_URL = `/projects/${MOCK_PROJECT.id}/services/${MOCK_SERVICE.id}`

test("the combined sections preserve existing service settings links", async ({
  page,
}) => {
  await mockApi(page)
  for (const section of ["domains", "networking"]) {
    await page.goto(`${SERVICE_URL}?tab=settings&section=${section}`)
    await expect(
      page.getByRole("heading", { name: "Domains & routing" })
    ).toBeVisible()
    await expect(
      page.getByRole("heading", { name: "Networking & port mappings" })
    ).toBeVisible()
  }

  for (const section of ["env", "volumes"]) {
    await page.goto(`${SERVICE_URL}?tab=settings&section=${section}`)
    await expect(
      page.getByRole("heading", { name: "Environment variables" })
    ).toBeVisible()
    await expect(
      page.getByRole("heading", { name: "Storage & persistent volumes" })
    ).toBeVisible()
  }
})

test("a database keeps port settings without exposing Domains or Fugu", async ({
  page,
}) => {
  await mockApi(page)
  await page.route("**/api/v1/services", (route) =>
    route.fulfill({
      json: [{ ...MOCK_SERVICE, type: "image", databaseType: "postgres" }],
    })
  )
  await page.goto(`${SERVICE_URL}?tab=settings&section=networking`)
  await expect(
    page.getByRole("heading", { name: "Networking & port mappings" })
  ).toBeVisible()
  await expect(
    page.getByRole("heading", { name: "Domains & routing" })
  ).toHaveCount(0)
  await expect(
    page
      .getByRole("navigation", { name: "Service sections" })
      .getByRole("button", {
        name: "Fugu",
      })
  ).toHaveCount(0)
})

test("an app with Fugu keeps its domain routes and Fugu tab", async ({
  page,
}) => {
  await mockApi(page)
  await page.route(`**/api/v1/services/${MOCK_SERVICE.id}/fugu`, (route) =>
    route.fulfill({
      json: {
        mode: "off",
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
        },
      } satisfies ServiceFugu,
    })
  )
  await page.goto(`${SERVICE_URL}?tab=settings&section=domains`)
  await expect(
    page.getByRole("heading", { name: "Domains & routing" })
  ).toBeVisible()
  await expect(
    page
      .getByRole("navigation", { name: "Service sections" })
      .getByRole("button", {
        name: "Fugu",
      })
  ).toBeVisible()
})

test("a Compose service keeps its manifest and omits the app resource settings", async ({
  page,
}) => {
  await mockApi(page)
  await page.route("**/api/v1/services", (route) =>
    route.fulfill({
      json: [{ ...MOCK_SERVICE, type: "docker-compose", repository: "" }],
    })
  )
  await page.goto(`${SERVICE_URL}?tab=settings&section=specs`)
  await expect(
    page
      .getByRole("navigation", { name: "Service sections" })
      .getByRole("button", {
        name: "Docker Compose",
      })
  ).toBeVisible()
  await expect(
    page
      .getByRole("navigation", { name: "Service settings sections" })
      .getByRole("button", { name: /CPU & memory/ })
  ).toHaveCount(0)
})
