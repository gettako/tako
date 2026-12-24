import { ArrowUpCircle, MapPin, MoreHorizontal, Trash2 } from "lucide-react"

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

export function NodeActionsMenu({
  node,
  busy,
  onUpdate,
  onEditLocation,
  onDelete,
}: {
  node: ClusterNode
  busy: boolean
  onUpdate: () => void
  onEditLocation: NodeActions["onEditLocation"]
  onDelete: NodeActions["onDelete"]
}) {
  return (
    <DropdownMenu>
      <DropdownMenuTrigger
        render={
          <Button
            size="icon-xs"
            variant="ghost"
            className="relative z-10 text-muted-foreground"
            aria-label={`Actions for ${node.name}`}
          >
            <MoreHorizontal />
          </Button>
        }
      />
      <DropdownMenuContent align="end" className="w-44">
        <DropdownMenuItem
          disabled={busy || !node.agentConnected}
          onClick={onUpdate}
        >
          <ArrowUpCircle className="size-3.5 text-muted-foreground" />
          <span>Update node</span>
        </DropdownMenuItem>
        <DropdownMenuItem onClick={() => onEditLocation(node)}>
          <MapPin className="size-3.5 text-muted-foreground" />
          <span>Edit location</span>
        </DropdownMenuItem>
        {node.role !== NODE_ROLE.MASTER && (
          <>
            <DropdownMenuSeparator />
            <DropdownMenuItem
              onClick={() => onDelete(node)}
              className="text-destructive data-highlighted:bg-destructive/10 data-highlighted:text-destructive"
            >
              <Trash2 className="size-3.5" />
              <span>Remove node</span>
            </DropdownMenuItem>
          </>
        )}
      </DropdownMenuContent>
    </DropdownMenu>
  )
}
