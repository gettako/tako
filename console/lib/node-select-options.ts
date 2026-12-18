import type { SelectOption } from "@/lib/select-option"
import { NODE_STATUS, type ClusterNode } from "@/types/platform"

export function buildNodeSelectOptions(
  nodes: ClusterNode[],
  allOption: Pick<SelectOption, "label" | "description">
): SelectOption[] {
  return [
    { value: "all", ...allOption },
    ...nodes.map((node) => ({
      value: node.id,
      label: node.location.city
        ? `${node.name} (${node.location.city})`
        : node.name,
      description: `${node.ipAddress} • ${node.role.toUpperCase()}`,
      flag: node.location.flag,
      badge: node.status === NODE_STATUS.OFFLINE ? "OFFLINE" : undefined,
    })),
  ]
}
