import { expect, test, type Page } from "@playwright/test"

import { mockApi, MOCK_PROJECT, MOCK_SERVICE } from "./fixtures/mock-api"

/** Answers the logs route the server serves (server/internal/api/services.go) and opens the tab. */
async function openLogs(
  page: Page,
  service: object,
  answer: (query: URLSearchParams) => { status?: number; body: object }
) {
  await mockApi(page, { authenticated: true })
  await page.route("**/api/v1/services", (route) =>
    route.fulfill({ json: [{ ...MOCK_SERVICE, ...service }] })
  )
  await page.route(
    `**/api/v1/services/${MOCK_SERVICE.id}/container-logs?**`,
    (route) => {
      const { status, body } = answer(
        new URL(route.request().url()).searchParams
      )
      return route.fulfill({ status, json: body })
    }
  )
  await page.goto(`/projects/${MOCK_PROJECT.id}/services/${MOCK_SERVICE.id}`)
  await page.getByRole("button", { name: "Logs", exact: true }).click()
}

test("shows the log of a single container in the order it was written", async ({
  page,
}) => {
  await openLogs(page, {}, (query) => {
    expect(query.get("containerName")).toBe(`tako-app-${MOCK_SERVICE.slug}`)
    return {
      body: {
        logs: "2026-12-22T11:00:00.1Z booting\n2026-12-22T11:00:02.1Z ready\n\n2026-12-22T11:00:01.1Z warning: slow\n",
      },
    }
  })
  await expect(page.getByText("3 lines")).toBeVisible()
  const lines = page.getByText(/^(booting|ready|warning: slow)$/)
  await expect(lines).toHaveText(["booting", "warning: slow", "ready"])
  await expect(page.getByRole("combobox", { name: "Container" })).toHaveCount(0)
})

test("reads the log of another container of a Compose stack", async ({
  page,
}) => {
  await openLogs(
    page,
    {
      type: "docker-compose",
      composeServices: [
        { name: "app", ports: [80] },
        { name: "worker", ports: [] },
      ],
    },
    (query) => ({
      body: {
        logs: `2026-12-22T11:00:00.1Z output of ${query.get("containerName")}\n`,
      },
    })
  )
  await expect(page.getByText("output of app")).toBeVisible()
  await page.getByLabel("Container", { exact: true }).click()
  await page.getByRole("option", { name: "worker" }).click()
  await expect(page.getByText("output of worker")).toBeVisible()
  await expect(page.getByText("output of app")).toHaveCount(0)
})

test("tells a failed request from an empty log", async ({ page }) => {
  await openLogs(page, {}, () => ({
    status: 502,
    body: { error: "node agent not connected: node-1" },
  }))
  await expect(
    page.getByRole("alert").filter({ hasText: "node agent not connected" })
  ).toBeVisible()
  await expect(page.getByText("No container logs available yet.")).toHaveCount(
    0
  )
})
