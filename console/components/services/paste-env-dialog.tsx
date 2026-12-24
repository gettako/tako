"use client"

import * as React from "react"
import { ClipboardTextIcon } from "@phosphor-icons/react"

import { Checkbox } from "@/components/ui/checkbox"
import { Button } from "@/components/ui/button"
import {
  Dialog,
  DialogClose,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog"
import { Textarea } from "@/components/ui/textarea"
import { cn } from "@/lib/utils"
import {
  applyEnvPaste,
  parseDotenv,
  previewEnvPaste,
  SECRET_MASK,
  type SaveEnvVarItem,
} from "@/services/env.service"

export function PasteEnvDialog({
  open,
  onOpenChange,
  current,
  onApply,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
  current: SaveEnvVarItem[]
  onApply: (next: SaveEnvVarItem[]) => void
}) {
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-2xl">
        <DialogHeader>
          <DialogTitle className="flex items-center gap-2">
            <ClipboardTextIcon className="size-4 shrink-0 text-primary" />
            <span className="min-w-0 break-words">Paste .env</span>
          </DialogTitle>
        </DialogHeader>
        <PasteEnvForm
          current={current}
          onApply={(next) => {
            onApply(next)
            onOpenChange(false)
          }}
        />
      </DialogContent>
    </Dialog>
  )
}

function PasteEnvForm({
  current,
  onApply,
}: {
  current: SaveEnvVarItem[]
  onApply: (next: SaveEnvVarItem[]) => void
}) {
  const [text, setText] = React.useState("")
  const [showSecrets, setShowSecrets] = React.useState(false)
  const [deleteMissing, setDeleteMissing] = React.useState(false)

  const { items, errors } = React.useMemo(
    () => parseDotenv(text, current),
    [text, current]
  )
  const preview = React.useMemo(
    () => previewEnvPaste(current, items),
    [current, items]
  )
  const deletes = deleteMissing ? preview.missing.length : 0
  const changes = preview.added.length + preview.overwritten.length + deletes
  const hasPaste = items.length > 0 || errors.length > 0

  const groups = [
    {
      label: "Added",
      items: preview.added,
      className: "text-emerald-700 dark:text-emerald-400",
    },
    {
      label: "Changed",
      items: preview.overwritten,
      className: "text-amber-700 dark:text-amber-400",
    },
    {
      label: "Unchanged",
      items: preview.unchanged,
      className: "text-muted-foreground",
    },
    {
      label: deleteMissing ? "Deleted" : "Not in the paste, kept",
      items: preview.missing,
      className: deleteMissing ? "text-destructive" : "text-muted-foreground",
    },
  ].filter((group) => group.items.length > 0)

  return (
    <>
      <div className="-mx-1 max-h-[65vh] space-y-4 overflow-y-auto px-1 py-2">
        <Textarea
          value={text}
          onChange={(e) => setText(e.target.value)}
          placeholder={"KEY=value\nOTHER=value"}
          aria-label="Pasted .env"
          aria-invalid={errors.length > 0}
          spellCheck={false}
          className="max-h-60 min-h-32 font-mono"
        />

        {errors.length > 0 && (
          <ul role="alert" className="space-y-1 text-xs text-destructive">
            {errors.map((error) => (
              <li key={error.line}>
                Line {error.line}: {error.message}
              </li>
            ))}
          </ul>
        )}

        {hasPaste &&
          groups.map((group) => (
            <section key={group.label} aria-label={group.label}>
              <h3 className={cn("text-xs font-semibold", group.className)}>
                {group.label} ({group.items.length})
              </h3>
              <ul className="mt-1 divide-y divide-border border-y border-border font-mono text-xs">
                {group.items.map((item) => (
                  <li key={item.key} className="flex gap-3 py-1.5">
                    <span className="w-2/5 shrink-0 break-all">{item.key}</span>
                    <span className="min-w-0 break-all whitespace-pre-wrap text-muted-foreground">
                      {item.isSecret && !showSecrets ? SECRET_MASK : item.value}
                    </span>
                  </li>
                ))}
              </ul>
            </section>
          ))}

        {hasPaste && (
          <div className="flex flex-wrap gap-x-6 gap-y-2 text-xs">
            {items.some((item) => item.isSecret) && (
              <label className="flex cursor-pointer items-center gap-2">
                <Checkbox
                  checked={showSecrets}
                  onChange={(e) => setShowSecrets(e.target.checked)}
                />
                Show secret values
              </label>
            )}
            {preview.missing.length > 0 && (
              <label className="flex cursor-pointer items-center gap-2">
                <Checkbox
                  checked={deleteMissing}
                  onChange={(e) => setDeleteMissing(e.target.checked)}
                />
                Delete variables not in the paste
              </label>
            )}
          </div>
        )}
      </div>

      <DialogFooter className="gap-2 sm:gap-3">
        <DialogClose
          render={
            <Button variant="outline" size="sm">
              Cancel
            </Button>
          }
        />
        <Button
          size="sm"
          disabled={items.length === 0 || errors.length > 0 || changes === 0}
          onClick={() =>
            onApply(applyEnvPaste(current, preview, deleteMissing))
          }
        >
          {changes === 1 ? "Apply 1 change" : `Apply ${changes} changes`}
        </Button>
      </DialogFooter>
    </>
  )
}
