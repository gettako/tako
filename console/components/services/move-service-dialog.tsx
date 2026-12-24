"use client"

import * as React from "react"
import { ArrowsLeftRightIcon } from "@phosphor-icons/react"
import { useQuery } from "@tanstack/react-query"

import { Button } from "@/components/ui/button"
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog"
import { SearchableSelect } from "@/components/ui/searchable-select"
import { usePlatformData } from "@/context/platform-data-context"
import { moveService, previewMoveService } from "@/services/services.service"
import type { ProjectService } from "@/types/platform"

function KeyList({ title, keys }: { title: string; keys: string[] }) {
  if (keys.length === 0) return null
  return (
    <div>
      <div className="text-xs font-semibold text-foreground">
        {title} ({keys.length})
      </div>
      <div className="mt-1 flex flex-wrap gap-1">
        {keys.map((k) => (
          <code
            key={k}
            className="border border-border bg-muted/40 px-1.5 py-0.5 font-mono text-[10.5px]"
          >
            {k}
          </code>
        ))}
      </div>
    </div>
  )
}

interface MoveServiceDialogProps {
  service: ProjectService
  open: boolean
  onOpenChange: (open: boolean) => void
  onMoved?: (projectId: string) => void
}

export function MoveServiceDialog({
  service,
  open,
  onOpenChange,
  onMoved,
}: MoveServiceDialogProps) {
  const { projects, refresh } = usePlatformData()
  const [target, setTarget] = React.useState("")
  const [error, setError] = React.useState<string | null>(null)
  const [moving, setMoving] = React.useState(false)

  const options = projects
    .filter((p) => p.id !== service.projectId)
    .map((p) => ({ value: p.id, label: p.name, description: p.environment }))

  const preview = useQuery({
    queryKey: ["service-move-preview", service.id, target],
    queryFn: () => previewMoveService(service.id, target),
    enabled: open && target !== "",
    retry: false,
  })

  const changes =
    preview.data &&
    preview.data.gained.length +
      preview.data.lost.length +
      preview.data.changed.length

  const confirm = async () => {
    setMoving(true)
    setError(null)
    try {
      await moveService(service.id, target)
      await refresh()
      onOpenChange(false)
      onMoved?.(target)
    } catch (err) {
      setError(
        err instanceof Error ? err.message : "Could not move the service"
      )
    } finally {
      setMoving(false)
    }
  }

  return (
    <Dialog
      open={open}
      onOpenChange={(next) => {
        if (!next) {
          setTarget("")
          setError(null)
        }
        onOpenChange(next)
      }}
    >
      <DialogContent className="max-w-md">
        <DialogHeader>
          <DialogTitle className="flex items-center gap-2">
            <ArrowsLeftRightIcon className="size-4 shrink-0 text-primary" />
            <span className="min-w-0 break-words">
              Move {service.name} to another project
            </span>
          </DialogTitle>
          <DialogDescription className="text-xs">
            Only the grouping changes. The container keeps running and serving,
            and its domains, volumes and deployment history stay as they are.
          </DialogDescription>
        </DialogHeader>

        <div className="space-y-4">
          <SearchableSelect
            options={options}
            value={target}
            onChange={setTarget}
            placeholder={
              options.length === 0 ? "No other project" : "Choose a project"
            }
            disabled={options.length === 0}
            aria-label="Target project"
          />

          {target !== "" && preview.isError && (
            <p role="alert" className="text-xs text-destructive">
              {preview.error instanceof Error
                ? preview.error.message
                : "Could not check the move"}
            </p>
          )}

          {preview.data && (
            <div className="space-y-3 border border-border p-3 text-xs">
              <p className="text-muted-foreground">
                {changes === 0
                  ? "The shared environment variables are the same in both projects."
                  : "Shared environment variables change on the next deploy. Variables set on the service itself are not affected."}
              </p>
              <KeyList
                title="Added from the new project"
                keys={preview.data.gained}
              />
              <KeyList title="No longer applied" keys={preview.data.lost} />
              <KeyList
                title="Different value in the new project"
                keys={preview.data.changed}
              />
            </div>
          )}

          {error && (
            <p role="alert" className="text-xs text-destructive">
              {error}
            </p>
          )}
        </div>

        <DialogFooter>
          <Button
            type="button"
            variant="outline"
            size="sm"
            onClick={() => onOpenChange(false)}
          >
            Cancel
          </Button>
          <Button
            type="button"
            size="sm"
            onClick={confirm}
            disabled={!preview.data || moving}
          >
            {moving ? "Moving..." : "Move service"}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
