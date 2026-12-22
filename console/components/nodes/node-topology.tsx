"use client"

import * as React from "react"
import Link from "next/link"

import { NodeIngressBadge } from "@/components/nodes/node-ingress-badge"
import { usePlatformData } from "@/context/platform-data-context"
import { statusDotClass } from "@/lib/status"
import { describeIngress, groupByProject } from "@/lib/topology"
import { cn } from "@/lib/utils"
import {
  NODE_ROLE,
  type ClusterNode,
  type ProjectService,
} from "@/types/platform"

function ServiceGroups({ services }: { services: ProjectService[] }) {
  const { projects } = usePlatformData()
  if (services.length === 0) {
    return <p className="p-3 text-xs text-muted-foreground">No services</p>
  }
  return (
    <div className="space-y-3 p-3">
      {groupByProject(services, projects).map((group) => (
        <div key={group.projectId}>
          <h3 className="mb-1.5 text-xs text-muted-foreground">
            {group.projectName}
          </h3>
          <ul className="flex flex-wrap gap-1.5">
            {group.services.map((service) => {
              const state =
                service.containerHealth === "unhealthy"
                  ? "unhealthy"
                  : service.status
              return (
                <li key={service.id} className="max-w-full">
                  <Link
                    href={`/projects/${service.projectId}/services/${service.id}`}
                    title={[
                      state,
                      ...(service.domains ?? []).map((d) => d.domain),
                    ].join("\n")}
                    className="flex items-center gap-1.5 border border-border px-2 py-1 text-xs text-foreground hover:bg-muted"
                  >
                    <span
                      className={cn(
                        "size-2 shrink-0",
                        state === "unhealthy"
                          ? "bg-destructive"
                          : statusDotClass(service.status)
                      )}
                    />
                    <span className="truncate">{service.name}</span>
                    {state !== "running" && (
                      <span className="text-muted-foreground">{state}</span>
                    )}
                    <span className="sr-only">
                      {state === "running" && "running"}
                    </span>
                  </Link>
                </li>
              )
            })}
          </ul>
        </div>
      ))}
    </div>
  )
}

function NodeBox({
  node,
  services,
}: {
  node: ClusterNode
  services: ProjectService[]
}) {
  return (
    <section
      aria-label={node.name}
      className={cn(
        "min-w-0 flex-1 border bg-card",
        node.agentConnected ? "border-border" : "border-destructive"
      )}
    >
      <div className="border-b border-border px-3 py-2.5">
        <div className="flex flex-wrap items-center gap-2">
          <span
            className={cn("size-2 shrink-0", statusDotClass(node.status))}
            title={`Node ${node.status}`}
          />
          <Link
            href={`/nodes/${node.id}`}
            className="min-w-0 truncate text-sm font-medium text-foreground hover:underline"
          >
            {node.name}
          </Link>
          <span className="text-xs text-muted-foreground">{node.role}</span>
          <NodeIngressBadge status={node.ingressStatus} />
        </div>
        <p className="mt-0.5 pl-4 text-xs text-muted-foreground">
          {describeIngress(node, services)}
        </p>
      </div>
      <ServiceGroups services={services} />
    </section>
  )
}

/** The agent link from the master. It meets the node at the height of its name. */
function AgentLink({ node }: { node: ClusterNode }) {
  const line = node.agentConnected
    ? "border-solid border-muted-foreground"
    : "border-dashed border-destructive"
  return (
    <div className="relative h-9 shrink-0 lg:h-auto lg:w-44">
      <span
        aria-hidden="true"
        className={cn(
          "absolute top-0 left-4 h-full border-l-2 lg:top-5 lg:left-0 lg:h-0 lg:w-full lg:border-t-2 lg:border-l-0",
          line
        )}
      />
      <p
        className={cn(
          "absolute top-2.5 left-7 text-xs whitespace-nowrap lg:top-0 lg:left-3",
          node.agentConnected ? "text-muted-foreground" : "text-destructive"
        )}
      >
        {node.agentConnected
          ? `Heartbeat ${node.lastHeartbeat.toLowerCase()}`
          : `Offline, seen ${node.lastHeartbeat.toLowerCase()}`}
      </p>
    </div>
  )
}

/** nodes decides which workers are listed; the master is always there. */
export function NodeTopology({
  master,
  nodes,
  allNodeIds,
}: {
  master?: ClusterNode
  nodes: ClusterNode[]
  allNodeIds: string[]
}) {
  const { services } = usePlatformData()
  const on = (id: string) => services.filter((s) => s.targetNodeId === id)
  const workers = nodes
    .filter((n) => n.role !== NODE_ROLE.MASTER)
    .sort((a, b) => a.name.localeCompare(b.name))
  const homeless = services.filter((s) => !allNodeIds.includes(s.targetNodeId))

  return (
    <div className="space-y-6">
      <div className="flex flex-col lg:flex-row lg:items-start">
        {master && (
          <div className="flex min-w-0 lg:w-80 lg:shrink-0">
            <NodeBox node={master} services={on(master.id)} />
          </div>
        )}
        {master && workers.length > 0 && (
          <span
            aria-hidden="true"
            className="mt-5 hidden w-8 shrink-0 border-t-2 border-muted-foreground lg:block"
          />
        )}
        <ul className="min-w-0 flex-1">
          {workers.map((worker, i) => (
            <li
              key={worker.id}
              className="relative flex flex-col lg:flex-row lg:pb-4 lg:last:pb-0"
            >
              {workers.length > 1 && (
                <span
                  aria-hidden="true"
                  className={cn(
                    "absolute left-0 hidden border-l-2 border-muted-foreground lg:block",
                    i === 0 ? "top-5" : "top-0",
                    i === workers.length - 1 ? "h-5.5" : "bottom-0"
                  )}
                />
              )}
              <AgentLink node={worker} />
              <NodeBox node={worker} services={on(worker.id)} />
            </li>
          ))}
        </ul>
      </div>
      {homeless.length > 0 && (
        <section
          aria-label="Services without a node"
          className="border border-border bg-card"
        >
          <h2 className="border-b border-border px-3 py-2.5 text-sm font-medium">
            Without a node
          </h2>
          <ServiceGroups services={homeless} />
        </section>
      )}
    </div>
  )
}
