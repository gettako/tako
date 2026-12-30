"use client"

import type { NodeRemovalOptions } from "@/lib/node-removal"
import * as React from "react"
import { PageHeader } from "@/components/layout/page-header"
import {
  BroadcastIcon,
  HardDrivesIcon,
  KeyIcon,
  MagnifyingGlassIcon,
  PlusIcon,
} from "@phosphor-icons/react"

import { AddNodeDialog } from "@/components/nodes/add-node-dialog"
import { CARotationDialog } from "@/components/nodes/ca-rotation-dialog"
import { DeleteNodeDialog } from "@/components/nodes/delete-node-dialog"
import { NodeCard } from "@/components/nodes/node-card"
import { EditNodeDialog } from "@/components/nodes/edit-node-dialog"
import { NodeTable } from "@/components/nodes/node-table"
import { NodeTopology } from "@/components/nodes/node-topology"
import { OtaProgress } from "@/components/settings/ota-progress"
import { useNodeUpdate } from "@/hooks/use-node-update"
import { EmptyState } from "@/components/ui/empty-state"
import { FilterBar } from "@/components/ui/filter-bar"
import { ViewModeToggle } from "@/components/ui/view-mode-toggle"
import { useNodes, useDeleteNode } from "@/hooks/use-nodes"
import { usePlatformData } from "@/context/platform-data-context"
import { confirmNodeUpdate } from "@/lib/confirm"
import { ClusterNode, NODE_ROLE, USER_ROLE } from "@/types/platform"

export function NodesView() {
  const { data: nodes = [], isPending, isError } = useNodes()
  const deleteNodeMutation = useDeleteNode()
  const { currentUser, nodesViewMode, setNodesViewMode } = usePlatformData()
  const nodeUpdate = useNodeUpdate()

  const deleteNode = async (id: string, options?: NodeRemovalOptions) => {
    await deleteNodeMutation.mutateAsync({ id, options })
  }

  const [addNodeOpen, setAddNodeOpen] = React.useState(false)
  const [caRotationOpen, setCARotationOpen] = React.useState(false)
  const [nodeToDelete, setNodeToDelete] = React.useState<ClusterNode | null>(
    null
  )
  const [nodeToEdit, setNodeToEdit] = React.useState<ClusterNode | null>(null)
  const isAdmin =
    currentUser.role === USER_ROLE.ADMIN || currentUser.role === USER_ROLE.OWNER
  const actions = isAdmin
    ? {
        onUpdate: async (n: ClusterNode) => {
          if (await confirmNodeUpdate(n.name, n.role === NODE_ROLE.MASTER))
            await nodeUpdate.start(n.id)
        },
        onEdit: setNodeToEdit,
        onDelete: setNodeToDelete,
      }
    : undefined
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
        title="Nodes"
        description="Servers running the Tako agent. One master, the rest connect out to it."
        primary={
          isAdmin
            ? {
                label: "Connect Node",
                icon: PlusIcon,
                onClick: () => setAddNodeOpen(true),
              }
            : undefined
        }
        secondary={[
          ...(isAdmin
            ? [
                {
                  label: "CA Rotation",
                  icon: KeyIcon,
                  menuOnly: true,
                  onClick: () => setCARotationOpen(true),
                },
              ]
            : []),
          {
            label: "Live Traffic",
            icon: BroadcastIcon,
            iconClassName: "animate-pulse text-emerald-500",
            href: "/live",
          },
        ]}
      />
      {isAdmin && (
        <CARotationDialog
          open={caRotationOpen}
          onOpenChange={setCARotationOpen}
        />
      )}

      <FilterBar
        searchLabel="Search nodes"
        search={searchQuery}
        onSearch={setSearchQuery}
        result={
          searchQuery ? `${filteredNodes.length} of ${nodes.length}` : undefined
        }
        end={
          <ViewModeToggle
            mode={nodesViewMode}
            modes={["grid", "table", "topology"]}
            onModeChange={setNodesViewMode}
          />
        }
      />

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
              className="text-xs text-muted-foreground underline"
            >
              Dismiss
            </button>
          )}
        </div>
      )}

      {/* Loading & error states */}
      {isPending ? (
        <div className="tk-enter flex h-64 items-center justify-center border border-border bg-card">
          <div className="flex items-center gap-2 font-mono text-xs text-muted-foreground">
            <span className="size-2 animate-pulse bg-emerald-500" />
            Loading cluster nodes...
          </div>
        </div>
      ) : isError ? (
        <EmptyState
          icon={HardDrivesIcon}
          title="Failed to load nodes"
          description="Could not connect to the cluster to retrieve node status."
        />
      ) : nodes.length === 0 ? (
        <EmptyState
          icon={HardDrivesIcon}
          title="No nodes connected"
          description="No agent is connected yet. Run the installation script on a server to add one."
          actionLabel={isAdmin ? "Connect Node" : undefined}
          actionIcon={PlusIcon}
          onAction={() => setAddNodeOpen(true)}
        />
      ) : filteredNodes.length === 0 ? (
        <EmptyState
          icon={MagnifyingGlassIcon}
          title="No matching nodes found"
          description={`No nodes matched "${searchQuery}". Check the spelling or clear the filter.`}
          actionLabel="Clear Filter"
          onAction={() => setSearchQuery("")}
        />
      ) : nodesViewMode === "topology" ? (
        <NodeTopology
          master={nodes.find((n) => n.role === NODE_ROLE.MASTER)}
          nodes={filteredNodes}
          allNodeIds={nodes.map((n) => n.id)}
        />
      ) : nodesViewMode === "grid" ? (
        <div className="grid grid-cols-1 gap-6 md:grid-cols-2 lg:grid-cols-3 2xl:grid-cols-4">
          {filteredNodes.map((node) => (
            <NodeCard
              key={node.id}
              node={node}
              actions={actions}
              updating={nodeUpdate.busyIds.includes(node.id)}
            />
          ))}
        </div>
      ) : (
        <NodeTable
          nodes={filteredNodes}
          actions={actions}
          updatingIds={nodeUpdate.busyIds}
        />
      )}

      <AddNodeDialog open={addNodeOpen} onOpenChange={setAddNodeOpen} />
      {nodeToEdit && (
        <EditNodeDialog
          node={nodeToEdit}
          open
          onOpenChange={(open) => !open && setNodeToEdit(null)}
        />
      )}
      <DeleteNodeDialog
        node={nodeToDelete}
        open={!!nodeToDelete}
        onOpenChange={(open) => !open && setNodeToDelete(null)}
        onConfirm={deleteNode}
      />
    </div>
  )
}
