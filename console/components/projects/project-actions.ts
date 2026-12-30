import { PencilSimpleIcon, TrashIcon } from "@phosphor-icons/react"

import type { Action } from "@/components/ui/actions-menu"

export function projectActions(
  onEdit: () => void,
  onDelete: () => void
): Action[] {
  return [
    { label: "Edit project", icon: PencilSimpleIcon, onClick: onEdit },
    {
      label: "Delete project",
      icon: TrashIcon,
      onClick: onDelete,
      destructive: true,
    },
  ]
}
