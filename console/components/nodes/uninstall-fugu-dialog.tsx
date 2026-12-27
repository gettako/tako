"use client"

import * as React from "react"
import { TrashIcon } from "@phosphor-icons/react"

import { Button } from "@/components/ui/button"
import { Checkbox } from "@/components/ui/checkbox"
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog"
import type { FuguChange } from "@/hooks/use-fugu"
import { cn } from "@/lib/utils"

export function UninstallFuguDialog({
  nodeName,
  onConfirm,
  onClose,
}: {
  nodeName: string
  onConfirm: (change: FuguChange) => void
  onClose: () => void
}) {
  return (
    <UninstallDialog
      title={`Uninstall Fugu from ${nodeName}?`}
      description="This also uninstalls CrowdSec. The services stay online, but their requests are no longer checked."
      keep="A later installation continues with the settings of each service and the caught requests. Services in Block mode block attacks again at once."
      purge="Also deletes the Fugu settings and caught requests of all services on this node, and both images. This cannot be undone."
      onConfirm={onConfirm}
      onClose={onClose}
    />
  )
}

/** Asks whether the data stays. */
export function UninstallDialog({
  title,
  description,
  keep,
  purge,
  onConfirm,
  onClose,
}: {
  title: string
  description: string
  /** What stays, and what goes. */
  keep: string
  purge: string
  onConfirm: (change: "remove" | "purge") => void
  onClose: () => void
}) {
  const choices = [
    { id: "remove", label: "Keep settings and data", hint: keep },
    { id: "purge", label: "Delete everything", hint: purge },
  ] as const
  const [choice, setChoice] = React.useState<"remove" | "purge">("remove")

  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent className="sm:max-w-md">
        <form
          onSubmit={(e) => {
            e.preventDefault()
            onConfirm(choice)
            onClose()
          }}
          className="space-y-4"
        >
          <DialogHeader>
            <DialogTitle className="flex items-center gap-2 text-destructive">
              <TrashIcon className="size-4 shrink-0" />
              {title}
            </DialogTitle>
            <DialogDescription className="text-xs">
              {description}
            </DialogDescription>
          </DialogHeader>

          <fieldset className="space-y-2">
            <legend className="sr-only">Settings and data</legend>
            {choices.map(({ id, label, hint }) => (
              <label
                key={id}
                htmlFor={`fugu-${id}`}
                className={cn(
                  "flex cursor-pointer items-start gap-2.5 border p-3 text-xs",
                  choice !== id
                    ? "border-border"
                    : id === "purge"
                      ? "border-destructive/50 bg-destructive/5"
                      : "border-primary/50 bg-primary/5"
                )}
              >
                <Checkbox
                  id={`fugu-${id}`}
                  type="radio"
                  name="fugu-data"
                  className="mt-0.5"
                  checked={choice === id}
                  onChange={() => setChoice(id)}
                />
                <span className="space-y-1">
                  <span className="block font-medium text-foreground">
                    {label}
                  </span>
                  <span className="block leading-relaxed text-muted-foreground">
                    {hint}
                  </span>
                </span>
              </label>
            ))}
          </fieldset>

          <DialogFooter>
            <Button
              type="button"
              variant="outline"
              size="sm"
              className="max-sm:min-h-11"
              onClick={onClose}
            >
              Cancel
            </Button>
            <Button
              type="submit"
              variant="destructive"
              size="sm"
              className="max-sm:min-h-11"
            >
              {choice === "purge" ? "Uninstall and delete" : "Uninstall"}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}
