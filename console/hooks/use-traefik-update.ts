"use client"

import * as React from "react"
import { useQueries, useQueryClient } from "@tanstack/react-query"

import { domainKeys } from "@/hooks/use-domain"
import {
  getNodeTraefikVersion,
  upgradeNodeTraefik,
} from "@/services/domain.service"
import { NODE_ROLE, type ClusterNode } from "@/types/platform"

const POLL_MS = 2_000
// Long enough to pull the image on a slow line.
const WAIT_MS = 120_000

type Step = { state: "updating" | "updated" | "failed"; error?: string }

export interface TraefikRow {
  node: ClusterNode
  state:
    | "loading"
    | "offline"
    | "disabled"
    | "unknown"
    | "behind"
    | "current"
    | Step["state"]
  current: string
  pinned: string
  error?: string
}

/** The Traefik version of every node, and an update of those behind, one at a time. */
export function useTraefikUpdate(nodes: ClusterNode[], enabled: boolean) {
  const queryClient = useQueryClient()
  const [steps, setSteps] = React.useState<Record<string, Step>>({})
  const [running, setRunning] = React.useState(false)

  const versionQuery = (nodeId: string) => ({
    queryKey: domainKeys.traefikVersion(nodeId),
    queryFn: () => getNodeTraefikVersion(nodeId),
    staleTime: 0,
  })
  const versions = useQueries({
    queries: nodes.map((node) => ({
      ...versionQuery(node.id),
      enabled:
        enabled &&
        !running &&
        node.agentConnected &&
        node.ingressStatus !== "disabled",
    })),
  })

  const rows = nodes.map((node, i): TraefikRow => {
    const { data, isPending } = versions[i]
    const { current = "", pinned = "" } = data ?? {}
    const step = steps[node.id]
    const row = { node, current, pinned, error: step?.error }
    if (step) return { ...row, state: step.state }
    if (node.ingressStatus === "disabled") return { ...row, state: "disabled" }
    if (!node.agentConnected) return { ...row, state: "offline" }
    if (isPending) return { ...row, state: "loading" }
    if (!current || !pinned) return { ...row, state: "unknown" }
    return { ...row, state: current === pinned ? "current" : "behind" }
  })
  const pending = rows.filter((row) =>
    ["behind", "unknown", "failed"].includes(row.state)
  )

  const updateNode = async (id: string) => {
    await upgradeNodeTraefik(id)
    const deadline = Date.now() + WAIT_MS
    while (Date.now() < deadline) {
      await new Promise((resolve) => setTimeout(resolve, POLL_MS))
      // The console itself is behind the Traefik of the master, so a read may fail meanwhile.
      const version = await queryClient
        .fetchQuery({ ...versionQuery(id), retry: false })
        .catch(() => null)
      if (version?.current && version.current === version.pinned) return
    }
    throw new Error("The node did not report the new version within 2 minutes.")
  }

  const start = async () => {
    const queue = pending
      .map((row) => row.node)
      .sort(
        (a, b) =>
          Number(a.role === NODE_ROLE.MASTER) -
          Number(b.role === NODE_ROLE.MASTER)
      )
    setSteps({})
    setRunning(true)
    for (const { id } of queue) {
      const mark = (step: Step) =>
        setSteps((current) => ({ ...current, [id]: step }))
      mark({ state: "updating" })
      try {
        await updateNode(id)
        mark({ state: "updated" })
      } catch (error) {
        mark({
          state: "failed",
          error: error instanceof Error ? error.message : "The update failed.",
        })
        break
      }
    }
    setRunning(false)
  }

  /** Forgets how the last update went. One that runs goes on. */
  const reset = () => {
    if (!running) setSteps({})
  }

  return { rows, pending, running, start, reset }
}
