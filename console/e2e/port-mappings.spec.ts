import { expect, test } from "@playwright/test"

import { mockApi, MOCK_PROJECT, MOCK_SERVICE } from "./fixtures/mock-api"

test.describe("Multi-port TCP and UDP portMappings (#3)", () => {
  test("displays UDP/TCP portMappings from API and adds a new port mapping in settings", async ({
    page,
  }) => {
    await mockApi(page, { authenticated: true })

    const serviceWithPorts = {
      ...MOCK_SERVICE,
      ports: [3000],
      portMappings: [
        { hostPort: 53, containerPort: 53, protocol: "udp", hostIp: "0.0.0.0" },
        { hostPort: 53, containerPort: 53, protocol: "tcp", hostIp: "0.0.0.0" },
      ],
    }

    let patchedBody: Record<string, unknown> = {}

    await page.route("**/api/v1/services", (route) =>
      route.fulfill({
        status: 200,
        contentType: "application/json",
        body: JSON.stringify([serviceWithPorts]),
      })
    )

    await page.route(
      `**/api/v1/services/${MOCK_SERVICE.id}`,
      async (route, request) => {
        if (request.method() === "PATCH") {
          patchedBody = request.postDataJSON() as Record<string, unknown>
          return route.fulfill({
            status: 200,
            contentType: "application/json",
            body: JSON.stringify({
              ...serviceWithPorts,
              portMappings: patchedBody.portMappings || [],
            }),
          })
        }
        return route.fulfill({
          status: 200,
          contentType: "application/json",
          body: JSON.stringify(serviceWithPorts),
        })
      }
    )

    await page.goto(`/projects/${MOCK_PROJECT.id}/services/${MOCK_SERVICE.id}`)
    await page.getByRole("button", { name: "Service Settings" }).click()
    await page
      .getByRole("button", { name: /Networking & Ports/i })
      .first()
      .click()

    // Verify existing UDP and TCP mappings are rendered
    await expect(page.getByText("udp", { exact: true })).toBeVisible()
    await expect(page.getByText("tcp", { exact: true }).first()).toBeVisible()

    // Add 853:853/tcp with 127.0.0.1 hostIp
    await page.getByLabel("Host Port").fill("853")
    await page.getByLabel("Container Port").fill("853")
    await page.getByLabel("Host IP").fill("127.0.0.1")

    await Promise.all([
      page.waitForResponse(
        (res) =>
          res.url().includes(`/api/v1/services/${MOCK_SERVICE.id}`) &&
          res.request().method() === "PATCH"
      ),
      page.getByRole("button", { name: "Bind Port" }).click(),
    ])

    expect(patchedBody.portMappings).toEqual([
      { hostPort: 53, containerPort: 53, protocol: "udp", hostIp: "0.0.0.0" },
      { hostPort: 53, containerPort: 53, protocol: "tcp", hostIp: "0.0.0.0" },
      {
        hostPort: 853,
        containerPort: 853,
        protocol: "tcp",
        hostIp: "127.0.0.1",
      },
    ])
  })
})
