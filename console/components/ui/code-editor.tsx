"use client"

import * as React from "react"
import {
  CheckIcon,
  CopyIcon,
  FloppyDiskIcon,
  WarningIcon,
} from "@phosphor-icons/react"

import { Button } from "@/components/ui/button"
import { copyToClipboard } from "@/lib/clipboard"
import { Prism } from "@/lib/prism"
import { cn } from "@/lib/utils"

interface CodeEditorProps {
  value: string
  onChange: (value: string) => void
  language: "dotenv" | "docker" | "yaml" | "json" | "bash" | "log" | string
  className?: string
  minHeight?: string
  maxHeight?: string
  placeholder?: string
  readOnly?: boolean
  showLineNumbers?: boolean
  showCopy?: boolean
  showSave?: boolean
  onSave?: () => void
  isSaved?: boolean
  /** Checks the text without saving it, and rejects with the mistake it found. */
  onValidate?: () => Promise<unknown>
  /** Why the last save failed. It shows where a check shows its mistake. */
  error?: string | null
  title?: string
}

export function CodeEditor({
  value,
  onChange,
  language,
  className,
  minHeight = "min-h-[320px]",
  maxHeight = "max-h-[550px]",
  placeholder,
  readOnly = false,
  showLineNumbers = true,
  showCopy = true,
  showSave = false,
  onSave,
  isSaved = false,
  onValidate,
  error,
  title,
}: CodeEditorProps) {
  const [copied, setCopied] = React.useState(false)
  const [checking, setChecking] = React.useState(false)
  // The result is shown while the text is still the one that was checked.
  const [checked, setChecked] = React.useState<{
    value: string
    error: string | null
  } | null>(null)
  const result = error ? { error } : checked?.value === value ? checked : null

  const handleValidate = async () => {
    if (!onValidate) return
    setChecking(true)
    try {
      await onValidate()
      setChecked({ value, error: null })
    } catch (err) {
      setChecked({
        value,
        error: err instanceof Error ? err.message : "Could not check the file",
      })
    } finally {
      setChecking(false)
    }
  }

  const highlightedHtml = React.useMemo(() => {
    try {
      const langKey =
        language === "yml"
          ? "yaml"
          : language === "dockerfile"
            ? "docker"
            : language
      const grammar =
        Prism.languages[langKey] ||
        Prism.languages.dotenv ||
        Prism.languages.json
      return Prism.highlight(value || "", grammar, langKey)
    } catch {
      return value || ""
    }
  }, [value, language])

  const lines = React.useMemo(() => {
    const split = (value || "").split("\n")
    return split.length === 0 ? [""] : split
  }, [value])

  const handleKeyDown = (e: React.KeyboardEvent<HTMLTextAreaElement>) => {
    if (e.key === "Tab") {
      e.preventDefault()
      const textarea = e.currentTarget
      const start = textarea.selectionStart
      const end = textarea.selectionEnd
      const updated = value.substring(0, start) + "  " + value.substring(end)
      onChange(updated)
      requestAnimationFrame(() => {
        textarea.selectionStart = textarea.selectionEnd = start + 2
      })
    }

    if ((e.metaKey || e.ctrlKey) && e.key === "s") {
      e.preventDefault()
      onSave?.()
    }
  }

  const handleCopy = async () => {
    if (await copyToClipboard(value)) {
      setCopied(true)
      setTimeout(() => setCopied(false), 2000)
    }
  }

  return (
    <div
      className={cn(
        "group relative flex flex-col border border-border bg-card",
        className
      )}
    >
      {/* Editor Top Toolbar */}
      <div className="flex flex-wrap items-center justify-between gap-2 border-b border-border bg-muted/30 px-3.5 py-2">
        <div className="flex min-w-0 items-center gap-2">
          {title && (
            <span className="truncate font-mono text-xs font-semibold text-foreground">
              {title}
            </span>
          )}
          <span className="border border-border/80 bg-background/80 px-1.5 py-0.5 tk-label text-muted-foreground">
            {language}
          </span>
        </div>

        <div className="flex items-center gap-2">
          {showCopy && (
            <Button
              type="button"
              size="sm"
              variant="outline"
              onClick={handleCopy}

              title={copied ? "Copied content" : "Copy content"}
              aria-label={copied ? "Copied content" : "Copy content"}
            >
              {copied ? (
                <>
                  <CheckIcon className="size-3.5 text-emerald-500" />
                  <span>Copied</span>
                </>
              ) : (
                <>
                  <CopyIcon className="size-3.5 text-muted-foreground" />
                  <span>Copy</span>
                </>
              )}
            </Button>
          )}

          {onValidate && (
            <Button
              type="button"
              size="sm"
              variant="outline"
              onClick={() => void handleValidate()}
              disabled={checking}
            >
              {checking ? "Checking..." : "Validate"}
            </Button>
          )}

          {showSave && onSave && (
            <Button type="button" size="sm" onClick={onSave}>
              {isSaved ? (
                <>
                  <CheckIcon className="size-3.5 text-emerald-500" />
                  <span>Saved</span>
                </>
              ) : (
                <>
                  <FloppyDiskIcon className="size-3.5" />
                  <span>Save</span>
                </>
              )}
            </Button>
          )}
        </div>
      </div>

      {result &&
        (result.error ? (
          <div
            role="alert"
            className="flex items-start gap-2 border-b border-rose-500/40 bg-rose-500/10 px-3.5 py-2 text-xs text-rose-500"
          >
            <WarningIcon className="mt-0.5 size-3.5 shrink-0" />
            <span>{result.error}</span>
          </div>
        ) : (
          <div
            role="status"
            className="flex items-center gap-2 border-b border-border px-3.5 py-2 text-xs text-emerald-600 dark:text-emerald-400"
          >
            <CheckIcon className="size-3.5 shrink-0" />
            <span>No mistakes found</span>
          </div>
        ))}

      {/* Editor Body: one scroll container. The gutter and the highlighted layer
          sit in normal flow, the textarea lies over them at the same size, so
          nothing needs scroll syncing. */}
      <div
        data-slot="code-editor-scroll"
        className={cn(
          "relative flex-1 overflow-auto font-mono text-xs leading-[20px]",
          minHeight,
          maxHeight
        )}
      >
        <div className={cn("flex w-max min-w-full", minHeight)}>
          {showLineNumbers && (
            <div
              data-slot="code-editor-gutter"
              aria-hidden="true"
              className="sticky left-0 z-10 w-10 shrink-0 border-r border-border bg-muted py-3 pr-2.5 text-right text-muted-foreground select-none"
            >
              {lines.map((_, i) => (
                <div key={i} className="h-[20px]">
                  {i + 1}
                </div>
              ))}
            </div>
          )}

          <div className="relative flex-1">
            <pre
              aria-hidden="true"
              className="syntax-highlighter pointer-events-none m-0 px-3.5 py-3 font-mono text-xs leading-[20px] text-foreground select-none"
              style={{
                tabSize: 2,
                whiteSpace: "pre",
                fontVariantLigatures: "none",
              }}
              dangerouslySetInnerHTML={{
                __html: highlightedHtml + (value.endsWith("\n") ? "\n " : ""),
              }}
            />

            <textarea
              value={value}
              onChange={(e) => onChange(e.target.value)}
              onKeyDown={handleKeyDown}
              placeholder={placeholder}
              readOnly={readOnly}
              spellCheck={false}
              wrap="off"
              className="absolute inset-0 block size-full resize-none overflow-hidden border-0 bg-transparent px-3.5 py-3 font-mono text-xs leading-[20px] text-transparent caret-foreground selection:bg-primary/25 selection:text-foreground focus:outline-none"
              style={{
                tabSize: 2,
                whiteSpace: "pre",
                fontVariantLigatures: "none",
              }}
            />
          </div>
        </div>
      </div>

      {/* Footer Hints */}
      <div className="flex items-center justify-between border-t border-border/60 bg-muted/15 px-3 py-1.5 font-mono text-xs text-muted-foreground">
        <span>
          {language === "dotenv"
            ? "KEY=VALUE format (supports # comments)"
            : `${language} syntax highlighted`}
        </span>
        <div className="flex items-center gap-3">
          <span>{lines.length} lines</span>
          <span>Tab to indent</span>
          {showSave && <span>Cmd/Ctrl+S to save</span>}
        </div>
      </div>
    </div>
  )
}
