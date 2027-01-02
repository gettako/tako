import ReactMarkdown, { type Components } from "react-markdown"

import { cn } from "@/lib/utils"

interface Node {
  type: string
  value?: string
  children?: Node[]
}

/** People who write plain text expect their lines to stay. */
function keepLines(node: Node) {
  node.children = node.children?.flatMap((child) => {
    keepLines(child)
    if (child.type !== "text") return [child]
    return (child.value ?? "")
      .split("\n")
      .flatMap((value, i) => [
        ...(i > 0 ? [{ type: "break" }] : []),
        { type: "text", value },
      ])
  })
}

const Heading: Components["h1"] = ({ children }) => (
  <h4 className="font-medium">{children}</h4>
)

const COMPONENTS: Components = {
  h1: Heading,
  h2: Heading,
  h3: Heading,
  h4: Heading,
  h5: Heading,
  h6: Heading,
  img: ({ alt }) => alt,
  a: ({ href = "", title, children }) =>
    /^(https?:\/\/|mailto:)/i.test(href) ? (
      <a
        href={href}
        title={title}
        target="_blank"
        rel="noreferrer"
        className="underline underline-offset-4"
      >
        {children}
      </a>
    ) : (
      children
    ),
}

/** The subset that Tako Pro shows to visitors: change src/markdown.rs there as well. */
export function Markdown({
  children,
  className,
}: {
  children: string
  className?: string
}) {
  return (
    <div
      className={cn(
        "space-y-2 wrap-anywhere [&_blockquote]:border-l-2 [&_blockquote]:border-border [&_blockquote]:pl-3 [&_blockquote]:text-muted-foreground [&_code]:rounded-sm [&_code]:bg-muted [&_code]:px-1 [&_code]:py-px [&_code]:font-mono [&_code]:text-xs [&_hr]:border-border [&_li]:mt-0.5 [&_ol]:list-decimal [&_ol]:pl-5 [&_pre]:overflow-x-auto [&_pre]:rounded-sm [&_pre]:bg-muted [&_pre]:px-3 [&_pre]:py-2 [&_pre_code]:p-0 [&_strong]:font-medium [&_ul]:list-disc [&_ul]:pl-5",
        className
      )}
    >
      <ReactMarkdown
        remarkPlugins={[() => keepLines]}
        urlTransform={(url) => url}
        components={COMPONENTS}
      >
        {children}
      </ReactMarkdown>
    </div>
  )
}
