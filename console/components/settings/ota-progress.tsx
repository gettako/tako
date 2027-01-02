import {
  ArrowCounterClockwiseIcon,
  CheckCircleIcon,
  CircleDashedIcon,
  CircleNotchIcon,
  XCircleIcon,
} from "@phosphor-icons/react"

import type { ApiOtaNode, ApiOtaRun } from "@/lib/api"
import { OTA_NODE_LABEL, otaNodesToShow, otaSummary } from "@/lib/ota"
import { cn } from "@/lib/utils"

const ICON = {
  pending: CircleDashedIcon,
  updating: CircleNotchIcon,
  succeeded: CheckCircleIcon,
  failed: XCircleIcon,
  rolled_back: ArrowCounterClockwiseIcon,
  skipped: CircleDashedIcon,
} as const

const TONE = {
  pending: "text-muted-foreground",
  updating: "text-primary",
  succeeded: "text-emerald-500",
  failed: "text-destructive",
  rolled_back: "text-amber-500",
  skipped: "text-muted-foreground",
} as const

function NodeRow({ node }: { node: ApiOtaNode }) {
  const Icon = ICON[node.state]
  return (
    <li className="flex items-start gap-2">
      <Icon
        className={cn(
          "mt-0.5 size-3.5 shrink-0",
          TONE[node.state],
          node.state === "updating" && "animate-spin"
        )}
      />
      <div className="min-w-0">
        <div className="flex flex-wrap items-center gap-x-1.5">
          <span className="font-medium text-foreground">{node.name}</span>
          {node.master && (
            <span className="text-xs text-muted-foreground">master, last</span>
          )}
          <span className={cn("text-xs", TONE[node.state])}>
            {OTA_NODE_LABEL[node.state]}
          </span>
        </div>
        {node.message && (
          <p className="text-xs break-words text-muted-foreground">
            {node.message}
          </p>
        )}
        {node.log && (
          <details open={node.state !== "succeeded"} className="mt-1">
            <summary className="cursor-pointer text-xs text-muted-foreground">
              Updater Log
            </summary>
            <pre className="mt-1 max-h-40 overflow-auto border border-border bg-background p-2 font-mono text-xs leading-relaxed whitespace-pre-wrap text-foreground">
              {node.log}
            </pre>
          </details>
        )}
      </div>
    </li>
  )
}

/** How far an update is, and the nodes that need a look. The rest is behind "All nodes". */
export function OtaProgress({
  run,
  reconnecting,
}: {
  run: ApiOtaRun
  reconnecting: boolean
}) {
  const settled = run.nodes.filter(
    (n) => n.state !== "pending" && n.state !== "updating"
  ).length
  const shown = otaNodesToShow(run)
  return (
    <div className="space-y-3 text-xs">
      <div className="flex flex-wrap items-baseline justify-between gap-x-3">
        <span className="text-sm font-medium text-foreground">
          Update to {run.tag || run.target.slice(0, 7)}
        </span>
        <span className="text-muted-foreground tabular-nums">
          {otaSummary(run)}
        </span>
      </div>
      {run.state === "running" && (
        <div
          aria-hidden="true"
          className="h-1.5 overflow-hidden rounded-full bg-border"
        >
          <div
            className="h-full rounded-full bg-emerald-500"
            style={{
              width: `${(settled / Math.max(run.nodes.length, 1)) * 100}%`,
            }}
          />
        </div>
      )}
      {shown.length > 0 && (
        <ul className="space-y-2">
          {shown.map((node) => (
            <NodeRow key={node.nodeId} node={node} />
          ))}
        </ul>
      )}
      {run.nodes.length > shown.length && (
        <details>
          <summary className="cursor-pointer text-muted-foreground">
            All Nodes
          </summary>
          <ul className="mt-2 max-h-48 space-y-2 overflow-y-auto">
            {run.nodes.map((node) => (
              <NodeRow key={node.nodeId} node={node} />
            ))}
          </ul>
        </details>
      )}
      {run.message && run.state === "succeeded" && (
        <p className="text-xs text-foreground">{run.message}</p>
      )}
      {run.snapshotId && run.state !== "succeeded" && (
        <p className="text-xs text-muted-foreground">
          Database snapshot {run.snapshotId} was taken first. A rollback
          restores the previous containers, not the database.
        </p>
      )}
      {reconnecting && (
        <p className="text-xs text-amber-500">
          The master is restarting. This page keeps checking.
        </p>
      )}
    </div>
  )
}
