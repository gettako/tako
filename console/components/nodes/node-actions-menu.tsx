import {
  ArrowCircleUpIcon,
  DotsThreeIcon,
  MapPinIcon,
  TrashIcon,
} from "@phosphor-icons/react"

import { Button } from "@/components/ui/button"
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu"
import { NODE_ROLE, type ClusterNode } from "@/types/platform"

/** What an admin can do with a node from a list. Left out for everyone else. */
export interface NodeActions {
  onUpdate: (node: ClusterNode) => Promise<void>
  onEditLocation: (node: ClusterNode) => void
  onDelete: (node: ClusterNode) => void
}

interface NodeActionsProps extends Omit<NodeActions, "onUpdate"> {
  node: ClusterNode
  busy: boolean
  onUpdate: () => void
}

/** The same actions as the menu, for a table row that has room for them. */
export function NodeActionButtons({
  node,
  busy,
  onUpdate,
  onEditLocation,
  onDelete,
}: NodeActionsProps) {
  return (
    <div className="flex items-center gap-1 text-muted-foreground">
      <Button
        size="icon-sm"
        variant="ghost"
        title="Update node"
        aria-label={`Update ${node.name}`}
        disabled={busy || !node.agentConnected}
        onClick={onUpdate}
      >
        <ArrowCircleUpIcon />
      </Button>
      <Button
        size="icon-sm"
        variant="ghost"
        title="Edit location"
        aria-label={`Edit location of ${node.name}`}
        onClick={() => onEditLocation(node)}
      >
        <MapPinIcon />
      </Button>
      {node.role !== NODE_ROLE.MASTER && (
        <Button
          size="icon-sm"
          variant="ghost"
          title="Remove node"
          aria-label={`Remove ${node.name}`}
          onClick={() => onDelete(node)}
          className="hover:bg-destructive/10 hover:text-destructive"
        >
          <TrashIcon />
        </Button>
      )}
    </div>
  )
}

export function NodeActionsMenu({
  node,
  busy,
  onUpdate,
  onEditLocation,
  onDelete,
}: NodeActionsProps) {
  return (
    <DropdownMenu>
      <DropdownMenuTrigger
        render={
          <Button
            size="icon-sm"
            variant="ghost"
            className="relative z-10 text-muted-foreground"
            aria-label={`Actions for ${node.name}`}
          >
            <DotsThreeIcon weight="bold" />
          </Button>
        }
      />
      <DropdownMenuContent align="end" className="w-44">
        <DropdownMenuItem
          disabled={busy || !node.agentConnected}
          onClick={onUpdate}
        >
          <ArrowCircleUpIcon className="size-3.5 text-muted-foreground" />
          <span>Update node</span>
        </DropdownMenuItem>
        <DropdownMenuItem onClick={() => onEditLocation(node)}>
          <MapPinIcon className="size-3.5 text-muted-foreground" />
          <span>Edit location</span>
        </DropdownMenuItem>
        {node.role !== NODE_ROLE.MASTER && (
          <>
            <DropdownMenuSeparator />
            <DropdownMenuItem
              onClick={() => onDelete(node)}
              className="text-destructive data-highlighted:bg-destructive/10 data-highlighted:text-destructive"
            >
              <TrashIcon className="size-3.5" />
              <span>Remove node</span>
            </DropdownMenuItem>
          </>
        )}
      </DropdownMenuContent>
    </DropdownMenu>
  )
}
