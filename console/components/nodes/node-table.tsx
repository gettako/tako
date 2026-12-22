"use client"

import { AgentBuildBadge } from "@/components/nodes/agent-build-badge"
import * as React from "react"
import Link from "next/link"
import {
  ArrowUpCircle,
  Check,
  ChevronRight,
  Copy,
  Loader2,
  Radio,
  Trash2,
} from "lucide-react"

import { Button } from "@/components/ui/button"
import { Flag } from "@/components/ui/flag"
import { OsIcon } from "@/components/ui/os-icon"
import { NodeDrainBadge } from "@/components/nodes/node-drain-badge"
import { NodeIngressBadge } from "@/components/nodes/node-ingress-badge"
import { NodeRoleBadge } from "@/components/nodes/node-role-badge"
import { NODE_ROLE, NODE_STATUS, type ClusterNode } from "@/types/platform"
import { copyToClipboard } from "@/lib/clipboard"
import { formatNodeLocation } from "@/lib/adapters"
import { activeStatusDotClass } from "@/lib/status"
import { cn } from "@/lib/utils"

interface NodeTableProps {
  nodes: ClusterNode[]
  onDelete?: (node: ClusterNode) => void
  onUpdate?: (node: ClusterNode) => Promise<void>
  /** Nodes whose update is running. */
  updatingIds?: string[]
}

export function NodeTable({
  nodes,
  onDelete,
  onUpdate,
  updatingIds = [],
}: NodeTableProps) {
  const [copiedId, setCopiedId] = React.useState<string | null>(null)
  const [updatingNodeId, setUpdatingNodeId] = React.useState<string | null>(
    null
  )
  const [updatedSuccessId, setUpdatedSuccessId] = React.useState<string | null>(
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

  const handleUpdateAgent = async (node: ClusterNode, e?: React.MouseEvent) => {
    e?.stopPropagation()
    e?.preventDefault()
    setUpdatingNodeId(node.id)
    try {
      await onUpdate?.(node)
      setUpdatedSuccessId(node.id)
      setTimeout(() => setUpdatedSuccessId(null), 3000)
    } catch {
      // The update never started; the error itself is shown by the nodes view.
      setUpdatedSuccessId(null)
    } finally {
      setUpdatingNodeId(null)
    }
  }

  return (
    <div className="overflow-x-auto border border-border bg-card tk-enter">
      <table className="w-full text-left text-xs whitespace-nowrap">
        <thead className="tk-label border-b border-border text-muted-foreground">
          <tr>
            <th className="px-2.5 py-3">Node</th>
            <th className="px-2.5 py-3">Role</th>
            <th className="px-2.5 py-3">Status</th>
            <th className="px-2.5 py-3">IP Address</th>
            <th className="px-2.5 py-3">Agent</th>
            <th className="px-2.5 py-3">CPU</th>
            <th className="px-2.5 py-3">Memory</th>
            <th className="px-2.5 py-3">Disk</th>
            <th className="px-2.5 py-3">Containers</th>
            <th className="px-2.5 py-3 text-right">Actions</th>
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

                <td className="px-2.5 py-3">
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
                      className={cn(
                        "size-1.5",
                        activeStatusDotClass(isOnline)
                      )}
                    />
                    <span className="capitalize">{node.status}</span>
                  </div>
                </td>

                <td
                  className="px-2.5 py-3 font-mono text-muted-foreground"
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
                      size="icon-xs"
                      variant="ghost"
                      onClick={(e) => handleCopyIp(node.id, node.ipAddress, e)}
                      className="size-5 text-muted-foreground hover:text-foreground"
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
                        <Check className="size-3 text-emerald-500" />
                      ) : (
                        <Copy className="size-3" />
                      )}
                    </Button>
                  </div>
                </td>

                <td
                  className="px-2.5 py-3 font-mono"
                  aria-label={
                    node.agentConnected
                      ? `Agent ${node.agentVersion || "build not reported"} connected`
                      : `Last heartbeat ${node.lastHeartbeat}`
                  }
                >
                  <div className="flex items-center gap-2 text-foreground">
                    <div className="flex items-center gap-1.5">
                      <Radio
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
                      {node.agentConnected && (
                        <AgentBuildBadge
                          build={node.agentBuild}
                          onUpdate={
                            onUpdate && !isBusy(node.id)
                              ? () => void handleUpdateAgent(node)
                              : undefined
                          }
                        />
                      )}
                      {!node.agentConnected && (
                        <span className="text-xs text-muted-foreground">
                          ({node.lastHeartbeat})
                        </span>
                      )}
                    </div>
                    {node.agentConnected && onUpdate && (
                      <Button
                        type="button"
                        size="icon-xs"
                        variant="ghost"
                        disabled={isBusy(node.id)}
                        onClick={(e) => handleUpdateAgent(node, e)}
                        className="size-5 text-muted-foreground transition-colors hover:text-primary"
                        title={
                          isBusy(node.id)
                            ? "Updating this node..."
                            : updatedSuccessId === node.id
                              ? "Update started"
                              : "Update this node to the latest version"
                        }
                        aria-label="Update node"
                      >
                        {isBusy(node.id) ? (
                          <Loader2 className="size-3 animate-spin text-primary" />
                        ) : updatedSuccessId === node.id ? (
                          <Check className="size-3 text-emerald-500" />
                        ) : (
                          <ArrowUpCircle className="size-3 hover:text-primary" />
                        )}
                      </Button>
                    )}
                  </div>
                </td>

                <td
                  className="px-2.5 py-3 font-mono"
                  aria-label={`CPU ${node.cpuPercent}%`}
                >
                  <div className="flex items-center gap-2">
                    <div className="h-1.5 w-6 overflow-hidden bg-muted">
                      <div
                        className="h-full bg-muted-foreground"
                        style={{ width: `${node.cpuPercent}%` }}
                      />
                    </div>
                    <span>{node.cpuPercent}%</span>
                  </div>
                </td>

                <td
                  className="px-2.5 py-3 font-mono"
                  aria-label={`Memory ${node.memoryPercent}%`}
                >
                  <div className="flex items-center gap-2">
                    <div className="h-1.5 w-6 overflow-hidden bg-muted">
                      <div
                        className="h-full bg-emerald-500"
                        style={{ width: `${node.memoryPercent}%` }}
                      />
                    </div>
                    <span>{node.memoryPercent}%</span>
                  </div>
                </td>

                <td
                  className="px-2.5 py-3 font-mono"
                  aria-label={`Disk ${node.diskPercent}%`}
                >
                  <div className="flex items-center gap-2">
                    <div className="h-1.5 w-6 overflow-hidden bg-muted">
                      <div
                        className="h-full bg-muted-foreground/60"
                        style={{ width: `${node.diskPercent}%` }}
                      />
                    </div>
                    <span>{node.diskPercent}%</span>
                  </div>
                </td>

                <td className="px-2.5 py-3 font-mono text-foreground">
                  {node.servicesCount}
                </td>

                <td className="px-2.5 py-3 text-right">
                  <div className="flex items-center justify-end gap-1.5">
                    {node.agentConnected && onUpdate && (
                      <Button
                        type="button"
                        size="icon-xs"
                        variant="ghost"
                        disabled={isBusy(node.id)}
                        onClick={(e) => handleUpdateAgent(node, e)}
                        className="size-7 text-muted-foreground hover:bg-muted hover:text-primary"
                        title={
                          isBusy(node.id)
                            ? "Updating this node..."
                            : updatedSuccessId === node.id
                              ? "Update started"
                              : "Update this node to the latest version"
                        }
                      >
                        {isBusy(node.id) ? (
                          <Loader2 className="size-3.5 animate-spin text-primary" />
                        ) : updatedSuccessId === node.id ? (
                          <Check className="size-3.5 text-emerald-500" />
                        ) : (
                          <ArrowUpCircle className="size-3.5" />
                        )}
                      </Button>
                    )}
                    {onDelete && (
                      <Button
                        type="button"
                        size="icon-xs"
                        variant="ghost"
                        disabled={node.role === NODE_ROLE.MASTER}
                        onClick={(e) => {
                          e.preventDefault()
                          e.stopPropagation()
                          if (node.role !== NODE_ROLE.MASTER) {
                            onDelete(node)
                          }
                        }}
                        className={cn(
                          "size-7",
                          node.role === NODE_ROLE.MASTER
                            ? "cursor-not-allowed text-muted-foreground/25 hover:bg-transparent hover:text-muted-foreground/25"
                            : "text-muted-foreground hover:bg-destructive/10 hover:text-destructive"
                        )}
                        title={
                          node.role === NODE_ROLE.MASTER
                            ? "The master node cannot be deleted"
                            : "Remove node"
                        }
                        aria-label={
                          node.role === NODE_ROLE.MASTER
                            ? "Master node cannot be deleted"
                            : "Remove node"
                        }
                      >
                        <Trash2 className="size-3.5" />
                      </Button>
                    )}
                    <Link
                      href={`/nodes/${node.id}`}
                      className="inline-flex size-7 items-center justify-center text-muted-foreground transition-colors hover:bg-muted hover:text-primary"
                      title="Inspect node"
                      aria-label={`Inspect ${node.name}`}
                    >
                      <ChevronRight className="size-4" />
                    </Link>
                  </div>
                </td>
              </tr>
            )
          })}
        </tbody>
      </table>
    </div>
  )
}
