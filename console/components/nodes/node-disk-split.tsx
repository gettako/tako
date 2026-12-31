import type { ReactNode } from "react"

import type { useDiskUsage } from "@/hooks/use-nodes"
import { formatBytes } from "@/lib/adapters"
import type { ClusterNode } from "@/types/platform"

const PARTS = [
  ["Images", "images"],
  ["Containers", "containers"],
  ["Volumes", "volumes"],
  ["Build cache", "buildCache"],
  ["Container logs", "logs"],
] as const

function Row({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="flex justify-between gap-4">
      <dt>{label}</dt>
      <dd className="font-medium text-foreground tabular-nums">{children}</dd>
    </div>
  )
}

/** What is free on the disk of a node, and what Docker takes. */
export function NodeDiskSplit({
  node,
  usage: { data, error, isLoading },
}: {
  node: ClusterNode
  usage: Pick<ReturnType<typeof useDiskUsage>, "data" | "error" | "isLoading">
}) {
  return (
    <>
      <dl className="mt-3 space-y-1.5 font-mono text-xs text-muted-foreground">
        {node.diskPercent > 0 && (
          <Row label="Available free">
            {(node.diskTotalGb * (1 - node.diskPercent / 100)).toFixed(1)} GB
          </Row>
        )}
        {(data || isLoading) &&
          PARTS.filter(([, part]) => !data || data[part] >= 0).map(
            ([label, part]) => (
              <Row key={part} label={label}>
                {data ? formatBytes(data[part]) : "..."}
              </Row>
            )
          )}
      </dl>
      {error && (
        <p className="mt-1.5 text-xs wrap-anywhere text-muted-foreground">
          Docker data not measured: {error.message}
        </p>
      )}
    </>
  )
}
