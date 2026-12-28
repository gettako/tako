"use client"

import * as React from "react"
import { PencilSimpleIcon } from "@phosphor-icons/react"

import { Button } from "@/components/ui/button"
import {
  Dialog,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog"
import { Input } from "@/components/ui/input"
import { usePlatformData } from "@/context/platform-data-context"
import { useUpdateNode } from "@/hooks/use-nodes"
import type { ClusterNode } from "@/types/platform"

const MAX_NAME = 64

/** The name the console shows for a node. Empty gives it its hostname back. */
export function RenameNodeDialog({
  node,
  open,
  onOpenChange,
}: {
  node: ClusterNode
  open: boolean
  onOpenChange: (open: boolean) => void
}) {
  const { refresh } = usePlatformData()
  const update = useUpdateNode()
  const [name, setName] = React.useState(node.name)
  const [error, setError] = React.useState<string | null>(null)

  // Start from the saved name each time the dialog opens.
  const [wasOpen, setWasOpen] = React.useState(open)
  if (open !== wasOpen) {
    setWasOpen(open)
    if (open) {
      setName(node.name)
      setError(null)
    }
  }

  const save = async (e: React.FormEvent) => {
    e.preventDefault()
    try {
      await update.mutateAsync({ id: node.id, updates: { name: name.trim() } })
      await refresh()
      onOpenChange(false)
    } catch (err) {
      setError(err instanceof Error ? err.message : "Could not rename")
    }
  }

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="max-w-sm">
        <form onSubmit={save} noValidate className="space-y-4">
          <DialogHeader>
            <DialogTitle className="flex items-center gap-2">
              <PencilSimpleIcon className="size-4 shrink-0 text-primary" />
              Rename node
            </DialogTitle>
          </DialogHeader>
          <label className="block text-xs">
            <span className="font-medium text-foreground">Name</span>
            <Input
              value={name}
              onChange={(e) => {
                setName(e.target.value)
                setError(null)
              }}
              placeholder={node.hostname || node.id}
              maxLength={MAX_NAME}
              disabled={update.isPending}
              className="mt-1"
            />
            {node.hostname && (
              <span className="mt-1 block text-muted-foreground">
                Leave it empty to show the hostname, {node.hostname}.
              </span>
            )}
          </label>
          {error && (
            <p role="alert" className="text-xs text-destructive">
              {error}
            </p>
          )}
          <DialogFooter>
            <Button type="submit" size="sm" disabled={update.isPending}>
              {update.isPending ? "Saving..." : "Save"}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}
