import { cn } from "@/lib/utils"
import type { ClusterNode } from "@/types/platform"

function loadTone(percent: number): string {
  if (percent > 80) return "text-destructive"
  if (percent > 60) return "text-amber-500"
  return "text-foreground"
}

function barTone(percent: number): string {
  if (percent > 80) return "bg-destructive"
  if (percent > 60) return "bg-amber-500"
  return "bg-muted-foreground"
}

export function Meter({ percent }: { percent: number }) {
  return (
    <div className="h-1.5 w-full overflow-hidden rounded-full bg-border">
      <div
        className={cn("h-full rounded-full", barTone(percent))}
        style={{ width: `${Math.min(percent, 100)}%` }}
      />
    </div>
  )
}

export function NodeLoad({
  node,
  className,
}: {
  node: ClusterNode
  className?: string
}) {
  return (
    <dl className={cn("space-y-1.5", className)}>
      {(
        [
          ["CPU", node.cpuPercent],
          ["RAM", node.memoryPercent],
          ["Disk", node.diskPercent],
        ] as const
      ).map(([label, percent]) => (
        <div
          key={label}
          className="grid grid-cols-[2.5rem_1fr_2.5rem] items-center gap-3"
        >
          <dt className="text-xs text-muted-foreground">{label}</dt>
          <dd className="m-0">
            <Meter percent={percent} />
          </dd>
          <dd
            className={cn(
              "m-0 text-right font-mono text-xs tabular-nums",
              loadTone(percent)
            )}
          >
            {percent}%
          </dd>
        </div>
      ))}
    </dl>
  )
}
