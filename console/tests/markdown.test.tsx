import { describe, expect, test } from "bun:test"
import { renderToStaticMarkup } from "react-dom/server"

import { Markdown } from "@/components/ui/markdown"
import {
  addLink,
  type TextEdit,
  toggleList,
  toggleMark,
} from "@/lib/markdown-format"

/** The text after an edit, with the selection in brackets. */
const show = (text: string, { from, to, insert, select }: TextEdit) => {
  const after = text.slice(0, from) + insert + text.slice(to)
  const [start, end] = select
  return `${after.slice(0, start)}[${after.slice(start, end)}]${after.slice(end)}`
}

describe("buttons of the Markdown editor", () => {
  test("bold and italic go on and off", () => {
    expect(show("a b", toggleMark("a b", 2, 3, "**"))).toBe("a **[b]**")
    expect(show("a **b**", toggleMark("a **b**", 4, 5, "**"))).toBe("a [b]")
    expect(show("**b**", toggleMark("**b**", 2, 3, "*"))).toBe("***[b]***")
    expect(show("***b***", toggleMark("***b***", 3, 4, "*"))).toBe("**[b]**")
    expect(show("", toggleMark("", 0, 0, "`"))).toBe("`[]`")
  })

  test("lines become a list, another list, and lines again", () => {
    const text = "Now:\na\nb"
    expect(show(text, toggleList(text, 5, 8, "bullet"))).toBe(
      "Now:\n[- a\n- b]"
    )
    expect(show("- a\n- b", toggleList("- a\n- b", 0, 7, "number"))).toBe(
      "[1. a\n2. b]"
    )
    expect(show("1. a", toggleList("1. a", 4, 4, "number"))).toBe("a[]")
    expect(show("", toggleList("", 0, 0, "bullet"))).toBe("- []")
  })

  test("a link selects what is missing", () => {
    expect(show("a", addLink("a", 0, 1))).toBe("[a]([https://])")
    expect(show("", addLink("", 0, 0))).toBe("[[link text]](https://)")
    const url = "https://example.com"
    expect(show(url, addLink(url, 0, url.length))).toBe(`[[link text]](${url})`)
  })
})

/** The same cases as in src/markdown.rs of Tako Pro. */
describe("Markdown as visitors get it", () => {
  const html = (text: string) =>
    renderToStaticMarkup(<Markdown>{text}</Markdown>)
      .replace(/^<div[^>]*>|<\/div>$/g, "")
      .replace(/ class="[^"]*"/g, "")

  test("formats", () => {
    expect(html("**a** *b* `c<`")).toBe(
      "<p><strong>a</strong> <em>b</em> <code>c&lt;</code></p>"
    )
    expect(html("One\nTwo")).toMatch(/^<p>One<br\/>\s?Two<\/p>$/)
    expect(html("# Big")).toBe("<h4>Big</h4>")
    expect(html("3. a")).toContain('<ol start="3">')
  })

  test("lets nothing unsafe out", () => {
    for (const text of [
      "[a](javascript:x)",
      "[a](JaVaScRiPt:x)",
      "[a](&#106;avascript:x)",
      "[a](data:text/html,x)",
      "[a](/leave)",
      "![a](https://example.com/a.png)",
    ]) {
      expect(html(text)).toBe("<p>a</p>")
    }
    expect(html("<script>x</script>")).toContain("&lt;script&gt;")
    expect(html("a <b onclick=x>b</b>")).not.toContain("<b")
  })
})
