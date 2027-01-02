"use client"

import * as React from "react"
import {
  CodeIcon,
  EyeIcon,
  LinkIcon,
  ListBulletsIcon,
  ListNumbersIcon,
  PencilSimpleIcon,
  TextBIcon,
  TextItalicIcon,
} from "@phosphor-icons/react"

import { Button } from "@/components/ui/button"
import { Markdown } from "@/components/ui/markdown"
import { Segmented } from "@/components/ui/segmented"
import {
  addLink,
  type TextEdit,
  toggleList,
  toggleMark,
} from "@/lib/markdown-format"
import { cn } from "@/lib/utils"

type Format = (text: string, start: number, end: number) => TextEdit

const TOOLS: {
  label: string
  icon: React.ComponentType
  key?: string
  format: Format
}[] = [
  {
    label: "Bold",
    icon: TextBIcon,
    key: "b",
    format: (...at) => toggleMark(...at, "**"),
  },
  {
    label: "Italic",
    icon: TextItalicIcon,
    key: "i",
    format: (...at) => toggleMark(...at, "*"),
  },
  { label: "Link", icon: LinkIcon, key: "k", format: addLink },
  {
    label: "Code",
    icon: CodeIcon,
    format: (...at) => toggleMark(...at, "`"),
  },
  {
    label: "Bulleted List",
    icon: ListBulletsIcon,
    format: (...at) => toggleList(...at, "bullet"),
  },
  {
    label: "Numbered List",
    icon: ListNumbersIcon,
    format: (...at) => toggleList(...at, "number"),
  },
]

const VIEWS = [
  { id: "write" as const, label: "Write", icon: PencilSimpleIcon },
  { id: "preview" as const, label: "Preview", icon: EyeIcon },
]

/** A field for Markdown with the buttons for it, and a look at the result. */
export function MarkdownEditor({
  ref,
  id,
  value,
  maxLength,
  onChange,
}: {
  ref?: React.Ref<HTMLTextAreaElement>
  id: string
  value: string
  maxLength?: number
  onChange: (value: string) => void
}) {
  const [view, setView] = React.useState<"write" | "preview">("write")
  const fieldRef = React.useRef<HTMLTextAreaElement>(null)
  React.useImperativeHandle(ref, () => fieldRef.current!, [])

  const apply = (format: Format) => {
    const field = fieldRef.current
    if (!field) return
    const edit = format(field.value, field.selectionStart, field.selectionEnd)
    field.focus()
    field.setSelectionRange(edit.from, edit.to)
    // Only this keeps the undo of the browser. It fires the event that calls onChange.
    const isDone = edit.insert
      ? document.execCommand("insertText", false, edit.insert)
      : document.execCommand("delete")
    if (!isDone) {
      field.setRangeText(edit.insert)
      onChange(field.value)
    }
    field.setSelectionRange(...edit.select)
  }

  const handleKeyDown = (event: React.KeyboardEvent) => {
    if (!(event.ctrlKey || event.metaKey) || event.altKey || event.shiftKey)
      return
    const tool = TOOLS.find(({ key }) => key === event.key.toLowerCase())
    if (!tool) return
    event.preventDefault()
    apply(tool.format)
  }

  return (
    <div className="rounded-lg border border-input transition-colors focus-within:has-[textarea:focus-visible]:border-ring">
      <div className="flex min-h-11 items-center justify-between gap-2 border-b border-border p-1">
        <div role="group" aria-label="Formatting" className="flex">
          {view === "write" &&
            TOOLS.map(({ label, icon: Icon, format }) => (
              <Button
                key={label}
                type="button"
                size="icon-sm"
                variant="ghost"
                title={label}
                aria-label={label}
                className="text-muted-foreground"
                // The field keeps its selection.
                onMouseDown={(e) => e.preventDefault()}
                onClick={() => apply(format)}
              >
                <Icon />
              </Button>
            ))}
        </div>
        <Segmented
          label="View"
          size="sm"
          options={VIEWS}
          value={view}
          onChange={setView}
        />
      </div>
      <textarea
        ref={fieldRef}
        id={id}
        value={value}
        maxLength={maxLength}
        onChange={(e) => onChange(e.target.value)}
        onKeyDown={handleKeyDown}
        className={cn(
          "block field-sizing-content max-h-96 min-h-36 w-full resize-none bg-transparent px-3 py-2.5 text-base outline-none md:text-sm",
          view === "preview" && "hidden"
        )}
      />
      {view === "preview" && (
        <div className="min-h-36 px-3 py-2.5 text-sm text-foreground">
          {value.trim() ? (
            <Markdown>{value}</Markdown>
          ) : (
            <p className="text-muted-foreground">Nothing to preview yet</p>
          )}
        </div>
      )}
    </div>
  )
}
