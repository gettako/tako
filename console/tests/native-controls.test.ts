import { expect, it } from "bun:test"
import { Glob } from "bun"

it("checkboxes, radio buttons and selects follow the theme, not the browser", async () => {
  const native: string[] = []
  for await (const file of new Glob("{app,components}/**/*.tsx").scan(".")) {
    if (file === "components/ui/checkbox.tsx") continue
    const source = await Bun.file(file).text()
    if (/<select\b|<input\b[^/]*type="(checkbox|radio)"/.test(source))
      native.push(file)
  }
  expect(native).toEqual([])
})
