import type { ReactNode } from "react"
import Link from "next/link"

import { AgentBuildBadge } from "@/components/nodes/agent-build-badge"
import type { ClusterNode } from "@/types/platform"

const FUGU: Record<NonNullable<ClusterNode["fugu"]>, string> = {
  running: "Running",
  degraded: "Degraded",
  engine_down: "CrowdSec down",
  down: "Down",
  applying: "Being set up",
  unknown: "Unknown",
}

function Row({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="flex items-center justify-between gap-4">
      <dt className="shrink-0 text-muted-foreground">{label}</dt>
      <dd className="flex min-w-0 items-center gap-1.5 text-right font-mono text-foreground">
        {children}
      </dd>
    </div>
  )
}

/** What runs on a node, from the kernel up. The operating system and uptime are in the page head. */
export function NodeSystemCard({ node }: { node: ClusterNode }) {
  return (
    <div className="bg-card p-4">
      <h2 className="text-xs font-medium text-foreground">System</h2>
      <dl className="mt-3 space-y-1.5 text-xs">
        {node.kernelVersion && (
          <Row label="Kernel">
            <span className="truncate" title={node.kernelVersion}>
              {node.kernelVersion}
            </span>
          </Row>
        )}
        <Row label="Docker">{node.dockerVersion}</Row>
        {node.agentVersion && (
          <Row label="Agent">
            <span className="truncate" title={node.agentVersion}>
              {node.agentVersion}
            </span>
            <AgentBuildBadge build={node.agentBuild} />
          </Row>
        )}
        {/* Fugu is optional. */}
        {node.fugu && (
          <Row label="Fugu">
            <Link
              href="?tab=fugu"
              className="tk-hit underline underline-offset-4"
            >
              {FUGU[node.fugu]}
            </Link>
          </Row>
        )}
        <Row label="Heartbeat">{node.lastHeartbeat}</Row>
        {node.networkRxKbps !== undefined &&
          node.networkTxKbps !== undefined && (
            <Row label="Network">
              <span className="tabular-nums">
                ↓ {node.networkRxKbps.toFixed(1)} ↑{" "}
                {node.networkTxKbps.toFixed(1)} kB/s
              </span>
            </Row>
          )}
      </dl>
    </div>
  )
}
