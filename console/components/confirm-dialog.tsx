"use client"

import * as React from "react"
import { QuestionIcon, WarningIcon } from "@phosphor-icons/react"

import { Button } from "@/components/ui/button"
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog"
import { setConfirmHandler, type ConfirmOptions } from "@/lib/confirm"
import { cn } from "@/lib/utils"

export function ConfirmDialog() {
  const [open, setOpen] = React.useState(false)
  const [options, setOptions] = React.useState<ConfirmOptions | null>(null)
  const resolve = React.useRef<((answer: boolean) => void) | null>(null)

  const answer = (value: boolean) => {
    setOpen(false)
    resolve.current?.(value)
    resolve.current = null
  }

  React.useEffect(() => {
    setConfirmHandler((next) => {
      resolve.current?.(false)
      setOptions(next)
      setOpen(true)
      return new Promise((done) => {
        resolve.current = done
      })
    })
    return () => setConfirmHandler(null)
  }, [])

  return (
    <Dialog open={open} onOpenChange={(next) => !next && answer(false)}>
      <DialogContent className="sm:max-w-md">
        <DialogHeader>
          <DialogTitle
            className={cn(
              "flex items-center gap-2",
              options?.destructive && "text-destructive"
            )}
          >
            {options?.destructive ? (
              <WarningIcon className="size-4 shrink-0" />
            ) : (
              <QuestionIcon className="size-4 shrink-0 text-primary" />
            )}
            <span className="min-w-0 break-words">{options?.title}</span>
          </DialogTitle>
          <DialogDescription>{options?.description}</DialogDescription>
        </DialogHeader>
        {options?.warning && (
          <p
            role="alert"
            className="flex items-start gap-2 border border-border p-3 text-sm text-foreground"
          >
            <WarningIcon
              aria-hidden="true"
              className="mt-0.5 size-4 shrink-0 text-amber-600 dark:text-amber-400"
            />
            {options.warning}
          </p>
        )}
        <DialogFooter>
          <Button
            type="button"
            variant="outline"
            size="sm"
            onClick={() => answer(false)}
          >
            Cancel
          </Button>
          <Button
            type="button"
            variant={options?.destructive ? "destructive" : "default"}
            size="sm"
            onClick={() => answer(true)}
          >
            {options?.label}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
