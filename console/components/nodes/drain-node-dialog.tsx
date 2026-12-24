"use client"

import * as React from "react"
import { ArrowsLeftRightIcon } from "@phosphor-icons/react"
import { useMutation, useQuery } from "@tanstack/react-query"

import { DomainDnsWarning } from "@/components/nodes/domain-dns-warning"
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
import {
  drainNode,
  previewDrain,
  type DrainService,
} from "@/services/nodes.service"
import type { ClusterNode } from "@/types/platform"

function Staying({ services }: { services: DrainService[] }) {
  const staying = services.filter((s) => s.blockers.length > 0)
  if (staying.length === 0) return null
  return (
    <div className="space-y-1">
      <p className="font-semibold text-foreground">Stays on this node:</p>
      <ul className="space-y-1 text-muted-foreground">
        {staying.map((s) => (
          <li key={s.id} className="break-words">
            <span className="text-foreground">{s.name}</span>:{" "}
            {s.blockers.join("; ")}
          </li>
        ))}
      </ul>
    </div>
  )
}

export function DrainNodeDialog({
  node,
  nodes,
  open,
  onOpenChange,
  onDrained,
}: {
  node: ClusterNode
  nodes: ClusterNode[]
  open: boolean
  onOpenChange: (open: boolean) => void
  onDrained: () => void
}) {
  const [target, setTarget] = React.useState("")
  const options = nodes
    .filter((n) => n.id !== node.id && !n.draining)
    .map((n) => ({ value: n.id, label: n.name, description: n.publicIp }))
  const targetName = nodes.find((n) => n.id === target)?.name
  const hasServices = node.servicesCount > 0

  const preview = useQuery({
    queryKey: ["node-drain-preview", node.id, target],
    queryFn: () => previewDrain(node.id, target),
    enabled: open && target !== "",
    retry: false,
    gcTime: 0,
  })
  const drain = useMutation({
    mutationFn: () => drainNode(node.id, target),
    onSuccess: onDrained,
  })
  const moving =
    preview.data?.services.filter((s) => s.blockers.length === 0) ?? []
  const started = drain.data?.filter((s) => s.deploymentId) ?? []
  // Marking the node needs no target; a node already marked needs something to move.
  const ready = target
    ? Boolean(preview.data) && (!node.draining || moving.length > 0)
    : !node.draining

  return (
    <Dialog
      open={open}
      onOpenChange={(next) => {
        if (!next) {
          setTarget("")
          drain.reset()
        }
        onOpenChange(next)
      }}
    >
      <DialogContent className="max-w-md">
        <DialogHeader>
          <DialogTitle className="flex items-center gap-2">
            <ArrowsLeftRightIcon className="size-4 shrink-0 text-primary" />
            <span className="min-w-0 break-words">
              {node.draining
                ? `Move services off ${node.name}`
                : `Drain ${node.name}`}
            </span>
          </DialogTitle>
          <DialogDescription className="text-xs">
            {!node.draining &&
              "Nothing new is deployed to this node until you stop draining it. "}
            {hasServices &&
              "Each service keeps running here until it is healthy on the other node."}
          </DialogDescription>
        </DialogHeader>

        <div className="max-h-[55dvh] space-y-4 overflow-y-auto text-xs">
          {drain.isSuccess ? (
            <>
              <output className="block text-foreground">
                {started.length > 0
                  ? `Moving ${started.map((s) => s.name).join(", ")} to ${targetName}. Follow it under Deployments.`
                  : `Nothing new is deployed to ${node.name}.`}
              </output>
              <Staying services={drain.data} />
            </>
          ) : (
            <>
              {hasServices && (
                <SearchableSelect
                  options={options}
                  value={target}
                  onChange={setTarget}
                  placeholder={
                    options.length === 0
                      ? "No other node to move services to"
                      : "Choose where the services go"
                  }
                  disabled={options.length === 0 || drain.isPending}
                  aria-label="Target node"
                />
              )}
              {target !== "" && preview.isPending && (
                <p className="text-muted-foreground">Checking...</p>
              )}
              {moving.length > 0 && (
                <div className="space-y-1">
                  <p className="font-semibold text-foreground">
                    Moves to {targetName}:
                  </p>
                  <p className="break-words text-muted-foreground">
                    {moving.map((s) => s.name).join(", ")}
                  </p>
                </div>
              )}
              {preview.data && (
                <>
                  <Staying services={preview.data.services} />
                  <DomainDnsWarning
                    domains={preview.data.domains}
                    targetName={targetName}
                  />
                </>
              )}
              {(preview.error || drain.error) && (
                <p role="alert" className="text-destructive">
                  {(drain.error ?? preview.error)?.message}
                </p>
              )}
            </>
          )}
        </div>

        <DialogFooter>
          <Button
            type="button"
            variant="outline"
            size="sm"
            className="text-xs"
            onClick={() => onOpenChange(false)}
          >
            {drain.isSuccess ? "Close" : "Cancel"}
          </Button>
          {!drain.isSuccess && (
            <Button
              type="button"
              size="sm"
              className="text-xs"
              disabled={!ready || drain.isPending}
              onClick={() => drain.mutate()}
            >
              {drain.isPending
                ? "Starting..."
                : node.draining
                  ? "Move services"
                  : moving.length > 0
                    ? "Drain and move services"
                    : "Drain"}
            </Button>
          )}
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
