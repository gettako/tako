import { expect, it } from "bun:test"
import { Glob } from "bun"

it("every dialog title starts with an icon", async () => {
  const bare: string[] = []
  for await (const file of new Glob("components/**/*.tsx").scan(".")) {
    // The command palette has a title for screen readers only.
    if (file === "components/ui/command.tsx") continue
    const source = await Bun.file(file).text()
    for (const [title] of source.matchAll(
      /<DialogTitle[\s\S]*?<\/DialogTitle>/g
    )) {
      if (!/<[A-Z]\w+ className="size-4/.test(title)) bare.push(file)
    }
  }
  expect(bare).toEqual([])
})
