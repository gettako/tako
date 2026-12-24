"use client"

import * as React from "react"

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
          <DialogTitle className="break-words">{options?.title}</DialogTitle>
          <DialogDescription>{options?.description}</DialogDescription>
        </DialogHeader>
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
