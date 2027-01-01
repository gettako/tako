import { expect, test } from "@playwright/test"

import { mockApi, MOCK_PROJECT } from "./fixtures/mock-api"

test("a project can be edited and a slug conflict shows the server message", async ({
  page,
}) => {
  await mockApi(page, { authenticated: true })

  const bodies: unknown[] = []
  let calls = 0
  await page.route(`**/api/v1/projects/${MOCK_PROJECT.id}`, async (route) => {
    if (route.request().method() !== "PATCH") return route.fallback()
    bodies.push(route.request().postDataJSON())
    calls++
    if (calls === 1) {
      return route.fulfill({
        status: 409,
        contentType: "application/json",
        body: JSON.stringify({
          error: "project with this slug already exists",
        }),
      })
    }
    return route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify({ ...MOCK_PROJECT, name: "Renamed" }),
    })
  })

  await page.goto("/projects")
  await page
    .getByRole("button", { name: `Actions for ${MOCK_PROJECT.name}` })
    .click()
  await page.getByRole("menuitem", { name: "Edit Project" }).click()

  const dialog = page.getByRole("dialog")
  const nameInput = dialog.locator("input").first()
  await expect(nameInput).toHaveValue(MOCK_PROJECT.name)
  await nameInput.fill("Renamed")
  await dialog.getByRole("button", { name: "Save" }).click()

  await expect(
    dialog.getByText("project with this slug already exists")
  ).toBeVisible()
  await expect(page.getByText("Project saved")).toHaveCount(0)

  await dialog.getByRole("button", { name: "Save" }).click()
  await expect(dialog).toBeHidden()
  // One toast: the refused save before it must not claim success.
  await expect(page.getByText("Project saved")).toHaveCount(1)
  expect(bodies).toHaveLength(2)
  expect(bodies[1]).toMatchObject({ name: "Renamed", slug: MOCK_PROJECT.slug })
})

for (const mode of ["grid", "table"]) {
  test(`the ${mode} of projects can edit and delete`, async ({ page }) => {
    await mockApi(page, { authenticated: true })
    await page.addInitScript(
      (view) => localStorage.setItem("tako_view_mode_projects", view),
      mode
    )
    await page.goto("/projects")
    if (mode === "grid") {
      await page
        .getByRole("button", { name: `Actions for ${MOCK_PROJECT.name}` })
        .click()
      await expect(page.getByRole("menuitem")).toHaveText([
        "Edit Project",
        "Delete Project",
      ])
      await page.getByRole("menuitem", { name: "Delete Project" }).click()
    } else {
      await expect(
        page.getByRole("button", { name: `Edit project ${MOCK_PROJECT.name}` })
      ).toBeVisible()
      await page
        .getByRole("button", { name: `Delete project ${MOCK_PROJECT.name}` })
        .click()
    }
    await expect(page.getByRole("dialog")).toContainText(
      "Cannot Delete Project"
    )
    await expect(page).toHaveURL(/\/projects$/)
  })
}

test("a click anywhere on a project card opens the project", async ({
  page,
}) => {
  await mockApi(page, { authenticated: true })
  await page.goto("/projects")
  const box = (await page.getByText("Healthy:").boundingBox())!
  await page.mouse.click(box.x + 5, box.y + 5)
  await expect(page).toHaveURL(new RegExp(`/projects/${MOCK_PROJECT.id}$`))
})

for (const mode of ["grid", "table"]) {
  test(`the ${mode} shows green only when every service is healthy`, async ({
    page,
  }) => {
    await mockApi(page, { authenticated: true })
    await page.addInitScript(
      (view) => localStorage.setItem("tako_view_mode_projects", view),
      mode
    )
    await page.route("**/api/v1/projects", (route) =>
      route.fulfill({
        json: [
          [4, 4],
          [4, 1],
          [0, 0],
        ].map(([servicesCount, healthyServicesCount], index) => ({
          ...MOCK_PROJECT,
          id: `project-${index}`,
          name: `Project ${index}`,
          servicesCount,
          healthyServicesCount,
        })),
      })
    )
    await page.goto("/projects")
    await expect(page.getByText("Project 2")).toBeVisible()
    const main = page.locator("main")
    await expect(main.locator("svg.text-emerald-500")).toHaveCount(1)
    await expect(main.locator("svg.text-amber-500")).toHaveCount(1)
  })
}

for (const width of [1440, 375]) {
  test(`the project page keeps edit and delete in one menu at ${width}px`, async ({
    page,
  }) => {
    await mockApi(page, { authenticated: true })
    await page.setViewportSize({ width, height: 800 })
    await page.goto(`/projects/${MOCK_PROJECT.id}`)
    const menu = page.getByRole("button", { name: "More actions" })
    await menu.click()
    await expect(page.getByRole("menuitem")).toHaveText([
      "Edit Project",
      "Delete Project",
    ])
    await page.getByRole("menuitem", { name: "Edit Project" }).click()
    await expect(page.getByRole("dialog")).toBeVisible()
    await page.keyboard.press("Escape")
    await expect(page.getByRole("dialog")).toHaveCount(0)
    await menu.click()
    await page.getByRole("menuitem", { name: "Delete Project" }).click()
    await expect(page.getByRole("dialog")).toContainText(
      "Cannot Delete Project"
    )
  })
}
