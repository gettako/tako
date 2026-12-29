"use client"

import * as React from "react"
import { CheckIcon, CopyIcon } from "@phosphor-icons/react"

import { Button } from "@/components/ui/button"
import { copyToClipboard } from "@/lib/clipboard"
import { Prism } from "@/lib/prism"
import { cn } from "@/lib/utils"

interface CodeHighlighterProps {
  code: string
  language: "json" | "dotenv" | "bash" | "yaml" | "docker" | "log" | string
  className?: string
  showCopy?: boolean
  maxHeight?: string
  showLineNumbers?: boolean
}

export function CodeHighlighter({
  code,
  language,
  className,
  showCopy = true,
  maxHeight = "max-h-72",
  showLineNumbers = false,
}: CodeHighlighterProps) {
  const [copied, setCopied] = React.useState(false)

  const highlightedHtml = React.useMemo(() => {
    try {
      const langKey =
        language === "yml"
          ? "yaml"
          : language === "dockerfile"
            ? "docker"
            : language
      const grammar = Prism.languages[langKey] || Prism.languages.json
      return Prism.highlight(code || "", grammar, langKey)
    } catch {
      return code || ""
    }
  }, [code, language])

  const handleCopy = async () => {
    if (await copyToClipboard(code)) {
      setCopied(true)
      setTimeout(() => setCopied(false), 2000)
    }
  }

  const lines = React.useMemo(() => (code || "").split("\n"), [code])

  return (
    <div
      className={cn(
        "relative border border-border bg-muted/30 text-xs text-foreground dark:bg-muted/15",
        className
      )}
    >
      {showCopy && (
        <div className="flex justify-end px-2.5 pt-2.5 sm:absolute sm:top-2.5 sm:right-2.5 sm:z-10 sm:p-0">
          <Button
            type="button"
            size="sm"
            variant="outline"
            onClick={handleCopy}
            className="border-border/80 bg-background/80 hover:bg-background"
            title={copied ? "Copied code" : "Copy code"}
            aria-label={copied ? "Copied code" : "Copy code"}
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
        </div>
      )}

      <div
        className={cn(
          "[scrollbar-gutter:stable] overflow-auto p-3.5 font-mono text-[11.5px] leading-relaxed",
          maxHeight
        )}
      >
        {showLineNumbers ? (
          <div className="flex font-mono">
            <div className="mr-3 text-right font-mono text-muted-foreground/40 select-none">
              {lines.map((_, i) => (
                <div key={i}>{i + 1}</div>
              ))}
            </div>
            <pre
              className="syntax-highlighter flex-1 overflow-x-auto text-foreground"
              dangerouslySetInnerHTML={{ __html: highlightedHtml }}
            />
          </div>
        ) : (
          <pre
            className="syntax-highlighter overflow-x-auto text-foreground"
            dangerouslySetInnerHTML={{ __html: highlightedHtml }}
          />
        )}
      </div>
    </div>
  )
}
