"use client"

import * as React from "react"
import { CheckIcon, CopyIcon, FileTextIcon } from "@phosphor-icons/react"

import { Button } from "@/components/ui/button"
import {
  Dialog,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog"
import { useNodeReport } from "@/hooks/use-nodes"
import { copyToClipboard } from "@/lib/clipboard"
import type { ClusterNode } from "@/types/platform"

/** The state of a node as Markdown, to paste into an issue. */
export function NodeReportDialog({
  node,
  open,
  onOpenChange,
}: {
  node: ClusterNode
  open: boolean
  onOpenChange: (open: boolean) => void
}) {
  const {
    data: report,
    error,
    isFetching,
    refetch,
  } = useNodeReport(node.id, open)
  const [copied, setCopied] = React.useState(false)

  const copy = async () => {
    if (!report || !(await copyToClipboard(report))) return
    setCopied(true)
    setTimeout(() => setCopied(false), 2000)
  }

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-2xl">
        <DialogHeader>
          <DialogTitle className="flex items-center gap-2">
            <FileTextIcon className="size-4 shrink-0 text-primary" />
            Diagnostics
          </DialogTitle>
        </DialogHeader>
        <p className="text-xs text-muted-foreground">
          It has no environment variables, secrets or logs, but it does name
          your containers and domains.
        </p>
        {isFetching ? (
          <output className="block py-10 text-center text-xs">
            Checking the node...
          </output>
        ) : error ? (
          <p role="alert" className="text-xs text-destructive">
            {error.message}
          </p>
        ) : (
          <pre
            aria-label="Report"
            className="max-h-[55svh] overflow-auto border bg-muted/30 p-3 font-mono text-xs break-words whitespace-pre-wrap"
          >
            {report}
          </pre>
        )}
        <DialogFooter>
          <Button
            variant="outline"
            size="sm"
            disabled={isFetching}
            onClick={() => void refetch()}
          >
            Check again
          </Button>
          <Button
            size="sm"
            disabled={isFetching || !report}
            onClick={() => void copy()}
          >
            {copied ? <CheckIcon /> : <CopyIcon />}
            {copied ? "Copied" : "Copy report"}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
