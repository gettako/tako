"use client"

import * as React from "react"
import Link from "next/link"
import { CheckIcon, CircleNotchIcon, CopyIcon } from "@phosphor-icons/react"

import { AgentBuildBadge } from "@/components/nodes/agent-build-badge"
import { nodeActions, type NodeActions } from "@/components/nodes/node-actions"
import { ActionsMenu } from "@/components/ui/actions-menu"
import { NodeDrainBadge } from "@/components/nodes/node-drain-badge"
import { NodeFuguShield } from "@/components/nodes/node-fugu-shield"
import { NodeIngressBadge } from "@/components/nodes/node-ingress-badge"
import { NodeLoad } from "@/components/nodes/node-load"
import { NodeRoleBadge } from "@/components/nodes/node-role-badge"
import { Flag } from "@/components/ui/flag"
import { OsIcon } from "@/components/ui/os-icon"
import { formatNodeLocation } from "@/lib/adapters"
import { copyToClipboard } from "@/lib/clipboard"
import { statusDotClass } from "@/lib/status"
import { cn } from "@/lib/utils"
import type { ClusterNode } from "@/types/platform"

interface NodeCardProps {
  node: ClusterNode
  actions?: NodeActions
  /** An update of this node is running. */
  updating?: boolean
}

export function NodeCard({ node, actions, updating }: NodeCardProps) {
  const [copied, setCopied] = React.useState(false)
  const [isStarting, setIsStarting] = React.useState(false)
  const busy = isStarting || Boolean(updating)

  const handleCopyIp = async () => {
    if (await copyToClipboard(node.ipAddress)) {
      setCopied(true)
      setTimeout(() => setCopied(false), 2000)
    }
  }

  const handleUpdate = async () => {
    setIsStarting(true)
    try {
      await actions?.onUpdate(node)
    } catch {
      // The nodes view shows the error.
    } finally {
      setIsStarting(false)
    }
  }

  const loc = formatNodeLocation(node.location)
  const specs = [
    `${node.totalCores} ${node.totalCores === 1 ? "Core" : "Cores"}`,
    `${node.totalMemoryGb} GiB RAM`,
    node.diskTotalGb ? `${node.diskTotalGb} GB Storage` : "",
  ].filter(Boolean)

  return (
    <div
      data-slot="node-card"
      className="tk-enter relative flex flex-col gap-3 border border-border bg-card p-4 transition-colors hover:border-line-strong"
    >
      <div className="flex items-start justify-between gap-2">
        <div className="flex min-w-0 items-start gap-2.5">
          <div className="relative mt-0.5 flex size-6 shrink-0 items-center justify-center text-foreground">
            <OsIcon os={node.os} className="size-5" />
            <span
              className={cn(
                "absolute -right-0.5 -bottom-0.5 size-2 ring-2 ring-card",
                statusDotClass(node.status)
              )}
              title={`Node ${node.status}`}
            />
          </div>
          <div className="min-w-0">
            <div className="flex flex-wrap items-center gap-x-2 gap-y-1">
              <Link
                href={`/nodes/${node.id}`}
                className="min-w-0 truncate text-sm font-semibold text-foreground after:absolute after:inset-0 hover:underline"
                title={node.name}
              >
                {node.name}
              </Link>
              <NodeRoleBadge role={node.role} />
              <NodeIngressBadge status={node.ingressStatus} />
              <NodeDrainBadge node={node} />
            </div>
            {loc.display && (
              <p className="mt-0.5 flex items-center gap-1.5 text-xs text-muted-foreground">
                {node.location?.flag && (
                  <Flag
                    src={node.location.flag}
                    alt={loc.country}
                    title={loc.country}
                    width={14}
                    height={9}
                    className="h-2.5 shrink-0"
                  />
                )}
                <span className="truncate">{loc.display}</span>
              </p>
            )}
          </div>
        </div>

        <div className="flex shrink-0 items-center gap-1.5">
          <NodeFuguShield state={node.fugu} />
          {actions && (
            <ActionsMenu
              label={`Actions for ${node.name}`}
              actions={nodeActions(node, actions)}
            />
          )}
        </div>
      </div>

      <div className="flex flex-wrap items-center justify-between gap-x-3 gap-y-1 font-mono text-xs text-muted-foreground">
        <button
          type="button"
          onClick={() => void handleCopyIp()}
          className="tk-hit z-10 inline-flex items-center gap-1.5 py-1 hover:text-foreground"
          aria-label={
            copied ? "Copied IP Address" : `Copy IP Address (${node.ipAddress})`
          }
        >
          <span>{node.ipAddress}</span>
          {copied ? (
            <CheckIcon className="size-3 text-emerald-500" />
          ) : (
            <CopyIcon className="size-3" />
          )}
        </button>
        {busy ? (
          <span className="inline-flex items-center gap-1.5">
            <CircleNotchIcon className="size-3 animate-spin" />
            Updating...
          </span>
        ) : node.agentConnected ? (
          <span className="flex flex-wrap items-center gap-1.5">
            {node.agentVersion || "unknown build"}
            <AgentBuildBadge
              build={node.agentBuild}
              onUpdate={actions && (() => void handleUpdate())}
            />
          </span>
        ) : (
          <span className="text-destructive">
            Agent offline, {node.lastHeartbeat || "no heartbeat"}
          </span>
        )}
      </div>

      <div className="space-y-3 border-t border-border pt-3">
        <p className="flex flex-wrap justify-between gap-x-3 gap-y-1 font-mono text-xs text-foreground">
          {specs.map((spec) => (
            <span key={spec}>{spec}</span>
          ))}
        </p>
        <NodeLoad node={node} />
      </div>

      <div className="mt-auto flex flex-wrap justify-between gap-x-3 gap-y-1 font-mono text-xs text-muted-foreground">
        <span>
          {node.servicesCount}{" "}
          {node.servicesCount === 1 ? "service" : "services"}
        </span>
        {node.dockerVersion && node.dockerVersion !== "unknown" && (
          <span>Docker {node.dockerVersion}</span>
        )}
      </div>
    </div>
  )
}
