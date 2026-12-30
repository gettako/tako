import { expect, test } from "@playwright/test"

import { mockApi, MOCK_PROJECT, MOCK_SERVICE } from "./fixtures/mock-api"

test.describe("Persistent volumes and bind mounts (#2)", () => {
  test("adds named volume and read-only bind mount in service settings and sends PATCH payload", async ({
    page,
  }) => {
    await mockApi(page, { authenticated: true })

    let patchedBody: Record<string, unknown> = {}

    await page.route(
      `**/api/v1/services/${MOCK_SERVICE.id}`,
      async (route, request) => {
        if (request.method() === "PATCH") {
          patchedBody = request.postDataJSON() as Record<string, unknown>
          return route.fulfill({
            status: 200,
            contentType: "application/json",
            body: JSON.stringify({
              ...MOCK_SERVICE,
              volumes: patchedBody.volumes || [],
            }),
          })
        }
        return route.fulfill({
          status: 200,
          contentType: "application/json",
          body: JSON.stringify(MOCK_SERVICE),
        })
      }
    )

    await page.goto(`/projects/${MOCK_PROJECT.id}/services/${MOCK_SERVICE.id}`)
    await page.getByRole("button", { name: "Service settings" }).click()
    await page
      .getByRole("button", { name: /Environment & volumes/i })
      .first()
      .click()

    // Add named volume
    await page.getByRole("button", { name: "Add volume" }).click()
    await page.getByLabel("Volume source 1").fill("vault_data")
    await page.getByLabel("Volume target 1").fill("/data")

    // Add read-only bind mount
    await page.getByRole("button", { name: "Add volume" }).click()
    await page.getByRole("combobox", { name: "Volume type 2" }).click()
    const list = await page.getByRole("listbox").boundingBox()
    expect(list!.width).toBeGreaterThanOrEqual(220)
    await page.getByRole("option", { name: "bind" }).click()
    await page.getByLabel("Volume source 2").fill("/etc/localtime")
    await page.getByLabel("Volume target 2").fill("/etc/localtime")
    await page.getByRole("checkbox").last().check()

    await Promise.all([
      page.waitForResponse(
        (res) =>
          res.url().includes(`/api/v1/services/${MOCK_SERVICE.id}`) &&
          res.request().method() === "PATCH"
      ),
      page.getByRole("button", { name: "Save volumes" }).click(),
    ])

    await expect(
      page.getByRole("button", { name: "Volumes saved" })
    ).toBeVisible()

    expect(patchedBody.volumes).toEqual([
      {
        type: "volume",
        source: "vault_data",
        target: "/data",
        readOnly: false,
      },
      {
        type: "bind",
        source: "/etc/localtime",
        target: "/etc/localtime",
        readOnly: true,
      },
    ])
  })
})
