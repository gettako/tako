"use client"

import * as React from "react"
import { CheckIcon, CopyIcon } from "@phosphor-icons/react"

import { Button } from "@/components/ui/button"
import { useIngressPorts } from "@/hooks/use-nodes"
import { copyToClipboard } from "@/lib/clipboard"
import { describePortOwners, ENABLE_TRAEFIK_COMMAND } from "@/lib/ingress"
import type { ClusterNode } from "@/types/platform"

/** Says once what a node without Traefik cannot do, and to an admin how to change that. */
export function NoIngressBanner({
  node,
  isAdmin,
}: {
  node: ClusterNode
  isAdmin: boolean
}) {
  const { data: owners } = useIngressPorts(
    node.id,
    isAdmin && Boolean(node.agentConnected)
  )
  const [copied, setCopied] = React.useState(false)

  const copy = async () => {
    if (!(await copyToClipboard(ENABLE_TRAEFIK_COMMAND))) return
    setCopied(true)
    setTimeout(() => setCopied(false), 2000)
  }

  return (
    <section
      aria-label="No ingress"
      className="space-y-3 border border-border bg-card px-5 py-4 text-xs text-foreground"
    >
      <p>
        This node runs without Traefik. Domains, HTTPS and Fugu do not work
        here.
      </p>
      {isAdmin && (
        <>
          <p className="wrap-anywhere">{describePortOwners(owners)}</p>
          <div className="flex items-center gap-2 border border-border bg-muted/30 py-1 pr-1 pl-3">
            <code className="min-w-0 flex-1 font-mono wrap-anywhere">
              {ENABLE_TRAEFIK_COMMAND}
            </code>
            <Button
              type="button"
              size="icon-sm"
              variant="ghost"
              onClick={() => void copy()}
              title={copied ? "Copied" : "Copy Command"}
              aria-label={copied ? "Copied" : "Copy Command"}
            >
              {copied ? (
                <CheckIcon className="text-emerald-500" />
              ) : (
                <CopyIcon />
              )}
            </Button>
          </div>
        </>
      )}
    </section>
  )
}
