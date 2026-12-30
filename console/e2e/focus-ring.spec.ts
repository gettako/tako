import { expect, test, type Locator } from "@playwright/test"

import { mockApi } from "./fixtures/mock-api"

const focusStyle = (field: Locator) =>
  field.evaluate((el) => {
    const { boxShadow, outlineStyle, borderTopWidth } = getComputedStyle(el)
    // Tailwind leaves transparent, zero-size shadows behind.
    const ring = boxShadow.replace(
      /rgba\(0, 0, 0, 0\) 0px 0px 0px 0px,? ?/g,
      ""
    )
    return { ring, outlineStyle, borderTopWidth }
  })

test("a focused field has no thick ring, also in a dropdown", async ({
  page,
}) => {
  await mockApi(page, { authenticated: true })
  await page.goto("/projects")
  await page.getByRole("button", { name: "Create Project" }).first().click()
  const dialog = page.getByRole("dialog")

  const name = dialog.getByRole("textbox").first()
  await name.focus()
  const field = await focusStyle(name)
  expect(field.ring).toMatch(/^(none)?$/)
  expect(field.outlineStyle).toBe("none")
  expect(field.borderTopWidth).toBe("1px")

  await dialog.getByRole("combobox").first().click()
  const search = page.getByRole("listbox").getByPlaceholder("Search...")
  await expect(search).toBeFocused()
  const inDropdown = await focusStyle(search)
  expect(inDropdown.ring).toMatch(/^(none)?$/)
  expect(inDropdown.outlineStyle).toBe("none")
  expect(inDropdown.borderTopWidth).toBe("0px")
})
