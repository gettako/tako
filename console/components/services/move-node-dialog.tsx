"use client"

import * as React from "react"
import { useMutation, useQuery } from "@tanstack/react-query"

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
import {
  moveServiceToNode,
  previewMoveToNode,
} from "@/services/services.service"
import type { ProjectService } from "@/types/platform"

export function MoveNodeDialog({
  service,
  open,
  onOpenChange,
}: {
  service: ProjectService
  open: boolean
  onOpenChange: (open: boolean) => void
}) {
  const { nodes, refresh } = usePlatformData()
  const [target, setTarget] = React.useState("")
  const options = nodes
    .filter((n) => n.id !== service.targetNodeId)
    .map((n) => ({ value: n.id, label: n.name, description: n.publicIp }))
  const targetName = nodes.find((n) => n.id === target)?.name
  const currentName =
    nodes.find((n) => n.id === service.targetNodeId)?.name ??
    service.targetNodeId

  const preview = useQuery({
    queryKey: ["service-move-node-preview", service.id, target],
    queryFn: () => previewMoveToNode(service.id, target),
    enabled: open && target !== "",
    retry: false,
    gcTime: 0,
  })
  const move = useMutation({
    mutationFn: () => moveServiceToNode(service.id, target),
    onSuccess: refresh,
  })
  const blocked = (preview.data?.blockers.length ?? 0) > 0
  const elsewhere =
    preview.data?.domains.filter((d) => d.dns.status !== "resolves_here") ?? []

  return (
    <Dialog
      open={open}
      onOpenChange={(next) => {
        if (!next) {
          setTarget("")
          move.reset()
        }
        onOpenChange(next)
      }}
    >
      <DialogContent className="max-w-md">
        <DialogHeader>
          <DialogTitle>Move {service.name} to another node</DialogTitle>
          <DialogDescription className="text-xs">
            Tako deploys it on the new node and waits until it is healthy, then
            removes it from {currentName}. If that deploy fails, it keeps
            running where it is.
          </DialogDescription>
        </DialogHeader>

        {move.isSuccess ? (
          <output className="text-xs text-foreground">
            The move to {targetName} has started. Follow it under Deployments.
          </output>
        ) : (
          <div className="space-y-4 text-xs">
            <SearchableSelect
              options={options}
              value={target}
              onChange={setTarget}
              placeholder={
                options.length === 0 ? "No other node" : "Choose a node"
              }
              searchPlaceholder="Search nodes"
              disabled={options.length === 0 || move.isPending}
              aria-label="Target node"
            />

            {target !== "" && preview.isPending && (
              <p className="text-muted-foreground">Checking...</p>
            )}
            {blocked && (
              <div role="alert" className="space-y-1 text-destructive">
                <p className="font-semibold">It cannot move there:</p>
                <ul className="list-disc space-y-1 pl-4">
                  {preview.data?.blockers.map((reason) => (
                    <li key={reason}>{reason}</li>
                  ))}
                </ul>
              </div>
            )}
            {elsewhere.length > 0 && (
              <div className="space-y-1 border border-border p-3">
                <p className="font-semibold text-amber-700 dark:text-amber-500">
                  These domains stop working after the move until their DNS
                  points to {targetName}:
                </p>
                <ul className="space-y-1 text-muted-foreground">
                  {elsewhere.map((d) => (
                    <li key={d.domain} className="break-words">
                      {d.domain}{" "}
                      {d.dns.resolvedIps.length > 0
                        ? `points to ${d.dns.resolvedIps.join(", ")}`
                        : "does not resolve"}
                      .{d.dns.record && ` Create ${d.dns.record}.`}
                    </li>
                  ))}
                </ul>
              </div>
            )}
            {(preview.error || move.error) && (
              <p role="alert" className="text-destructive">
                {(move.error ?? preview.error)?.message}
              </p>
            )}
          </div>
        )}

        <DialogFooter>
          <Button
            type="button"
            variant="outline"
            size="sm"
            className="text-xs"
            onClick={() => onOpenChange(false)}
          >
            {move.isSuccess ? "Close" : "Cancel"}
          </Button>
          {!move.isSuccess && (
            <Button
              type="button"
              size="sm"
              className="text-xs"
              disabled={!preview.data || blocked || move.isPending}
              onClick={() => move.mutate()}
            >
              {move.isPending ? "Starting..." : "Move"}
            </Button>
          )}
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
