import { HardDrivesIcon } from "@phosphor-icons/react"

import { FieldError, FieldLabel } from "@/components/ui/field"
import { cn } from "@/lib/utils"
import { NODE_ROLE, type ClusterNode } from "@/types/platform"

import { choiceClass, type SectionProps } from "./shared"

interface NodePickerProps extends SectionProps {
  nodes: ClusterNode[]
}

export function NodePicker({
  form,
  set,
  errors,
  clearError,
  nodes,
}: NodePickerProps) {
  return (
    <div>
      <div className="mb-2 flex items-center justify-between">
        <FieldLabel className="text-xs font-medium text-foreground">
          Target Node
        </FieldLabel>
        <span className="font-mono text-xs text-muted-foreground">
          {nodes.length} {nodes.length === 1 ? "node" : "nodes"} connected
        </span>
      </div>

      <div className="grid grid-cols-1 gap-2 sm:grid-cols-2 lg:grid-cols-3">
        {nodes.map((node) => {
          const selected = form.targetNode === node.id
          return (
            <button
              key={node.id}
              type="button"
              aria-pressed={selected}
              disabled={node.draining}
              onClick={() => {
                set({ targetNode: node.id })
                clearError("targetNode")
              }}
              className={cn(
                "flex flex-col border p-3 text-left transition-colors disabled:cursor-not-allowed disabled:opacity-60",
                choiceClass(selected)
              )}
            >
              <div className="flex items-start justify-between gap-2">
                <div className="flex min-w-0 items-center gap-1.5">
                  <HardDrivesIcon
                    className={cn(
                      "size-3.5 shrink-0",
                      selected ? "text-primary" : "text-muted-foreground"
                    )}
                  />
                  <span className="truncate font-mono text-xs font-semibold text-foreground">
                    {node.name}
                  </span>
                </div>
                <span
                  className={cn(
                    "shrink-0 border px-1.5 py-0.5 tk-label",
                    node.role === NODE_ROLE.MASTER
                      ? "border-amber-500/20 bg-amber-500/10 text-amber-600 dark:text-amber-400"
                      : "border-border bg-muted text-muted-foreground"
                  )}
                >
                  {node.role}
                </span>
              </div>
              <div className="mt-1.5 text-xs text-muted-foreground">
                {node.draining ? "Draining" : node.location.name}
              </div>
              <div className="mt-2 flex items-center justify-between border-t border-border/60 pt-2 font-mono text-xs">
                <span>CPU {node.cpuPercent}%</span>
                <span>RAM {node.memoryPercent}%</span>
                <span>{node.lastHeartbeat}</span>
              </div>
            </button>
          )
        })}
      </div>
      <FieldError id="service-target-node-error" className="text-xs">
        {errors.targetNode}
      </FieldError>
    </div>
  )
}
