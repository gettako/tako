import {
  CheckCircle2,
  CircleDashed,
  Loader2,
  RotateCcw,
  XCircle,
} from "lucide-react"

import type { ApiOtaRun } from "@/lib/api"
import { OTA_NODE_LABEL } from "@/lib/ota"
import { cn } from "@/lib/utils"

const ICON = {
  pending: CircleDashed,
  updating: Loader2,
  succeeded: CheckCircle2,
  failed: XCircle,
  rolled_back: RotateCcw,
  skipped: CircleDashed,
} as const

const TONE = {
  pending: "text-muted-foreground",
  updating: "text-primary",
  succeeded: "text-emerald-500",
  failed: "text-destructive",
  rolled_back: "text-amber-500",
  skipped: "text-muted-foreground",
} as const

/** Per-node progress of an ordered update, with the server's own words for what happened. */
export function OtaProgress({
  run,
  reconnecting,
}: {
  run: ApiOtaRun
  reconnecting: boolean
}) {
  return (
    <div className="space-y-2 rounded-lg border border-border bg-muted/20 p-3 text-xs">
      <div className="flex items-center justify-between gap-2">
        <span className="font-semibold text-foreground">
          Update to {run.target.slice(0, 7)}
        </span>
        <span className="font-mono text-[10px] text-muted-foreground">
          {run.state}
        </span>
      </div>
      <ul className="space-y-1.5">
        {run.nodes.map((node) => {
          const Icon = ICON[node.state]
          return (
            <li key={node.nodeId} className="flex items-start gap-2">
              <Icon
                className={cn(
                  "mt-0.5 size-3.5 shrink-0",
                  TONE[node.state],
                  node.state === "updating" && "animate-spin"
                )}
              />
              <div className="min-w-0">
                <div className="flex flex-wrap items-center gap-x-1.5">
                  <span className="font-medium text-foreground">
                    {node.name}
                  </span>
                  {node.master && (
                    <span className="text-[10px] text-muted-foreground">
                      master, last
                    </span>
                  )}
                  <span className={cn("text-[11px]", TONE[node.state])}>
                    {OTA_NODE_LABEL[node.state]}
                  </span>
                </div>
                {node.message && (
                  <p className="text-[11px] break-words text-muted-foreground">
                    {node.message}
                  </p>
                )}
                {node.log && (
                  <details open={node.state !== "succeeded"} className="mt-1">
                    <summary className="cursor-pointer text-[11px] text-muted-foreground">
                      Updater log
                    </summary>
                    <pre className="mt-1 max-h-40 overflow-auto rounded border border-border bg-background p-2 font-mono text-[10px] leading-relaxed whitespace-pre-wrap text-foreground">
                      {node.log}
                    </pre>
                  </details>
                )}
              </div>
            </li>
          )
        })}
      </ul>
      {run.message && run.state === "succeeded" && (
        <p className="text-[11px] text-foreground">{run.message}</p>
      )}
      {run.snapshotId && (
        <p className="text-[10px] text-muted-foreground">
          Database snapshot {run.snapshotId} was taken first. A rollback
          restores the previous containers, not the database.
        </p>
      )}
      {reconnecting && (
        <p className="text-[11px] text-amber-500">
          The control plane is restarting. This page keeps checking.
        </p>
      )}
    </div>
  )
}
