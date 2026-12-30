import { PencilSimpleIcon, TrashIcon } from "@phosphor-icons/react"

import type { Action } from "@/components/ui/actions-menu"

export function projectActions(
  onEdit: () => void,
  onDelete: () => void
): Action[] {
  return [
    { label: "Edit Project", icon: PencilSimpleIcon, onClick: onEdit },
    {
      label: "Delete Project",
      icon: TrashIcon,
      onClick: onDelete,
      destructive: true,
    },
  ]
}
