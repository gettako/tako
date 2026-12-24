"use client"

import * as React from "react"
import { TrashIcon } from "@phosphor-icons/react"

import { Button } from "@/components/ui/button"
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog"
import { Input } from "@/components/ui/input"
import { usePlatformData } from "@/context/platform-data-context"
import { failureMessage } from "@/lib/failure"
import type { ProjectService } from "@/types/platform"

export function DeleteServiceDialog({
  service,
  onClose,
  onDeleted,
}: {
  service: ProjectService | null
  onClose: () => void
  onDeleted?: () => void
}) {
  const { deleteService } = usePlatformData()
  const [typed, setTyped] = React.useState("")
  const [error, setError] = React.useState("")
  const [isDeleting, setIsDeleting] = React.useState(false)

  const close = () => {
    if (isDeleting) return
    setTyped("")
    setError("")
    onClose()
  }

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!service || typed !== service.name || isDeleting) return
    setError("")
    setIsDeleting(true)
    try {
      await deleteService(service.id)
      setTyped("")
      onClose()
      onDeleted?.()
    } catch (err) {
      setError(failureMessage("delete the service", err))
    } finally {
      setIsDeleting(false)
    }
  }

  return (
    <Dialog open={service !== null} onOpenChange={(open) => !open && close()}>
      <DialogContent className="sm:max-w-md">
        <form className="contents" onSubmit={handleSubmit}>
          <DialogHeader>
            <DialogTitle className="flex items-center gap-2 text-destructive">
              <TrashIcon className="size-4 shrink-0" />
              <span className="min-w-0 break-words">
                Delete {service?.name}?
              </span>
            </DialogTitle>
            <DialogDescription>
              Its containers stop, and its routes, domains and metric history
              are deleted. This cannot be undone.
            </DialogDescription>
          </DialogHeader>
          <div className="space-y-1.5">
            <label
              htmlFor="delete-service-confirmation"
              className="text-xs font-medium text-foreground"
            >
              Type the service name to confirm
            </label>
            <Input
              id="delete-service-confirmation"
              value={typed}
              onChange={(e) => setTyped(e.target.value)}
              placeholder={service?.name}
              autoComplete="off"
              className="font-mono text-xs"
            />
          </div>
          {error && (
            <p role="alert" className="text-xs text-destructive">
              {error}
            </p>
          )}
          <DialogFooter>
            <Button
              type="button"
              variant="outline"
              size="sm"
              disabled={isDeleting}
              onClick={close}
            >
              Cancel
            </Button>
            <Button
              type="submit"
              variant="destructive"
              size="sm"
              disabled={typed !== service?.name || isDeleting}
            >
              {isDeleting ? "Deleting..." : "Delete service"}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}
