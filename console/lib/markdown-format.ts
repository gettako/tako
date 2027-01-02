/** What a button above a Markdown field does to its text. */
export interface TextEdit {
  /** The part that is replaced. */
  from: number
  to: number
  insert: string
  /** What is selected afterwards. */
  select: [number, number]
}

/** Puts a sign on both sides of the selection, or takes it away again. */
export function toggleMark(
  text: string,
  start: number,
  end: number,
  mark: string
): TextEdit {
  const size = mark.length
  const inner = text.slice(start, end)
  const before = text.slice(0, start)
  const signs = (part: string) => part.match(/\**$/)?.[0].length ?? 0
  // The stars of bold text are not those of italic text.
  const isMarked =
    before.endsWith(mark) &&
    text.startsWith(mark, end) &&
    !(mark === "*" && signs(before) === 2)
  return isMarked
    ? {
        from: start - size,
        to: end + size,
        insert: inner,
        select: [start - size, end - size],
      }
    : {
        from: start,
        to: end,
        insert: `${mark}${inner}${mark}`,
        select: [start + size, end + size],
      }
}

const ITEM = { bullet: /^- /, number: /^\d+\. / }

/** Makes the selected lines a list, or plain lines again. */
export function toggleList(
  text: string,
  start: number,
  end: number,
  kind: keyof typeof ITEM
): TextEdit {
  const from = text.lastIndexOf("\n", start - 1) + 1
  const next = text.indexOf("\n", end)
  const to = next < 0 ? text.length : next
  const lines = text.slice(from, to).split("\n")
  const isList = lines.every((line) => ITEM[kind].test(line))
  const items = lines.map((line, i) => {
    const plain = line.replace(/^(- |\d+\. )/, "")
    if (isList) return plain
    return kind === "bullet" ? `- ${plain}` : `${i + 1}. ${plain}`
  })
  const insert = items.join("\n")
  const caret = from + insert.length
  return {
    from,
    to,
    insert,
    select: lines.length > 1 ? [from, caret] : [caret, caret],
  }
}

/** Leaves the part selected that has to be typed next. */
export function addLink(text: string, start: number, end: number): TextEdit {
  const inner = text.slice(start, end)
  const isUrl = /^https?:\/\/\S+$/.test(inner)
  const label = isUrl ? "link text" : inner || "link text"
  const url = isUrl ? inner : "https://"
  const insert = `[${label}](${url})`
  const labelAt = start + 1
  const urlAt = labelAt + label.length + 2
  return {
    from: start,
    to: end,
    insert,
    select:
      inner && !isUrl
        ? [urlAt, urlAt + url.length]
        : [labelAt, labelAt + label.length],
  }
}
