"use client"

import type { NodeRemovalOptions } from "@/lib/node-removal"
import * as React from "react"
import { PageHeader } from "@/components/layout/page-header"
import { Plus, Radio, Search, Server } from "lucide-react"

import { AddNodeDialog } from "@/components/nodes/add-node-dialog"
import { DeleteNodeDialog } from "@/components/nodes/delete-node-dialog"
import { NodeCard } from "@/components/nodes/node-card"
import { NodeTable } from "@/components/nodes/node-table"
import { OtaProgress } from "@/components/settings/ota-progress"
import { useNodeUpdate } from "@/hooks/use-node-update"
import { EmptyState } from "@/components/ui/empty-state"
import { Input } from "@/components/ui/input"
import { ViewModeToggle } from "@/components/ui/view-mode-toggle"
import { useNodes, useDeleteNode } from "@/hooks/use-nodes"
import { usePlatformData } from "@/context/platform-data-context"
import { ClusterNode } from "@/types/platform"

export function NodesView() {
  const { data: nodes = [], isPending, isError } = useNodes()
  const deleteNodeMutation = useDeleteNode()
  const { nodesViewMode, setNodesViewMode } = usePlatformData()
  const nodeUpdate = useNodeUpdate()

  const deleteNode = async (id: string, options?: NodeRemovalOptions) => {
    await deleteNodeMutation.mutateAsync({ id, options })
  }

  const [addNodeOpen, setAddNodeOpen] = React.useState(false)
  const [nodeToDelete, setNodeToDelete] = React.useState<ClusterNode | null>(
    null
  )
  const [searchQuery, setSearchQuery] = React.useState("")

  const filteredNodes = nodes.filter(
    (n) =>
      n.name.toLowerCase().includes(searchQuery.toLowerCase()) ||
      n.ipAddress.includes(searchQuery) ||
      n.os.toLowerCase().includes(searchQuery.toLowerCase())
  )

  return (
    <div className="space-y-6">
      <PageHeader
        title="Edge Infrastructure Nodes"
        description="Manage physical and cloud servers running the Tako Golang edge telemetry agent."
        primary={{
          label: "Connect Node",
          icon: Plus,
          onClick: () => setAddNodeOpen(true),
        }}
        secondary={[
          {
            label: "Live Traffic",
            icon: Radio,
            iconClassName: "animate-pulse text-emerald-500",
            href: "/live",
          },
        ]}
      />

      {/* Toolbar: Search + View Toggle */}
      <div className="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
        <div className="relative max-w-sm flex-1">
          <Search className="absolute top-2.5 left-2.5 size-4 text-muted-foreground" />
          <Input
            placeholder="Filter nodes by hostname or IP..."
            value={searchQuery}
            onChange={(e) => setSearchQuery(e.target.value)}
            className="pl-9 text-xs"
          />
        </div>

        <div className="flex items-center justify-between gap-3">
          <span className="font-mono text-xs text-muted-foreground">
            Showing {filteredNodes.length} of {nodes.length} nodes
          </span>
          <ViewModeToggle
            mode={nodesViewMode}
            onModeChange={setNodesViewMode}
          />
        </div>
      </div>

      {(nodeUpdate.run || nodeUpdate.error) && (
        <div className="space-y-2">
          {nodeUpdate.run && (
            <OtaProgress
              run={nodeUpdate.run}
              reconnecting={nodeUpdate.reconnecting}
            />
          )}
          {nodeUpdate.error && (
            <p className="text-xs text-destructive">{nodeUpdate.error}</p>
          )}
          {nodeUpdate.run?.state !== "running" && (
            <button
              type="button"
              onClick={nodeUpdate.dismiss}
              className="text-[11px] text-muted-foreground underline"
            >
              Dismiss
            </button>
          )}
        </div>
      )}

      {/* Loading & error states */}
      {isPending ? (
        <div className="flex h-64 items-center justify-center rounded-md border border-border bg-card">
          <div className="flex items-center gap-2 font-mono text-xs text-muted-foreground">
            <span className="size-2 animate-ping rounded-full bg-emerald-500" />
            Loading cluster nodes...
          </div>
        </div>
      ) : isError ? (
        <EmptyState
          icon={Server}
          title="Failed to Load Nodes"
          description="Could not connect to the cluster to retrieve node status."
        />
      ) : nodes.length === 0 ? (
        <EmptyState
          icon={Server}
          title="No Edge Nodes Connected"
          description="Your cluster currently has no connected edge agents. Run the installation script on your remote host to enroll one."
          actionLabel="Connect Edge Node"
          onAction={() => setAddNodeOpen(true)}
        />
      ) : filteredNodes.length === 0 ? (
        <EmptyState
          icon={Search}
          title="No Matching Nodes Found"
          description={`No nodes matched "${searchQuery}". Check the spelling or clear the filter.`}
          actionLabel="Clear Filter"
          onAction={() => setSearchQuery("")}
        />
      ) : nodesViewMode === "grid" ? (
        <div className="grid grid-cols-1 gap-4 md:grid-cols-2 lg:grid-cols-3 2xl:grid-cols-4">
          {filteredNodes.map((node) => (
            <NodeCard
              key={node.id}
              node={node}
              onDelete={setNodeToDelete}
              onUpdate={(n) => nodeUpdate.start(n.id)}
              updating={nodeUpdate.busyIds.includes(node.id)}
            />
          ))}
        </div>
      ) : (
        <NodeTable
          nodes={filteredNodes}
          onDelete={setNodeToDelete}
          onUpdate={(n) => nodeUpdate.start(n.id)}
          updatingIds={nodeUpdate.busyIds}
        />
      )}

      <AddNodeDialog open={addNodeOpen} onOpenChange={setAddNodeOpen} />
      <DeleteNodeDialog
        node={nodeToDelete}
        open={!!nodeToDelete}
        onOpenChange={(open) => !open && setNodeToDelete(null)}
        onConfirm={deleteNode}
      />
    </div>
  )
}
