"use client"

import * as React from "react"
import { AlertTriangle, Trash2 } from "lucide-react"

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
import {
  manualUninstallCommand,
  type NodeRemovalMode,
  type NodeRemovalOptions,
} from "@/lib/node-removal"
import { NODE_ROLE, NODE_STATUS, type ClusterNode } from "@/types/platform"
import { activeStatusDotClass } from "@/lib/status"
import { cn } from "@/lib/utils"

interface DeleteNodeDialogProps {
  node: ClusterNode | null
  open: boolean
  onOpenChange: (open: boolean) => void
  onConfirm: (
    nodeId: string,
    options: NodeRemovalOptions
  ) => Promise<void> | void
}

export function DeleteNodeDialog({
  node,
  open,
  onOpenChange,
  onConfirm,
}: DeleteNodeDialogProps) {
  const [confirmationName, setConfirmationName] = React.useState("")
  const [isDeleting, setIsDeleting] = React.useState(false)
  const [error, setError] = React.useState<string | null>(null)
  const [mode, setMode] = React.useState<NodeRemovalMode | null>(null)
  const [purge, setPurge] = React.useState(false)

  const handleOpenChange = (nextOpen: boolean) => {
    if (isDeleting) return
    if (!nextOpen) {
      setError(null)
      setIsDeleting(false)
      setConfirmationName("")
      setMode(null)
      setPurge(false)
    }
    onOpenChange(nextOpen)
  }

  if (!node) return null

  const isMaster = node.role === NODE_ROLE.MASTER
  const hasServices = (node.servicesCount ?? 0) > 0
  const isConfirmed = confirmationName.trim() === node.name.trim()
  // The agent can only clean its own machine while it is connected.
  const canUninstall = node.status === NODE_STATUS.ONLINE
  const activeMode: NodeRemovalMode =
    mode ?? (canUninstall ? "uninstall" : "detach")
  const options: NodeRemovalOptions = {
    mode: activeMode,
    purge: activeMode === "uninstall" && purge,
  }

  return (
    <Dialog open={open} onOpenChange={handleOpenChange}>
      <DialogContent className="sm:max-w-md">
        {isMaster ? (
          <>
            <DialogHeader>
              <DialogTitle className="flex items-center gap-2 text-amber-500">
                <AlertTriangle className="size-4 shrink-0" />
                <span>Cannot Delete Master Node</span>
              </DialogTitle>
              <DialogDescription className="text-xs">
                The master node is required for cluster orchestration and
                operations.
              </DialogDescription>
            </DialogHeader>

            <div className="space-y-4 text-xs">
              <div className="rounded border border-amber-500/30 bg-amber-500/10 p-3 text-muted-foreground">
                <p className="leading-relaxed">
                  <strong className="text-foreground">{node.name}</strong> is
                  currently designated as the cluster master. Removing the
                  master node will cause complete loss of cluster management and
                  telemetry synchronization.
                </p>
              </div>

              <div className="space-y-1.5">
                <span className="block font-mono text-[10px] tracking-wide text-muted-foreground uppercase">
                  Node identifier
                </span>
                <div className="rounded border border-border/80 bg-muted/20 px-3 py-2">
                  <div className="flex items-center justify-between font-mono text-xs">
                    <span className="font-semibold text-foreground">
                      {node.name}
                    </span>
                    <span className="text-muted-foreground">
                      {node.ipAddress}
                    </span>
                  </div>
                </div>
              </div>
            </div>

            <DialogFooter className="gap-2 sm:gap-2.5">
              <Button
                type="button"
                variant="outline"
                size="sm"
                onClick={() => handleOpenChange(false)}
              >
                Close
              </Button>
            </DialogFooter>
          </>
        ) : (
          <>
            <DialogHeader>
              <DialogTitle className="flex items-center gap-2 text-destructive">
                <Trash2 className="size-4 shrink-0" />
                <span>Confirm Node Removal</span>
              </DialogTitle>
              <DialogDescription className="text-xs">
                Choose whether to also clean up the machine, then confirm below.
              </DialogDescription>
            </DialogHeader>

            <div className="space-y-4 text-xs">
              <fieldset className="space-y-2" disabled={isDeleting}>
                <legend className="mb-1 font-mono text-[10px] tracking-wide text-muted-foreground uppercase">
                  What should happen to the machine?
                </legend>
                <label
                  className={cn(
                    "flex cursor-pointer items-start gap-2.5 rounded border p-3",
                    activeMode === "uninstall"
                      ? "border-destructive/50 bg-destructive/5"
                      : "border-border/80",
                    !canUninstall && "cursor-not-allowed opacity-60"
                  )}
                >
                  <input
                    type="radio"
                    name="node-removal-mode"
                    className="mt-0.5"
                    checked={activeMode === "uninstall"}
                    disabled={!canUninstall}
                    onChange={() => setMode("uninstall")}
                  />
                  <span className="space-y-1">
                    <span className="block font-semibold text-foreground">
                      Remove node and clean up the machine
                    </span>
                    <span className="block leading-relaxed text-muted-foreground">
                      Stops and removes
                      {hasServices
                        ? ` the ${node.servicesCount} deployed ${node.servicesCount === 1 ? "service" : "services"}`
                        : " all deployed services"}
                      , the Tako agent and its Traefik. Service data and volumes
                      are kept on disk unless you also delete them.
                    </span>
                    {!canUninstall && (
                      <span className="block text-amber-500">
                        Unavailable: the agent is offline.
                      </span>
                    )}
                  </span>
                </label>
                <label
                  className={cn(
                    "flex cursor-pointer items-start gap-2.5 rounded border p-3",
                    activeMode === "detach"
                      ? "border-amber-500/50 bg-amber-500/5"
                      : "border-border/80"
                  )}
                >
                  <input
                    type="radio"
                    name="node-removal-mode"
                    className="mt-0.5"
                    checked={activeMode === "detach"}
                    onChange={() => setMode("detach")}
                  />
                  <span className="space-y-1">
                    <span className="block font-semibold text-foreground">
                      Detach only
                    </span>
                    <span className="block leading-relaxed text-muted-foreground">
                      Removes the node from this cluster
                      {hasServices
                        ? ` and deletes its ${node.servicesCount} service ${node.servicesCount === 1 ? "record" : "records"}`
                        : ""}
                      . Containers keep running on the machine, but are no
                      longer managed.
                    </span>
                  </span>
                </label>

                {activeMode === "uninstall" && (
                  <label className="flex cursor-pointer items-start gap-2.5 px-1 pt-1">
                    <input
                      type="checkbox"
                      className="mt-0.5"
                      checked={purge}
                      onChange={(e) => setPurge(e.target.checked)}
                    />
                    <span className="leading-relaxed text-muted-foreground">
                      <strong className="text-destructive">
                        Also delete service volumes and Tako data
                      </strong>{" "}
                      on the machine. This cannot be undone.
                    </span>
                  </label>
                )}
              </fieldset>

              {!canUninstall && (
                <div className="space-y-1.5 rounded border border-border/80 bg-muted/20 p-3">
                  <p className="text-muted-foreground">
                    To clean up an offline machine, run this on it:
                  </p>
                  <code className="block font-mono text-[11px] break-all text-foreground">
                    {manualUninstallCommand(false)}
                  </code>
                </div>
              )}

              <div className="space-y-1.5">
                <span className="block font-mono text-[10px] tracking-wide text-muted-foreground uppercase">
                  Node identifier
                </span>
                <div className="rounded border border-border/80 bg-muted/20 px-3 py-2 font-mono text-xs">
                  <div className="flex items-center justify-between">
                    <span className="font-semibold text-foreground">
                      {node.name}
                    </span>
                    <span className="text-muted-foreground">
                      {node.ipAddress}
                    </span>
                  </div>
                  <div className="mt-1 flex items-center justify-between text-[11px] text-muted-foreground">
                    <span>{node.os}</span>
                    <div className="flex items-center gap-1.5">
                      <span
                        className={cn(
                          "size-1.5 rounded-full",
                          activeStatusDotClass(
                            node.status === NODE_STATUS.ONLINE
                          )
                        )}
                      />
                      <span className="capitalize">{node.status}</span>
                      <span>•</span>
                      <span className="capitalize">{node.role}</span>
                    </div>
                  </div>
                </div>
              </div>

              <div className="space-y-1.5 pt-1">
                <label
                  htmlFor="node-confirmation-input"
                  className="block text-xs text-foreground"
                >
                  Please type{" "}
                  <span className="font-mono font-semibold text-destructive">
                    {node.name}
                  </span>{" "}
                  to confirm:
                </label>
                <Input
                  id="node-confirmation-input"
                  value={confirmationName}
                  onChange={(e) => setConfirmationName(e.target.value)}
                  placeholder={node.name}
                  disabled={isDeleting}
                  autoComplete="off"
                  className="font-mono text-xs"
                />
              </div>

              {error && (
                <div className="rounded border border-destructive/40 bg-destructive/10 px-3 py-2 text-xs text-destructive">
                  {error}
                </div>
              )}
            </div>

            <DialogFooter className="gap-2 sm:gap-2.5">
              <Button
                type="button"
                variant="outline"
                size="sm"
                disabled={isDeleting}
                onClick={() => handleOpenChange(false)}
              >
                Cancel
              </Button>
              <Button
                type="button"
                variant="destructive"
                size="sm"
                disabled={!isConfirmed || isDeleting}
                onClick={async () => {
                  if (!isConfirmed) return
                  try {
                    setIsDeleting(true)
                    setError(null)
                    await onConfirm(node.id, options)
                    handleOpenChange(false)
                  } catch (err) {
                    setError(
                      err instanceof Error
                        ? err.message
                        : "Failed to delete node"
                    )
                  } finally {
                    setIsDeleting(false)
                  }
                }}
              >
                {isDeleting
                  ? "Removing..."
                  : activeMode === "uninstall"
                    ? "Remove and Clean Up"
                    : "Detach Node"}
              </Button>
            </DialogFooter>
          </>
        )}
      </DialogContent>
    </Dialog>
  )
}
