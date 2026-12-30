import { PencilSimpleIcon, TrashIcon } from "@phosphor-icons/react"

import type { Action } from "@/components/ui/actions-menu"
import { NODE_ROLE, type ClusterNode } from "@/types/platform"

/** What an admin can do with a node in the list. */
export interface NodeActions {
  onUpdate: (node: ClusterNode) => Promise<void>
  onEdit: (node: ClusterNode) => void
  onDelete: (node: ClusterNode) => void
}

export function nodeActions(
  node: ClusterNode,
  { onEdit, onDelete }: NodeActions
): Action[] {
  const edit = {
    label: "Edit Node",
    icon: PencilSimpleIcon,
    onClick: () => onEdit(node),
  }
  // The master cannot be removed.
  if (node.role === NODE_ROLE.MASTER) return [edit]
  return [
    edit,
    {
      label: "Remove Node",
      icon: TrashIcon,
      onClick: () => onDelete(node),
      destructive: true,
    },
  ]
}
