"use client"

import { AgentBuildBadge } from "@/components/nodes/agent-build-badge"
import * as React from "react"
import Link from "next/link"
import {
  BroadcastIcon,
  CheckIcon,
  CircleNotchIcon,
  CopyIcon,
} from "@phosphor-icons/react"

import { Button } from "@/components/ui/button"
import { Flag } from "@/components/ui/flag"
import { OsIcon } from "@/components/ui/os-icon"
import {
  NodeActionButtons,
  type NodeActions,
} from "@/components/nodes/node-actions-menu"
import { Meter } from "@/components/nodes/node-load"
import { NodeDrainBadge } from "@/components/nodes/node-drain-badge"
import { NodeFuguShield } from "@/components/nodes/node-fugu-shield"
import { NodeIngressBadge } from "@/components/nodes/node-ingress-badge"
import { NodeRoleBadge } from "@/components/nodes/node-role-badge"
import { NODE_STATUS, type ClusterNode } from "@/types/platform"
import { copyToClipboard } from "@/lib/clipboard"
import { formatNodeLocation } from "@/lib/adapters"
import { activeStatusDotClass } from "@/lib/status"
import { cn } from "@/lib/utils"

interface NodeTableProps {
  nodes: ClusterNode[]
  actions?: NodeActions
  /** Nodes whose update is running. */
  updatingIds?: string[]
}

export function NodeTable({
  nodes,
  actions,
  updatingIds = [],
}: NodeTableProps) {
  const [copiedId, setCopiedId] = React.useState<string | null>(null)
  const [updatingNodeId, setUpdatingNodeId] = React.useState<string | null>(
    null
  )
  const isBusy = (id: string) =>
    updatingNodeId === id || updatingIds.includes(id)

  const handleCopyIp = async (id: string, ip: string, e?: React.MouseEvent) => {
    e?.stopPropagation()
    e?.preventDefault()
    if (await copyToClipboard(ip)) {
      setCopiedId(id)
      setTimeout(() => setCopiedId(null), 2000)
    }
  }

  const handleUpdate = async (node: ClusterNode) => {
    setUpdatingNodeId(node.id)
    try {
      await actions?.onUpdate(node)
    } catch {
      // The nodes view shows the error.
    } finally {
      setUpdatingNodeId(null)
    }
  }

  const hasFugu = nodes.some((node) => node.fugu)
  // With the WAF column there is no room for this one on a laptop: it would push the actions out.
  const containersClass = cn(
    "hidden px-2.5 py-3",
    hasFugu ? "2xl:table-cell" : "lg:table-cell"
  )

  return (
    <div className="tk-enter overflow-x-auto border border-border bg-card">
      <table className="w-full text-left text-xs whitespace-nowrap">
        <thead className="border-b border-border tk-label text-muted-foreground">
          <tr>
            <th className="px-2.5 py-3">Node</th>
            <th className="hidden px-2.5 py-3 lg:table-cell">Role</th>
            <th className="px-2.5 py-3">Status</th>
            {hasFugu && <th className="px-2.5 py-3">WAF</th>}
            <th className="hidden px-2.5 py-3 md:table-cell">IP Address</th>
            <th className="hidden px-2.5 py-3 lg:table-cell">Agent</th>
            <th className="px-2.5 py-3">CPU</th>
            <th className="hidden px-2.5 py-3 sm:table-cell">Memory</th>
            <th className="hidden px-2.5 py-3 md:table-cell">Disk</th>
            <th className={containersClass}>Containers</th>
            {actions && <th className="px-2.5 py-3">Actions</th>}
          </tr>
        </thead>
        <tbody className="divide-y divide-border">
          {nodes.map((node) => {
            const isOnline = node.status === NODE_STATUS.ONLINE
            const loc = formatNodeLocation(node.location)
            return (
              <tr key={node.id} className="transition-colors hover:bg-muted/20">
                <td
                  className="px-2.5 py-3 font-medium"
                  aria-label={`Node ${node.name}`}
                >
                  <div className="flex items-center gap-2.5">
                    <div className="flex size-7 shrink-0 items-center justify-center">
                      <OsIcon os={node.os} className="size-3.5" />
                    </div>
                    <div>
                      <Link
                        href={`/nodes/${node.id}`}
                        title={node.hostname}
                        className="font-semibold text-foreground transition-colors hover:text-primary hover:underline"
                      >
                        {node.name}
                      </Link>
                      {loc.display && (
                        <div className="font-mono text-xs text-muted-foreground">
                          {loc.display}
                        </div>
                      )}
                    </div>
                  </div>
                </td>

                <td className="hidden px-2.5 py-3 lg:table-cell">
                  <div className="flex flex-wrap items-center gap-1.5">
                    <NodeRoleBadge role={node.role} />
                    <NodeIngressBadge status={node.ingressStatus} />
                    <NodeDrainBadge node={node} />
                  </div>
                </td>

                <td
                  className="px-2.5 py-3"
                  aria-label={`Status ${node.status}`}
                >
                  <div className="inline-flex items-center gap-1.5 border border-border bg-muted/40 px-2 py-0.5 font-mono text-xs">
                    <span
                      className={cn("size-1.5", activeStatusDotClass(isOnline))}
                    />
                    <span className="capitalize">{node.status}</span>
                  </div>
                </td>

                {hasFugu && (
                  <td className="px-2.5 py-3">
                    {node.fugu ? (
                      <NodeFuguShield state={node.fugu} />
                    ) : (
                      <span
                        className="text-muted-foreground"
                        title="Fugu WAF is not installed"
                      >
                        -
                      </span>
                    )}
                  </td>
                )}

                <td
                  className="hidden px-2.5 py-3 font-mono text-muted-foreground md:table-cell"
                  aria-label={`IP ${node.ipAddress}`}
                >
                  <div className="flex items-center gap-1.5">
                    {node.location?.flag && (
                      <Flag
                        src={node.location.flag}
                        alt={loc.country}
                        title={loc.country}
                        width={16}
                        height={11}
                        className="h-3 shrink-0"
                      />
                    )}
                    <span className="text-foreground">{node.ipAddress}</span>
                    <Button
                      type="button"
                      size="icon-sm"
                      variant="ghost"
                      onClick={(e) => handleCopyIp(node.id, node.ipAddress, e)}
                      className="-my-2 text-muted-foreground hover:text-foreground"
                      title={
                        copiedId === node.id
                          ? "Copied IP address"
                          : "Copy IP address"
                      }
                      aria-label={
                        copiedId === node.id
                          ? "Copied IP address"
                          : "Copy IP address"
                      }
                    >
                      {copiedId === node.id ? (
                        <CheckIcon className="size-3.5 text-emerald-500" />
                      ) : (
                        <CopyIcon className="size-3.5" />
                      )}
                    </Button>
                  </div>
                </td>

                <td
                  className="hidden px-2.5 py-3 font-mono lg:table-cell"
                  aria-label={
                    node.agentConnected
                      ? `Agent ${node.agentVersion || "build not reported"} connected`
                      : `Last heartbeat ${node.lastHeartbeat}`
                  }
                >
                  <div className="flex items-center gap-2 text-foreground">
                    <div className="flex items-center gap-1.5">
                      <BroadcastIcon
                        className={cn(
                          "size-3 shrink-0",
                          node.agentConnected
                            ? "text-emerald-500"
                            : "text-destructive"
                        )}
                      />
                      <span className="font-medium">
                        {node.agentVersion || "unknown build"}
                      </span>
                      {isBusy(node.id) ? (
                        <span className="inline-flex items-center gap-1.5 text-muted-foreground">
                          <CircleNotchIcon className="size-3 animate-spin" />
                          Updating...
                        </span>
                      ) : (
                        node.agentConnected && (
                          <AgentBuildBadge
                            build={node.agentBuild}
                            onUpdate={
                              actions && (() => void handleUpdate(node))
                            }
                          />
                        )
                      )}
                      {!node.agentConnected && (
                        <span className="text-xs text-muted-foreground">
                          ({node.lastHeartbeat})
                        </span>
                      )}
                    </div>
                  </div>
                </td>

                <td
                  className="px-2.5 py-3 font-mono"
                  aria-label={`CPU ${node.cpuPercent}%`}
                >
                  <div className="flex items-center gap-2">
                    <div className="w-6">
                      <Meter percent={node.cpuPercent} />
                    </div>
                    <span>{node.cpuPercent}%</span>
                  </div>
                </td>

                <td
                  className="hidden px-2.5 py-3 font-mono sm:table-cell"
                  aria-label={`Memory ${node.memoryPercent}%`}
                >
                  <div className="flex items-center gap-2">
                    <div className="w-6">
                      <Meter percent={node.memoryPercent} />
                    </div>
                    <span>{node.memoryPercent}%</span>
                  </div>
                </td>

                <td
                  className="hidden px-2.5 py-3 font-mono md:table-cell"
                  aria-label={`Disk ${node.diskPercent}%`}
                >
                  <div className="flex items-center gap-2">
                    <div className="w-6">
                      <Meter percent={node.diskPercent} />
                    </div>
                    <span>{node.diskPercent}%</span>
                  </div>
                </td>

                <td
                  className={cn(containersClass, "font-mono text-foreground")}
                >
                  {node.servicesCount}
                </td>

                {actions && (
                  <td className="px-2.5 py-3">
                    <NodeActionButtons
                      {...actions}
                      node={node}
                      busy={isBusy(node.id)}
                      onUpdate={() => void handleUpdate(node)}
                    />
                  </td>
                )}
              </tr>
            )
          })}
        </tbody>
      </table>
    </div>
  )
}
